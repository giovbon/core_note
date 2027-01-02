import { createMemo, createSignal, flush, type Setter } from "solid-js";
import { api, type Attachment, type Note, type TreeItem as TreeNodeData } from "../api";
import type { TreeMenuAnchor } from "../components/TreeItem";

export const ROOT_TREE_KEY = "__root__";
export const TREE_ROW_HEIGHT = 32;
const TREE_PAGE_SIZE = 200;
const TREE_OVERSCAN = 10;
const TREE_PREFETCH_ROWS = 20;
const EXPANDED_BRANCHES_STORAGE_KEY = "notes-core.expanded-branches";

export interface TreeCollection {
  items: TreeNodeData[];
  total: number;
  loaded: boolean;
  loading: boolean;
  error: string;
}

export type FlatTreeEntry =
  | { kind: "note"; key: string; node: TreeNodeData; parentId: string | null; position: number; siblingCount: number; depth: number }
  | { kind: "attachment"; key: string; attachment: Attachment; depth: number; position: number; siblingCount: number }
  | { kind: "status"; key: string; message: string; depth: number; retryParentId?: string | null };

export interface LocalBranchMove {
  rollback: () => void;
  applied: boolean;
}

export interface IsolatedTreeRoot {
  node: TreeNodeData;
  parentId: string | null;
  position: number;
  siblingCount: number;
}

const emptyTreeCollection = (): TreeCollection => ({
  items: [], total: 0, loaded: false, loading: false, error: "",
});

function initialExpandedBranches(): Set<string> {
  if (typeof window === "undefined") return new Set();
  try {
    const raw = window.localStorage.getItem(EXPANDED_BRANCHES_STORAGE_KEY);
    if (!raw) return new Set();
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return new Set();
    return new Set(parsed.filter((value): value is string => typeof value === "string"));
  } catch {
    return new Set();
  }
}

function persistExpandedBranches(branches: Set<string>) {
  try {
    window.localStorage.setItem(EXPANDED_BRANCHES_STORAGE_KEY, JSON.stringify([...branches]));
  } catch {
    // Ignore storage failures; expansion still works for this session.
  }
}

export function createNoteTree(deps: {
  setMessage: Setter<string>;
  setTreeMenu: Setter<TreeMenuAnchor | null>;
  setNewNoteTarget: Setter<{ parentId: string | null; branchId?: string } | null>;
}) {
  const { setMessage, setTreeMenu, setNewNoteTarget } = deps;
  const [treeCollections, setTreeCollections] = createSignal<Record<string, TreeCollection>>({});
  const rootNodes = createMemo(() => treeCollections()[ROOT_TREE_KEY]?.items ?? []);
  const [scrollTop, setScrollTop] = createSignal(0);
  const [viewportHeight, setViewportHeight] = createSignal(600);
  let treeViewport: HTMLDivElement | undefined;
  const treeReloadPending = new Set<string>();
  const treeReloadWaiters = new Map<string, Array<() => void>>();
  const pendingExpandedAttachments = new Set<string>();
  const attachmentRequestVersions = new Map<string, number>();
  const [expandedBranches, setExpandedBranches] = createSignal<Set<string>>(initialExpandedBranches());
  const [attachmentsByParent, setAttachmentsByParent] = createSignal<Record<string, Attachment[]>>({});
  const [isolatedRoot, setIsolatedRoot] = createSignal<IsolatedTreeRoot | null>(null);

  function setBranchExpanded(branchId: string, expanded: boolean) {
    setExpandedBranches((current) => {
      const next = new Set(current);
      if (expanded) next.add(branchId);
      else next.delete(branchId);
      persistExpandedBranches(next);
      return next;
    });
  }

  function treeKey(parentId: string | null) {
    return parentId ?? ROOT_TREE_KEY;
  }

  async function loadTreePage(parentId: string | null, reset = false): Promise<void> {
    const key = treeKey(parentId);
    const current = treeCollections()[key] ?? emptyTreeCollection();

    if (current.loading) {
      if (reset) {
        treeReloadPending.add(key);
        return new Promise<void>((resolve) => {
          const waiters = treeReloadWaiters.get(key) ?? [];
          waiters.push(resolve);
          treeReloadWaiters.set(key, waiters);
        });
      }
      return;
    }
    if (!reset && current.loaded && current.items.length >= current.total) return;

    const offset = reset ? 0 : current.items.length;
    setTreeCollections((collections) => ({
      ...collections,
      [key]: { ...current, loading: true, error: "" },
    }));

    try {
      const page = await api.treePage(parentId ?? undefined, TREE_PAGE_SIZE, offset);
      setTreeCollections((collections) => {
        const previous = collections[key] ?? emptyTreeCollection();
        const items = reset ? page.items : [...previous.items, ...page.items];
        return {
          ...collections,
          [key]: {
            items,
            total: page.total,
            loaded: true,
            loading: false,
            error: "",
          },
        };
      });
      flush();
      ensureExpandedBranchData();
    } catch (error) {
      setTreeCollections((collections) => {
        const previous = collections[key] ?? emptyTreeCollection();
        return {
          ...collections,
          [key]: {
            ...previous,
            loading: false,
            error: error instanceof Error ? error.message : "Falha ao carregar a árvore",
          },
        };
      });
      setMessage(error instanceof Error ? error.message : "Não foi possível carregar a árvore");
    }

    let pendingReload: Promise<void> | undefined;
    if (treeReloadPending.delete(key)) {
      pendingReload = loadTreePage(parentId, true);
    } else {
      window.requestAnimationFrame(() => maybeLoadTreePages());
    }
    const waiters = treeReloadWaiters.get(key);
    if (waiters) {
      treeReloadWaiters.delete(key);
      if (pendingReload) {
        await pendingReload;
      }
      for (const resolve of waiters) resolve();
    } else if (pendingReload) {
      void pendingReload;
    }
  }

  async function refreshRoot() {
    await loadTreePage(null, true);
  }

  async function refreshTree() {
    const collections = treeCollections();
    const targets = Object.entries(collections)
      .filter(([, collection]) => collection.loaded || collection.items.length > 0 || collection.loading)
      .map(([key, collection]) => [key, collection.items.length] as const);
    if (!targets.some(([key]) => key === ROOT_TREE_KEY)) targets.unshift([ROOT_TREE_KEY, 0]);

    await Promise.all(targets.map(async ([key, loadedCount]) => {
      const parentId = key === ROOT_TREE_KEY ? null : key;
      await loadTreePage(parentId, true);

      // Refill the number of pages already visited so refreshes and moves do
      // not strand the user's scroll position beyond the newly loaded rows.
      let refreshed = treeCollections()[key] ?? emptyTreeCollection();
      const targetCount = Math.min(loadedCount, refreshed.total);
      while (refreshed.loaded && !refreshed.loading && refreshed.items.length < targetCount) {
        const previousCount = refreshed.items.length;
        await loadTreePage(parentId);
        refreshed = treeCollections()[key] ?? emptyTreeCollection();
        if (refreshed.items.length <= previousCount) break;
      }
    }));
  }

  async function loadTreeAttachments(parentId: string | null) {
    const key = treeKey(parentId);
    const version = (attachmentRequestVersions.get(key) ?? 0) + 1;
    attachmentRequestVersions.set(key, version);
    try {
      const items = await api.attachmentsAt(parentId);
      if (attachmentRequestVersions.get(key) !== version) return;
      setAttachmentsByParent((current) => ({ ...current, [key]: items }));
    } catch (error) {
      if (attachmentRequestVersions.get(key) !== version) return;
      setMessage(error instanceof Error ? error.message : "Não foi possível carregar os anexos");
    }
  }

  function ensureExpandedBranchData() {
    const expanded = expandedBranches();
    if (expanded.size === 0) return;
    const collections = treeCollections();
    for (const collection of Object.values(collections)) {
      if (!collection.loaded) continue;
      for (const item of collection.items) {
        if (!expanded.has(item.branchId)) continue;
        const child = collections[item.noteId];
        if (!child?.loaded && !child?.loading && !child?.error) {
          void loadTreePage(item.noteId, true);
        }
        if (!pendingExpandedAttachments.has(item.noteId) && attachmentsByParent()[item.noteId] === undefined) {
          pendingExpandedAttachments.add(item.noteId);
          void loadTreeAttachments(item.noteId).finally(() => pendingExpandedAttachments.delete(item.noteId));
        }
      }
    }
  }

  function toggleTreeBranch(branchId: string, noteId: string, expanded: boolean) {
    setBranchExpanded(branchId, expanded);
    if (!expanded) return;
    const collection = treeCollections()[noteId];
    if (!collection?.loaded || collection.error) void loadTreePage(noteId, true);
    pendingExpandedAttachments.add(noteId);
    void loadTreeAttachments(noteId).finally(() => pendingExpandedAttachments.delete(noteId));
  }

  function isolateTreeBranch(anchor: TreeMenuAnchor) {
    const node = anchor.node;
    setIsolatedRoot({
      node,
      parentId: anchor.parentId,
      position: anchor.position ?? 0,
      siblingCount: anchor.siblingCount ?? 1,
    });
    setTreeMenu(null);
    setScrollTop(0);
    if (treeViewport) treeViewport.scrollTop = 0;

    const collection = treeCollections()[node.noteId];
    const canExpand = node.hasChildren || node.hasAttachments || (collection?.total ?? 0) > 0 || (collection?.items.length ?? 0) > 0;
    if (canExpand) {
      setBranchExpanded(node.branchId, true);
      void loadTreePage(node.noteId, true);
      pendingExpandedAttachments.add(node.noteId);
      void loadTreeAttachments(node.noteId).finally(() => pendingExpandedAttachments.delete(node.noteId));
    }
    window.requestAnimationFrame(() => maybeLoadTreePages(0));
  }

  function clearIsolation() {
    setIsolatedRoot(null);
    setScrollTop(0);
    if (treeViewport) treeViewport.scrollTop = 0;
    window.requestAnimationFrame(() => maybeLoadTreePages(0));
  }

  async function createTreeChild(parentId: string, branchId: string) {
    setNewNoteTarget({ parentId, branchId });
  }

  function retryTreeCollection(parentId: string | null) {
    void loadTreePage(parentId, true);
  }

  const visibleTreeEntries = createMemo<FlatTreeEntry[]>(() => {
    const collections = treeCollections();
    const expanded = expandedBranches();
    const attachments = attachmentsByParent();
    const entries: FlatTreeEntry[] = [];
    const path = new Set<string>();

    const appendStatus = (parentId: string | null, depth: number, message: string, retry = false) => {
      entries.push({
        kind: "status",
        key: `status:${treeKey(parentId)}:${message}`,
        message,
        depth,
        ...(retry ? { retryParentId: parentId } : {}),
      });
    };

    const appendCollection = (parentId: string | null, depth: number) => {
      const key = treeKey(parentId);
      const collection = collections[key];
      const parentAttachments = attachments[key] ?? [];

      if (!collection) {
        appendStatus(parentId, depth, "Carregando notas…");
        return;
      }

      if (collection.items.length === 0) {
        if (collection.error) {
          appendStatus(parentId, depth, `Erro: ${collection.error} · clique para tentar novamente`, true);
          return;
        }
        if (collection.loading || !collection.loaded) {
          appendStatus(parentId, depth, "Carregando notas…");
          return;
        }
        if (parentAttachments.length === 0) {
          appendStatus(parentId, depth, parentId === null ? "Nenhuma nota ainda" : "Sem subnotas");
          return;
        }
      }

      collection.items.forEach((node, position) => {
        entries.push({
          kind: "note",
          key: node.branchId,
          node,
          parentId,
          position,
          siblingCount: Math.max(collection.total, collection.items.length),
          depth,
        });

        if (!expanded.has(node.branchId)) return;
        const childCollection = collections[node.noteId];
        const childAttachments = attachments[node.noteId] ?? [];
        const canShowChildren = node.hasChildren || node.hasAttachments
          || (childCollection?.total ?? 0) > 0
          || (childCollection?.items.length ?? 0) > 0
          || childAttachments.length > 0;
        if (!canShowChildren) return;
        if (path.has(node.noteId)) {
          appendStatus(node.noteId, depth + 1, "Ciclo detectado; expansão interrompida.");
          return;
        }

        path.add(node.noteId);
        appendCollection(node.noteId, depth + 1);
        path.delete(node.noteId);
      });

      parentAttachments.forEach((attachment, position) => {
        entries.push({
          kind: "attachment",
          key: `attachment:${attachment.id}`,
          attachment,
          depth,
          position,
          siblingCount: parentAttachments.length,
        });
      });

      if (collection.loading) appendStatus(parentId, depth, "Carregando mais notas…");
      else if (collection.error) appendStatus(parentId, depth, `Erro: ${collection.error} · clique para tentar novamente`, true);
    };

    const isolated = isolatedRoot();
    if (isolated) {
      entries.push({
        kind: "note",
        key: isolated.node.branchId,
        node: isolated.node,
        parentId: isolated.parentId,
        position: isolated.position,
        siblingCount: isolated.siblingCount,
        depth: 0,
      });
      if (expanded.has(isolated.node.branchId)) {
        const childCollection = collections[isolated.node.noteId];
        const childAttachments = attachments[isolated.node.noteId] ?? [];
        const canShowChildren = isolated.node.hasChildren || isolated.node.hasAttachments
          || (childCollection?.total ?? 0) > 0
          || (childCollection?.items.length ?? 0) > 0
          || childAttachments.length > 0;
        if (canShowChildren) {
          path.add(isolated.node.noteId);
          appendCollection(isolated.node.noteId, 1);
          path.delete(isolated.node.noteId);
        }
      }
      return entries;
    }

    appendCollection(null, 0);
    return entries;
  });

  const treeWindow = createMemo(() => {
    const entries = visibleTreeEntries();
    const start = Math.min(entries.length, Math.max(0, Math.floor(scrollTop() / TREE_ROW_HEIGHT) - TREE_OVERSCAN));
    const end = Math.min(
      entries.length,
      Math.ceil((scrollTop() + viewportHeight()) / TREE_ROW_HEIGHT) + TREE_OVERSCAN,
    );
    return {
      items: entries.slice(start, end),
      before: start * TREE_ROW_HEIGHT,
      after: Math.max(0, entries.length - end) * TREE_ROW_HEIGHT,
    };
  });

  function maybeLoadTreePages(top = scrollTop(), height = viewportHeight()) {
    const entries = visibleTreeEntries();
    const start = Math.max(0, Math.floor(top / TREE_ROW_HEIGHT) - TREE_OVERSCAN);
    const end = Math.ceil((top + height) / TREE_ROW_HEIGHT) + TREE_OVERSCAN + TREE_PREFETCH_ROWS;
    const branchPositions = new Map<string, number[]>();

    entries.forEach((entry, index) => {
      if (entry.kind !== "note") return;
      const positions = branchPositions.get(entry.node.branchId) ?? [];
      positions.push(index);
      branchPositions.set(entry.node.branchId, positions);
    });

    for (const [key, collection] of Object.entries(treeCollections())) {
      if (!collection.loaded || collection.loading || collection.error || collection.items.length >= collection.total) continue;
      const lastBranchId = collection.items[collection.items.length - 1]?.branchId;
      if (!lastBranchId) continue;

      const positions = branchPositions.get(lastBranchId);
      const nearViewport = positions?.some((index) => index >= start && index <= end) ?? false;
      if (nearViewport) void loadTreePage(key === ROOT_TREE_KEY ? null : key);
    }
  }

  function attachTreeViewport(viewport: HTMLDivElement) {
    treeViewport = viewport;
    viewport.scrollTop = scrollTop();
    setViewportHeight(viewport.clientHeight || 600);
  }

  function handleTreeScroll(event: Event) {
    const viewport = event.currentTarget as HTMLDivElement;
    const top = viewport.scrollTop;
    const height = viewport.clientHeight;
    setScrollTop(top);
    setViewportHeight(height);
    setTreeMenu(null);
    maybeLoadTreePages(top, height);
  }


  /**
   * Applies a branch move to the loaded collections immediately so drag and
   * drop feedback does not wait for the server round-trip. Returns a rollback
   * function that restores the previous snapshot if the request fails.
   */
  function moveBranchLocally(branchId: string, parentId: string | null, position?: number): LocalBranchMove {
    const snapshot = treeCollections();
    let changed = false;
    setTreeCollections((collections) => {
      let sourceKey: string | null = null;
      let sourceIndex = -1;
      let node: TreeNodeData | undefined;
      for (const [key, collection] of Object.entries(collections)) {
        const index = collection.items.findIndex((item) => item.branchId === branchId);
        if (index >= 0) {
          sourceKey = key;
          sourceIndex = index;
          node = collection.items[index];
          break;
        }
      }
      if (!node || !sourceKey) return collections;
      const targetKey = treeKey(parentId);
      const sourceCollection = collections[sourceKey];
      const targetCollection = collections[targetKey];
      if (!targetCollection?.loaded) return collections;

      const sourceItems = sourceCollection.items.filter((_, index) => index !== sourceIndex);
      const targetItems = sourceKey === targetKey ? sourceItems : targetCollection.items;
      const insertAt = position === undefined
        ? targetItems.length
        : Math.max(0, Math.min(position, targetItems.length));
      const nextTargetItems = [
        ...targetItems.slice(0, insertAt),
        node,
        ...targetItems.slice(insertAt),
      ];
      const next = { ...collections };
      if (sourceKey === targetKey) {
        next[targetKey] = { ...targetCollection, items: nextTargetItems };
      } else {
        const sourceTotal = Math.max(0, sourceCollection.total - 1);
        const targetTotal = targetCollection.total + 1;
        next[sourceKey] = {
          ...sourceCollection,
          items: sourceItems,
          total: sourceTotal,
        };
        next[targetKey] = {
          ...targetCollection,
          items: nextTargetItems,
          total: targetTotal,
        };
        const parentHasChildren = new Map<string, boolean>();
        if (sourceKey !== ROOT_TREE_KEY) parentHasChildren.set(sourceKey, sourceTotal > 0);
        if (parentId) parentHasChildren.set(parentId, targetTotal > 0);
        for (const [key, collection] of Object.entries(next)) {
          let collectionChanged = false;
          const items = collection.items.map((item) => {
            const hasChildren = parentHasChildren.get(item.noteId);
            if (hasChildren === undefined || item.hasChildren === hasChildren) return item;
            collectionChanged = true;
            return { ...item, hasChildren };
          });
          if (collectionChanged) next[key] = { ...collection, items };
        }
      }
      changed = true;
      return next;
    });
    flush();
    return {
      applied: changed,
      rollback: () => {
        if (!changed) return;
        setTreeCollections(snapshot);
        flush();
      },
    };
  }

  function expandBranchesForNote(noteId: string) {
    const branchIds = new Set<string>();
    for (const collection of Object.values(treeCollections())) {
      for (const item of collection.items) {
        if (item.noteId === noteId) branchIds.add(item.branchId);
      }
    }
    if (branchIds.size === 0) return;
    setExpandedBranches((current) => {
      const next = new Set([...current, ...branchIds]);
      persistExpandedBranches(next);
      return next;
    });
  }



  function getTreeViewport() {
    return treeViewport;
  }

  return {
    treeCollections, setTreeCollections, rootNodes, scrollTop, setScrollTop,
    viewportHeight, setViewportHeight, expandedBranches, setExpandedBranches,
    attachmentsByParent, setAttachmentsByParent, setBranchExpanded, treeKey,
    isolatedRoot, isolateTreeBranch, clearIsolation,
    loadTreePage, refreshRoot, refreshTree, loadTreeAttachments, toggleTreeBranch,
    createTreeChild, retryTreeCollection, visibleTreeEntries, treeWindow,
    maybeLoadTreePages, attachTreeViewport, handleTreeScroll, expandBranchesForNote,
    moveBranchLocally, getTreeViewport,
  };
}
