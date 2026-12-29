import { createMemo, createSignal, createEffect, flush, onCleanup, For, onSettled, Show } from "solid-js";
import { APIError, api, DEFAULT_TEXT_NOTE_FONT_SIZE, TEXT_NOTE_FONT_SIZE_MAX, TEXT_NOTE_FONT_SIZE_MIN, type Attachment, type Attribute, type HybridSearchResponse, type HybridSearchResult, type Note, type NoteRecommendations, type SuggestedTag, type NoteSuggestion, type SearchResult, type TaskItem, type TreeItem as TreeNodeData } from "./api";
import type { TaskRevealTarget } from "./taskMarkers";
import TreeItem, { ATTACHMENT_DRAG_MIME, type TreeMenuAnchor } from "./components/TreeItem";
import RichTextEditor from "./components/RichTextEditor";
import CodeMirrorEditor from "./components/CodeMirrorEditor";
import { Icon } from "./components/Icons";
import ChildNotes from "./components/ChildNotes";
import SettingsDialog from "./components/SettingsDialog";
import NoteTypeDialog, { type NoteType } from "./components/NoteTypeDialog";
import DrawingEditor from "./components/DrawingEditor";
import SpreadsheetEditor from "./components/SpreadsheetEditor";
import MindMapEditor from "./components/MindMapEditor";
import WebCaptureDialog from "./components/WebCaptureDialog";
import LimboPanel from "./components/LimboPanel";
import ImageViewerDialog from "./components/ImageViewerDialog";
import ConfirmDialog from "./components/ConfirmDialog";
import NoteTitleBar from "./components/NoteTitleBar";
import AutoGrowTextarea from "./ui/AutoGrowTextarea";

const ROOT_TREE_KEY = "__root__";
const TREE_PAGE_SIZE = 200;
const TREE_ROW_HEIGHT = 32;
const TREE_OVERSCAN = 10;
const TREE_PREFETCH_ROWS = 20;
const SIDEBAR_MIN_WIDTH = 228;
const SIDEBAR_MAX_WIDTH = 540;
const SIDEBAR_STORAGE_KEY = "notes-core.sidebar-width";
const SIDEBAR_COLLAPSED_STORAGE_KEY = "notes-core.sidebar-collapsed";
const PDF_HEADER_COLLAPSED_STORAGE_KEY = "notes-core.pdf-header-collapsed";
const EXPANDED_BRANCHES_STORAGE_KEY = "notes-core.expanded-branches";

interface SearchSession {
  id: string;
  query: string;
  response: HybridSearchResponse | null;
  loading: boolean;
  error: string;
}


interface TreeCollection {
  items: TreeNodeData[];
  total: number;
  loaded: boolean;
  loading: boolean;
  error: string;
}

type FlatTreeEntry =
  | {
      kind: "note";
      key: string;
      node: TreeNodeData;
      parentId: string | null;
      position: number;
      siblingCount: number;
      depth: number;
    }
  | {
      kind: "attachment";
      key: string;
      attachment: Attachment;
      depth: number;
      position: number;
      siblingCount: number;
    }
  | {
      kind: "status";
      key: string;
      message: string;
      depth: number;
      retryParentId?: string | null;
    };

const emptyTreeCollection = (): TreeCollection => ({
  items: [],
  total: 0,
  loaded: false,
  loading: false,
  error: "",
});

function clampSidebarWidth(width: number): number {
  const viewport = typeof window === "undefined" ? 1280 : window.innerWidth;
  const max = Math.max(SIDEBAR_MIN_WIDTH, Math.min(SIDEBAR_MAX_WIDTH, viewport - 420));
  return Math.max(SIDEBAR_MIN_WIDTH, Math.min(width, max));
}

function initialSidebarWidth(): number {
  try {
    const stored = Number(window.localStorage.getItem(SIDEBAR_STORAGE_KEY));
    if (Number.isFinite(stored) && stored > 0) return clampSidebarWidth(stored);
  } catch {
    // Storage can be unavailable in private contexts; use the default width.
  }
  return 288;
}

function initialStoredBoolean(key: string): boolean {
  if (typeof window === "undefined") return false;
  try {
    return window.localStorage.getItem(key) === "1";
  } catch {
    // Storage can be unavailable in private contexts; use the default state.
    return false;
  }
}

function isMobileViewport(): boolean {
  if (typeof window === "undefined") return false;
  return window.matchMedia?.("(max-width: 760px)").matches ?? window.innerWidth <= 760;
}

function initialSidebarCollapsed(): boolean {
  if (!isMobileViewport()) return initialStoredBoolean(SIDEBAR_COLLAPSED_STORAGE_KEY);
  try {
    const stored = window.localStorage.getItem(`${SIDEBAR_COLLAPSED_STORAGE_KEY}.mobile`);
    return stored === null ? true : stored === "1";
  } catch {
    return true;
  }
}

function persistSidebarCollapsed(value: boolean) {
  const key = isMobileViewport() ? `${SIDEBAR_COLLAPSED_STORAGE_KEY}.mobile` : SIDEBAR_COLLAPSED_STORAGE_KEY;
  persistStoredBoolean(key, value);
}

function persistStoredBoolean(key: string, value: boolean) {
  try {
    window.localStorage.setItem(key, value ? "1" : "0");
  } catch {
    // Ignore storage failures; the toggle still works for this session.
  }
}

function initialExpandedBranches(): Set<string> {
  if (typeof window === "undefined") return new Set();
  try {
    const raw = window.localStorage.getItem(EXPANDED_BRANCHES_STORAGE_KEY);
    if (!raw) return new Set();
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return new Set();
    return new Set(parsed.filter((value): value is string => typeof value === "string"));
  } catch {
    // Storage can be unavailable or contain invalid data; start collapsed.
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

function clampTextNoteFontSize(size: number): number {
  return Math.max(TEXT_NOTE_FONT_SIZE_MIN, Math.min(TEXT_NOTE_FONT_SIZE_MAX, Math.round(size)));
}

export default function App(props: { onLogout?: () => void } = {}) {
  const [settingsOpen, setSettingsOpen] = createSignal(false);
  const [textNoteFontSize, setTextNoteFontSize] = createSignal(DEFAULT_TEXT_NOTE_FONT_SIZE);
  const [captureOpen, setCaptureOpen] = createSignal(false);
  const [newNoteTarget, setNewNoteTarget] = createSignal<{ parentId: string | null; branchId?: string } | null>(null);
  const [childOrderRevision, setChildOrderRevision] = createSignal(0);
  const [treeCollections, setTreeCollections] = createSignal<Record<string, TreeCollection>>({});
  const rootNodes = createMemo(() => treeCollections()[ROOT_TREE_KEY]?.items ?? []);
  const [scrollTop, setScrollTop] = createSignal(0);
  const [viewportHeight, setViewportHeight] = createSignal(600);
  let treeViewport: HTMLDivElement | undefined;
  const treeReloadPending = new Set<string>();
  const pendingExpandedAttachments = new Set<string>();
  const [sidebarWidth, setSidebarWidth] = createSignal(initialSidebarWidth());
  const [sidebarCollapsed, setSidebarCollapsed] = createSignal(initialSidebarCollapsed());
  const [pdfHeaderCollapsed, setPdfHeaderCollapsed] = createSignal(initialStoredBoolean(PDF_HEADER_COLLAPSED_STORAGE_KEY));
  const [inspectorOpen, setInspectorOpen] = createSignal(false);
  const [selectedId, setSelectedId] = createSignal<string | null>(null);
  const [selectedBranchId, setSelectedBranchId] = createSignal<string | null>(null);
  const [selectedAttachment, setSelectedAttachment] = createSignal<Attachment | null>(null);
  const [renamingAttachment, setRenamingAttachment] = createSignal(false);
  const [attachmentNameDraft, setAttachmentNameDraft] = createSignal("");
  const [attachmentRenameBusy, setAttachmentRenameBusy] = createSignal(false);
  const [imageViewerOpen, setImageViewerOpen] = createSignal(false);
  const [treeMenu, setTreeMenu] = createSignal<TreeMenuAnchor | null>(null);
  const [pendingAttachmentNoteId, setPendingAttachmentNoteId] = createSignal<string | null>(null);
  const [showFloatingDetails, setShowFloatingDetails] = createSignal(false);
  const [pendingDelete, setPendingDelete] = createSignal<{ noteId: string; noteTitle: string } | null>(null);
  const [pendingAttachmentDelete, setPendingAttachmentDelete] = createSignal<Attachment | null>(null);
  const [expandedBranches, setExpandedBranches] = createSignal<Set<string>>(initialExpandedBranches());
  const [titleOverrides, setTitleOverrides] = createSignal<Record<string, string>>({});
  const [attachmentsByParent, setAttachmentsByParent] = createSignal<Record<string, Attachment[]>>({});
  const [note, setNote] = createSignal<Note | null>(null);
  const [title, setTitle] = createSignal("");
  const [content, setContent] = createSignal("");
  const [richDocument, setRichDocument] = createSignal<import("./api").ProseMirrorDocument | null>(null);
  const [searchQuery, setSearchQuery] = createSignal("");
  const [sidebarMode, setSidebarMode] = createSignal<"notes" | "search" | "tasks" | "limbo">("notes");
  const [mainView, setMainView] = createSignal<"note" | "search">("note");
  const [searchSessions, setSearchSessions] = createSignal<SearchSession[]>([]);
  const [activeSearchId, setActiveSearchId] = createSignal<string | null>(null);
  const activeSearchSession = createMemo(() => searchSessions().find(item => item.id === activeSearchId()) ?? null);
  let searchSessionSerial = 0;
  const [tasks, setTasks] = createSignal<TaskItem[]>([]);
  const [tasksLoading, setTasksLoading] = createSignal(false);
  const [tasksError, setTasksError] = createSignal("");
  const [taskReveal, setTaskReveal] = createSignal<TaskRevealTarget | null>(null);
  let taskRequest = 0;
  let taskRevealSerial = 0;
  const [busy, setBusy] = createSignal(false);
  const [saveState, setSaveState] = createSignal<"saved" | "dirty" | "saving" | "error" | "conflict">("saved");
  const [conflictRemote, setConflictRemote] = createSignal<Note | null>(null);
  const [drawingRevision, setDrawingRevision] = createSignal(0);
  const [drawingExpanded, setDrawingExpanded] = createSignal(false);
  createEffect(
    () => drawingExpanded(),
    (expanded) => {
      if (!expanded) return;
      const close = (event: KeyboardEvent) => {
        if (event.key === "Escape") setDrawingExpanded(false);
      };
      window.addEventListener("keydown", close);
      onCleanup(() => window.removeEventListener("keydown", close));
    },
  );
  const [mapTitleCollapsed, setMapTitleCollapsed] = createSignal(false);
  function mapTitleKey() { return "notes-core.mindmap-title-collapsed." + (selectedId() ?? ""); }
  createEffect(() => mapTitleKey(), (key) => {
    try { setMapTitleCollapsed(localStorage.getItem(key) === "true"); } catch { setMapTitleCollapsed(false); }
  });
  function toggleMapTitle() {
    const next = !mapTitleCollapsed();
    setMapTitleCollapsed(next);
    try { localStorage.setItem(mapTitleKey(), String(next)); } catch { /* storage unavailable */ }
  }
  const [sheetTitleCollapsed, setSheetTitleCollapsed] = createSignal(false);
  function sheetTitleKey() { return "notes-core.sheet-title-collapsed." + (selectedId() ?? ""); }
  createEffect(
    () => sheetTitleKey(),
    (key) => {
      try { setSheetTitleCollapsed(localStorage.getItem(key) === "true"); } catch { setSheetTitleCollapsed(false); }
    },
  );
  function toggleSheetTitle() {
    const next = !sheetTitleCollapsed();
    setSheetTitleCollapsed(next);
    try { localStorage.setItem(sheetTitleKey(), String(next)); } catch { /* storage unavailable */ }
  }
  const [drawingTitleCollapsed, setDrawingTitleCollapsed] = createSignal(
    (() => { try { return localStorage.getItem("drawing-title-collapsed") === "true"; } catch { return false; } })()
  );
  function toggleDrawingTitle() {
    const next = !drawingTitleCollapsed();
    setDrawingTitleCollapsed(next);
    try { localStorage.setItem("drawing-title-collapsed", String(next)); } catch { /* storage unavailable */ }
  }
  const [message, setMessage] = createSignal("");

  let debounceTimer: number | undefined;
  let activeSave: Promise<void> | null = null;
  let editRevision = 0;
  let noteSession = 0;
  let openRequest = 0;
  let attachmentInput: HTMLInputElement | undefined;
  let contextAttachmentInput: HTMLInputElement | undefined;
  let searchInput: HTMLInputElement | undefined;
  const [backlinks, setBacklinks] = createSignal<SearchResult[]>([]);
  const [backlinkError, setBacklinkError] = createSignal("");
  const [outgoingLinks, setOutgoingLinks] = createSignal<SearchResult[]>([]);
  const [outgoingLinkError, setOutgoingLinkError] = createSignal("");
  const [attributes, setAttributes] = createSignal<Attribute[]>([]);
  const [attachmentBusy, setAttachmentBusy] = createSignal(false);
  const [inheritedAttributes, setInheritedAttributes] = createSignal<import("./api").InheritedAttribute[]>([]);
  const [inheritedAttributeError, setInheritedAttributeError] = createSignal("");
  const [attributeName, setAttributeName] = createSignal("");
  const [attributeValue, setAttributeValue] = createSignal("");
  const [attributeInheritable, setAttributeInheritable] = createSignal(false);
  const [noteRecommendations, setNoteRecommendations] = createSignal<NoteRecommendations | null>(null);
  const [recommendationError, setRecommendationError] = createSignal("");
  let recommendationRequest = 0;
  let recommendationTimer: number | undefined;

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
      if (reset) treeReloadPending.add(key);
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

    if (treeReloadPending.delete(key)) {
      void loadTreePage(parentId, true);
    } else {
      window.requestAnimationFrame(() => maybeLoadTreePages());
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
    try {
      const items = await api.attachmentsAt(parentId);
      setAttachmentsByParent((current) => ({ ...current, [treeKey(parentId)]: items }));
    } catch (error) {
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

  function persistSidebarWidth() {
    try {
      window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(sidebarWidth()));
    } catch {
      // Ignore storage failures; resizing still works for this session.
    }
  }

  function startSidebarResize(event: PointerEvent) {
    if (event.button !== 0) return;
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = sidebarWidth();
    const previousCursor = document.body.style.cursor;
    const previousSelect = document.body.style.userSelect;
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
    const onMove = (moveEvent: PointerEvent) => {
      setSidebarWidth(clampSidebarWidth(startWidth + moveEvent.clientX - startX));
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      document.body.style.cursor = previousCursor;
      document.body.style.userSelect = previousSelect;
      persistSidebarWidth();
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  function handleResizerKeyDown(event: KeyboardEvent) {
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
    event.preventDefault();
    const delta = event.key === "ArrowLeft" ? -16 : 16;
    setSidebarWidth((width) => clampSidebarWidth(width + delta));
    persistSidebarWidth();
  }

  function toggleSidebar() {
    const collapsed = !sidebarCollapsed();
    setSidebarCollapsed(collapsed);
    persistSidebarCollapsed(collapsed);
  }

  function closeMobileSidebar() {
    if (!isMobileViewport()) return;
    setSidebarCollapsed(true);
    persistSidebarCollapsed(true);
  }

  function mobileNavigate(mode: "notes" | "search" | "tasks" | "limbo") {
    setSidebarMode(mode);
    if (mode === "search") {
      if (activeSearchId()) {
        setMainView("search");
        setSidebarCollapsed(false);
      } else {
        setSidebarCollapsed(true);
        searchInput?.focus();
      }
      return;
    }
    if (mainView() === "search") setMainView("note");
    setSidebarCollapsed(false);
    if (mode === "tasks") void loadTasks();
  }

  function togglePdfHeader() {
    const collapsed = !pdfHeaderCollapsed();
    setPdfHeaderCollapsed(collapsed);
    persistStoredBoolean(PDF_HEADER_COLLAPSED_STORAGE_KEY, collapsed);
  }

  function cancelAutoSaveTimer() {
    if (debounceTimer !== undefined) {
      window.clearTimeout(debounceTimer);
      debounceTimer = undefined;
    }
  }

  function scheduleAutoSave(delay = 800) {
    cancelAutoSaveTimer();
    // markDirty() bloqueia novas gravações durante conflito; keepLocalVersion()
    // chama esta função depois de transformar o conflito em alteração local.
    debounceTimer = window.setTimeout(() => {
      debounceTimer = undefined;
      void flushPendingSave();
    }, delay);
  }

  function markDirty() {
    editRevision += 1;
    setMessage("");
    if (saveState() === "conflict") return;
    setSaveState("dirty");
    scheduleAutoSave();
  }

  function updateTitle(value: string) {
    setTitle(value);
    const id = selectedId();
    if (id) setTitleOverrides((items) => ({ ...items, [id]: value }));
    markDirty();
  }

  const noteUpdatedAt = () => note()?.updatedAt;

  async function flushPendingSave(): Promise<boolean> {
    cancelAutoSaveTimer();

    if (activeSave) {
      await activeSave;
      if (saveState() === "dirty") return flushPendingSave();
      return saveState() === "saved";
    }

    const current = note();
    if (!current || saveState() === "saved") return true;
    if (saveState() === "conflict") return false;
    if (saveState() !== "dirty" && saveState() !== "error") return false;

    const session = noteSession;
    const revision = editRevision;
    const snapshot = { title: title(), content: content(), document: richDocument() };
    setSaveState("saving");
    setMessage("");

    const task = (async () => {
      try {
        const payload = snapshot.document
          ? { title: snapshot.title, document: snapshot.document, expectedUpdatedAt: current.updatedAt }
          : { title: snapshot.title, content: snapshot.content, expectedUpdatedAt: current.updatedAt };
        const saved = await api.updateNote(current.id, payload);
        if (session === noteSession && selectedId() === current.id) {
          setNote(saved);
          loadNoteRecommendations(saved.id);
          setTitleOverrides((items) => ({ ...items, [saved.id]: saved.title }));
          if (editRevision === revision) {
            setSaveState("saved");
            setMessage("");
          } else {
            setSaveState("dirty");
          }
          if (sidebarMode() === "tasks") void loadTasks();
        }
      } catch (error) {
        if (session === noteSession && selectedId() === current.id) {
          if (error instanceof APIError && error.status === 409) {
            try {
              const remote = await api.note(current.id);
              if (session === noteSession && selectedId() === current.id) {
                setConflictRemote(remote);
                setSaveState("conflict");
                setMessage("A nota mudou em outra janela. Suas alterações locais foram preservadas.");
              }
            } catch (loadError) {
              setSaveState("error");
              setMessage(loadError instanceof Error ? loadError.message : "Não foi possível consultar a versão atual");
            }
          } else if (editRevision !== revision) {
            setSaveState("dirty");
            setMessage(error instanceof Error ? error.message : "Falha ao salvar; tentando novamente");
          } else {
            setSaveState("error");
            setMessage(error instanceof Error ? error.message : "Falha ao salvar");
          }
        }
      }
    })();

    activeSave = task;
    await task;
    if (activeSave === task) activeSave = null;

    // Edits made while a request was in flight are sent afterward using the
    // updated version returned by the previous request.
    if (saveState() === "dirty") return flushPendingSave();
    return saveState() === "saved";
  }

  function saveStatusText() {
    switch (saveState()) {
      case "saved": return "Salvo";
      case "dirty": return "Alterações pendentes…";
      case "saving": return "Salvando…";
      case "error": return "Falha ao salvar";
      case "conflict": return "Conflito de edição";
    }
  }

  function keepLocalVersion() {
    const remote = conflictRemote();
    if (!remote) return;
    // This is an explicit choice to overwrite the newer server version.
    setNote(remote);
    setConflictRemote(null);
    setSaveState("dirty");
    setMessage("Salvando sua versão sobre a versão mais recente…");
    scheduleAutoSave(0);
  }

  function useRemoteVersion() {
    const remote = conflictRemote();
    if (!remote) return;
    setNote(remote);
    setTitle(remote.title);
    setContent(remote.content);
    setDrawingRevision((revision) => revision + 1);
    setRichDocument(remote.document ?? null);
    setTitleOverrides((items) => ({ ...items, [remote.id]: remote.title }));
    setConflictRemote(null);
    editRevision = 0;
    setSaveState("saved");
    setMessage("Versão mais recente carregada. Suas alterações locais foram descartadas.");
  }

  async function loadInheritedAttributes(id: string) {
    try {
      const items = await api.inheritedAttributes(id);
      if (selectedId() === id) {
        setInheritedAttributes(items);
        setInheritedAttributeError("");
      }
    } catch (error) {
      if (selectedId() === id) {
        setInheritedAttributeError(error instanceof Error ? error.message : "Falha ao carregar atributos herdados");
      }
    }
  }

  async function loadBacklinks(id: string) {
    try {
      const items = await api.backlinks(id);
      if (selectedId() === id) { setBacklinks(items); setBacklinkError(""); }
    } catch (error) {
      if (selectedId() === id) setBacklinkError(error instanceof Error ? error.message : "Falha ao carregar backlinks");
    }
  }

  async function loadLinks(id: string) {
    try {
      const items = await api.links(id);
      if (selectedId() === id) { setOutgoingLinks(items); setOutgoingLinkError(""); }
    } catch (error) {
      if (selectedId() === id) setOutgoingLinkError(error instanceof Error ? error.message : "Falha ao carregar links de saída");
    }
  }
  function clearRecommendationTimer() {
    if (recommendationTimer !== undefined) {
      window.clearTimeout(recommendationTimer);
      recommendationTimer = undefined;
    }
  }

  function loadNoteRecommendations(id: string) {
    const request = ++recommendationRequest;
    clearRecommendationTimer();
    setNoteRecommendations(null);
    setRecommendationError("");
    void fetchNoteRecommendations(id, request, 0);
  }

  async function fetchNoteRecommendations(id: string, request: number, attempt: number) {
    try {
      const result = await api.noteRecommendations(id);
      if (request !== recommendationRequest || selectedId() !== id) return;
      setNoteRecommendations(result);
      if (result.status === "indexing" && attempt < 120) {
        recommendationTimer = window.setTimeout(() => {
          recommendationTimer = undefined;
          void fetchNoteRecommendations(id, request, attempt + 1);
        }, 2000);
      }
    } catch (error) {
      if (request !== recommendationRequest || selectedId() !== id) return;
      setRecommendationError(error instanceof Error ? error.message : "Falha ao carregar recomendações");
    }
  }

  async function revealNote(id: string, request: number, preferredBranch?: string) {
    try {
      const path = await api.notePath(id, preferredBranch);
      if (request !== openRequest) return;
      let parent: string | null = null;
      for (const step of path) {
        const key = treeKey(parent);
        // A refresh may already be in flight. Wait for it before paging.
        while (treeCollections()[key]?.loading) {
          await new Promise<void>(resolve => window.setTimeout(resolve, 20));
          if (request !== openRequest) return;
        }
        let collection = treeCollections()[key];
        if (!collection?.loaded) {
          await loadTreePage(parent);
          collection = treeCollections()[key];
        }
        while (collection && !collection.items.some(item => item.branchId === step.branchId) &&
               !collection.error && collection.items.length < collection.total) {
          const before = collection.items.length;
          await loadTreePage(parent);
          if (request !== openRequest) return;
          collection = treeCollections()[key];
          if (!collection || collection.items.length <= before) break;
        }
        if (!collection?.items.some(item => item.branchId === step.branchId)) return;
        if (step.noteId !== id) setBranchExpanded(step.branchId, true);
        parent = step.noteId;
      }
      if (request !== openRequest) return;
      setSelectedBranchId(path[path.length - 1]?.branchId ?? null);
      window.requestAnimationFrame(() => {
        if (request !== openRequest || !treeViewport) return;
        const index = visibleTreeEntries().findIndex(entry => entry.kind === "note" && entry.node.branchId === selectedBranchId());
        if (index < 0) return;
        const top = index * TREE_ROW_HEIGHT;
        const height = treeViewport.clientHeight;
        if (top < treeViewport.scrollTop || top + TREE_ROW_HEIGHT > treeViewport.scrollTop + height) {
          treeViewport.scrollTop = Math.max(0, top - height / 2);
          setScrollTop(treeViewport.scrollTop);
        }
      });
    } catch (error) {
      if (request === openRequest) setMessage(error instanceof Error ? error.message : "Não foi possível localizar a nota na árvore");
    }
  }

  async function openNote(id: string, branchId?: string, options?: { preserveSidebar?: boolean; reveal?: TaskRevealTarget }) {
    setMainView("note");
    if (!options?.preserveSidebar) setSidebarMode("notes");
    if (id === selectedId() && !selectedAttachment()) {
      const request = ++openRequest;
      setTaskReveal(options?.preserveSidebar ? options.reveal ?? null : null);
      await revealNote(id, request, branchId);
      closeMobileSidebar();
      return;
    }
    const request = ++openRequest;
    if (!(await flushPendingSave())) return;
    if (request !== openRequest) return;

    setMessage("");
    setTreeMenu(null);
    setShowFloatingDetails(false);
    try {
      const result = await api.note(id);
      const [loadedAttributes, loadedInheritedAttributes] = await Promise.all([
        api.attributes(id),
        api.inheritedAttributes(id),
      ]);
      if (request !== openRequest) return;
      cancelAutoSaveTimer();
      noteSession += 1;
      editRevision = 0;
      setInspectorOpen(initialStoredBoolean(`notes-core.inspector-open.${id}`));
      setSelectedAttachment(null);
      setRenamingAttachment(false);
      setImageViewerOpen(false);
      setSelectedId(id);
      loadNoteRecommendations(id);
      setNote(result);
      setTitle(result.title);
      setContent(result.content);
      setRichDocument(result.document ?? null);
      setAttributes(loadedAttributes);
      setInheritedAttributes(loadedInheritedAttributes);
      setInheritedAttributeError("");
      setBacklinks([]);
      setBacklinkError("");
      setOutgoingLinks([]);
      setOutgoingLinkError("");
      void loadBacklinks(id);
      void loadLinks(id);
      void loadTreeAttachments(id);
      setConflictRemote(null);
      setSaveState("saved");
      setTaskReveal(options?.preserveSidebar ? options.reveal ?? null : null);
      await revealNote(id, request);
      closeMobileSidebar();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível abrir a nota");
    }
  }

  async function openAttachment(item: Attachment) {
    setInspectorOpen(false);
    ++openRequest;
    if (!(await flushPendingSave())) return;
    cancelAutoSaveTimer();
    noteSession += 1;
    editRevision = 0;
    setTreeMenu(null);
    setShowFloatingDetails(false);
    setTaskReveal(null);
    setSelectedId(null);
    recommendationRequest += 1;
    clearRecommendationTimer();
    setNoteRecommendations(null);
    setRecommendationError("");
    setNote(null);
    setTitle("");
    setContent("");
    setRichDocument(null);
    setAttributes([]);
    setInheritedAttributes([]);
    setBacklinks([]);
    setOutgoingLinks([]);
    setOutgoingLinkError("");
    setConflictRemote(null);
    setSaveState("saved");
    setMessage("");
    setRenamingAttachment(false);
    setImageViewerOpen(false);
    setSelectedAttachment(item);
    closeMobileSidebar();
  }

  async function createNote(parentId: string | null, type: NoteType = "text", branchId?: string) {
    setMainView("note");
    setSidebarMode("notes");
    if (!(await flushPendingSave())) return;
    setBusy(true);
    setMessage("");
    try {
      const created = await api.createNote(type === "text"
        ? {
            title: "Nova nota",
            type,
            document: { type: "doc", content: [{ type: "paragraph" }] },
            parentId,
          }
        : {
            title: type === "drawing" ? "Novo desenho" : type === "spreadsheet" ? "Nova planilha" : type === "mindmap" ? "Novo mapa mental" : "Novo código",
            type,
            content: "",
            parentId,
          });
      setChildOrderRevision((revision) => revision + 1);
      if (!parentId) await refreshTree();
      await openNote(created.id);
      if (parentId && branchId) {
        await loadTreePage(parentId, true);
        setBranchExpanded(branchId, true);
      }
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível criar a nota");
    } finally {
      setBusy(false);
    }
  }

  async function createNoteFromLink(linkTitle: string): Promise<NoteSuggestion | null> {
    const cleanTitle = linkTitle.trim();
    if (!cleanTitle) return null;
    setBusy(true);
    setMessage("");
    try {
      const created = await api.createNote({
        title: cleanTitle,
        type: "text",
        document: { type: "doc", content: [{ type: "paragraph" }] },
        parentId: null,
      });
      setTitleOverrides((items) => ({ ...items, [created.id]: created.title }));
      await refreshTree();
      setMessage(`Nota "${created.title}" criada a partir do link.`);
      return { noteId: created.id, title: created.title, type: created.type };
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível criar a nota a partir do link");
      return null;
    } finally {
      setBusy(false);
    }
  }

  async function saveNote() {
    await flushPendingSave();
  }

  function requestDeleteNote(noteId: string, noteTitle: string) {
    setTreeMenu(null);
    setPendingDelete({ noteId, noteTitle });
  }

  async function deleteNoteToLimbo(noteId: string, noteTitle: string) {
    const openNoteId = note()?.id ?? selectedId() ?? null;
    const isOpenNote = note()?.id === noteId || selectedId() === noteId;
    if (isOpenNote && !(await flushPendingSave())) return;
    try {
      await api.deleteNote(noteId);
      let closeOpenNote = isOpenNote;
      if (!closeOpenNote && openNoteId) {
        try {
          await api.note(openNoteId);
        } catch (error) {
          // Deleting a note also moves its active descendants to the Limbo.
          // If the open note is no longer available, close it instead of
          // leaving a deleted note editable on screen.
          if (error instanceof APIError && error.status === 404) closeOpenNote = true;
        }
      }
      const attachment = selectedAttachment();
      if (attachment && (attachment.noteId === noteId || attachment.parentId === noteId)) {
        setSelectedAttachment(null);
      }
      setChildOrderRevision((revision) => revision + 1);
      if (closeOpenNote) {
        cancelAutoSaveTimer();
        noteSession += 1;
        editRevision = 0;
      }
      const attachmentParents = Object.keys(attachmentsByParent())
        .filter((key) => key !== noteId && key !== ROOT_TREE_KEY);
      await Promise.all([
        refreshTree(),
        loadTreeAttachments(null),
        ...attachmentParents.map((parentId) => loadTreeAttachments(parentId)),
      ]);
      if (closeOpenNote) {
        setNote(null);
        setShowFloatingDetails(false);
        setSelectedId(null);
        setTitle("");
        setContent("");
        setRichDocument(null);
        setAttributes([]);
        setInheritedAttributes([]);
        setBacklinks([]);
        setOutgoingLinks([]);
        setOutgoingLinkError("");
        setConflictRemote(null);
        setSaveState("saved");
      }
      setMessage(`“${noteTitle}” e suas subnotas foram movidas para o Limbo`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Falha ao excluir nota");
    }
  }

  async function refreshAfterLimboRestore(_noteId: string, includeDescendants: boolean, restored: number) {
    setChildOrderRevision((revision) => revision + 1);
    const attachmentParents = Object.keys(attachmentsByParent())
      .filter((key) => key !== ROOT_TREE_KEY);
    await Promise.all([
      refreshTree(),
      loadTreeAttachments(null),
      ...attachmentParents.map((parentId) => loadTreeAttachments(parentId)),
    ]);
    if (includeDescendants) {
      setMessage(restored > 1 ? `${restored} notas e sua hierarquia foram restauradas` : "Nota e hierarquia restauradas");
    } else {
      setMessage("Nota restaurada");
    }
  }

  function deleteCurrentNote() {
    const current = note();
    if (!current) return;
    requestDeleteNote(current.id, title().trim() || current.title);
  }

  async function moveBranch(branchId: string, parentId: string | null, position?: number) {
    setMessage("");
    try {
      await api.updateBranch(branchId, parentId, position);
      setChildOrderRevision((revision) => revision + 1);
      await refreshTree();
      const currentId = selectedId();
      if (currentId) void loadInheritedAttributes(currentId);
      setMessage("Hierarquia atualizada");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível mover a ramificação");
    }
  }

  function findCachedAttachment(attachmentId: string): Attachment | undefined {
    for (const items of Object.values(attachmentsByParent())) {
      const match = items.find((item) => item.id === attachmentId);
      if (match) return match;
    }
    const selected = selectedAttachment();
    return selected?.id === attachmentId ? selected : undefined;
  }

  async function moveAttachmentById(attachmentId: string, parentId: string | null, position?: number) {
    const item = findCachedAttachment(attachmentId);
    if (!item) {
      setMessage("Anexo não encontrado na árvore.");
      return;
    }
    const sameParent = (item.parentId ?? null) === parentId;
    if (sameParent && position === undefined) return;
    setMessage("");
    try {
      const moved = await api.moveAttachment(item.id, parentId, position);
      setChildOrderRevision((revision) => revision + 1);
      if (sameParent && position !== undefined) {
        setAttachmentsByParent((current) => {
          const items = current[treeKey(parentId)] ?? [];
          const rest = items.filter((entry) => entry.id !== moved.id);
          const index = Math.max(0, Math.min(position, rest.length));
          rest.splice(index, 0, moved);
          return { ...current, [treeKey(parentId)]: rest };
        });
      } else {
        setAttachmentsByParent((current) => {
          const next: Record<string, Attachment[]> = {};
          for (const [key, items] of Object.entries(current)) {
            next[key] = items.filter((entry) => entry.id !== moved.id);
          }
          const targetKey = treeKey(parentId);
          next[targetKey] = [...(next[targetKey] ?? []), moved];
          return next;
        });
      }
      if (selectedAttachment()?.id === moved.id) setSelectedAttachment(moved);
      if (!sameParent) {
        if (parentId) {
          expandBranchesForNote(parentId);
          await refreshTree();
          const targetCollection = treeCollections()[parentId];
          if (!targetCollection?.loaded || targetCollection.error) await loadTreePage(parentId, true);
        } else {
          await refreshTree();
        }
      }
      await Promise.all([
        loadTreeAttachments(parentId),
        ...(!sameParent ? [loadTreeAttachments(item.parentId)] : []),
      ]);
      setMessage(sameParent
        ? `Anexo "${moved.fileName}" reordenado.`
        : `"${moved.fileName}" movido para ${parentId ? `"${noteTitleById(parentId)}"` : "a raiz"}.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível mover o anexo");
    }
  }

  function dropBranchOnRoot(event: DragEvent) {
    event.preventDefault();
    const transfer = event.dataTransfer;
    if (!transfer) return;
    const attachmentId = transfer.getData(ATTACHMENT_DRAG_MIME);
    if (attachmentId) {
      void moveAttachmentById(attachmentId, null);
      return;
    }
    const branchId = transfer.getData("text/plain");
    const rootTotal = treeCollections()[ROOT_TREE_KEY]?.total ?? rootNodes().length;
    if (branchId) void moveBranch(branchId, null, rootTotal);
  }

  async function linkSelectedNote(parentId: string, parentTitle: string) {
    const childId = selectedId();
    if (!childId || childId === parentId) return;
    setMessage("");
    try {
      await api.createBranch(parentId, childId);
      setChildOrderRevision((revision) => revision + 1);
      expandBranchesForNote(parentId);
      await refreshTree();
      const targetCollection = treeCollections()[parentId];
      if (!targetCollection?.loaded || targetCollection.error) await loadTreePage(parentId, true);
      void loadInheritedAttributes(childId);
      const childTitle = title().trim() || note()?.title || "Nota sem título";
      setMessage(`"${childTitle}" agora também aparece dentro de "${parentTitle}". A localização anterior foi mantida.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar a nota aqui");
    }
  }

  async function unlinkBranch(branchId: string, parentId?: string) {
    try {
      await api.deleteBranch(branchId);
      setChildOrderRevision((revision) => revision + 1);
      await refreshTree();
      const currentId = selectedId();
      if (currentId) void loadInheritedAttributes(currentId);
      setMessage("Localização removida. A nota e seu conteúdo foram mantidos.");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível desvincular esta localização");
    }
  }

  async function addAttribute(event: SubmitEvent) {
    event.preventDefault();
    const current = note();
    const name = attributeName().trim();
    const rawValue = attributeValue().trim();
    if (!current || !name) return;

    const isTagsAttribute = name.toLocaleLowerCase() === "tags";
    const values = isTagsAttribute
      ? rawValue.split(",").map((value) => value.trim()).filter((value, index, items) =>
          value !== "" && items.findIndex((item) => item.toLocaleLowerCase() === value.toLocaleLowerCase()) === index,
        )
      : [rawValue];

    if (isTagsAttribute && values.length === 0) return;

    const created: Attribute[] = [];
    try {
      for (const value of values) {
        const duplicate = isTagsAttribute && attributes().some((item) =>
          item.name.trim().toLocaleLowerCase() === name.toLocaleLowerCase() &&
          item.value.trim().toLocaleLowerCase() === value.toLocaleLowerCase(),
        );
        if (duplicate) continue;
        created.push(await api.createAttribute(current.id, {
          name,
          value,
          isInheritable: attributeInheritable(),
        }));
      }

      if (selectedId() === current.id && created.length > 0) {
        setAttributes((items) => [...items, ...created]);
        loadNoteRecommendations(current.id);
      }
      if (created.length === 0 && isTagsAttribute) {
        setMessage("Todas as tags informadas já existem");
      } else {
        setAttributeName("");
        setAttributeValue("");
        setAttributeInheritable(false);
        setMessage(isTagsAttribute
          ? `${created.length} tag(s) adicionada(s)`
          : "Atributo adicionado");
      }
    } catch (error) {
      if (selectedId() === current.id) {
        if (created.length > 0) setAttributes((items) => [...items, ...created]);
        loadNoteRecommendations(current.id);
      }
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar o atributo");
    }
  }

  async function removeAttribute(attributeId: string) {
    try {
      await api.deleteAttribute(attributeId);
      setAttributes((items) => items.filter((item) => item.id !== attributeId));
      const currentId = selectedId();
      if (currentId) loadNoteRecommendations(currentId);
      setMessage("Atributo removido");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível remover o atributo");
    }
  }

  async function addSuggestedTag(tag: SuggestedTag) {
    const current = note();
    if (!current) return;
    const alreadyExists = attributes().some((item) =>
      item.name.trim().toLocaleLowerCase() === tag.name.trim().toLocaleLowerCase() &&
      item.value.trim().toLocaleLowerCase() === tag.value.trim().toLocaleLowerCase(),
    );
    if (alreadyExists) return;
    try {
      const created = await api.createAttribute(current.id, { name: tag.name, value: tag.value, isInheritable: false });
      if (selectedId() !== current.id) return;
      setAttributes((items) => [...items, created]);
      loadNoteRecommendations(current.id);
      setMessage("Tag adicionada");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar a tag sugerida");
    }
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

  async function uploadNoteAttachment(file: File, targetNoteId = note()?.id) {
    if (!targetNoteId || attachmentBusy()) return;
    setAttachmentBusy(true);
    try {
      const created = await api.uploadAttachment(targetNoteId, file);
      setChildOrderRevision((revision) => revision + 1);
      setAttachmentsByParent((currentMap) => ({
        ...currentMap,
        [treeKey(targetNoteId)]: [...(currentMap[treeKey(targetNoteId)] ?? []), created],
      }));
      expandBranchesForNote(targetNoteId);
      await refreshTree();
      await Promise.all([loadTreePage(targetNoteId, true), loadTreeAttachments(targetNoteId)]);
      setMessage(`"${created.fileName}" foi anexado como nota de arquivo.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível anexar o arquivo");
    } finally {
      setAttachmentBusy(false);
    }
  }

  function requestUploadToNote(noteId: string) {
    setTreeMenu(null);
    setPendingAttachmentNoteId(noteId);
    contextAttachmentInput?.click();
  }

  function handleNoteScroll(event: Event) {
    const container = event.currentTarget as HTMLElement;
    const header = container.querySelector<HTMLElement>(".note-header, .drawing-title-bar");
    const containerRect = container.getBoundingClientRect();
    const headerRect = header?.getBoundingClientRect();
    if (headerRect && containerRect.height > 0 && headerRect.height > 0) {
      setShowFloatingDetails(headerRect.bottom <= containerRect.top + 8);
      return;
    }
    setShowFloatingDetails(container.scrollTop > 120);
  }

  function requestDeleteAttachment(item: Attachment) {
    setTreeMenu(null);
    setPendingAttachmentDelete(item);
  }

  function startRenamingAttachment(item: Attachment) {
    setAttachmentNameDraft(item.fileName);
    setRenamingAttachment(true);
    setMessage("");
  }

  function cancelRenamingAttachment() {
    setRenamingAttachment(false);
    setAttachmentNameDraft("");
  }

  async function saveAttachmentName() {
    const current = selectedAttachment();
    if (!current || attachmentRenameBusy()) return;
    const name = attachmentNameDraft().trim();
    if (!name) {
      setMessage("Informe um nome para o anexo");
      return;
    }
    setAttachmentRenameBusy(true);
    try {
      const renamed = await api.renameAttachment(current.id, name);
      setAttachmentsByParent((currentMap) => {
        const next: Record<string, Attachment[]> = {};
        for (const [key, items] of Object.entries(currentMap)) {
          next[key] = items.map((entry) => entry.id === renamed.id ? renamed : entry);
        }
        return next;
      });
      if (selectedAttachment()?.id === renamed.id) {
        setSelectedAttachment(renamed);
      }
      setRenamingAttachment(false);
      setAttachmentNameDraft("");
      setChildOrderRevision((revision) => revision + 1);
      setMessage(`Anexo renomeado para "${renamed.fileName}".`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível renomear o anexo");
    } finally {
      setAttachmentRenameBusy(false);
    }
  }

  async function removeNoteAttachment(item: Attachment) {
    try {
      await api.deleteAttachment(item.id);
      setChildOrderRevision((revision) => revision + 1);
      setAttachmentsByParent((currentMap) => {
        const next: Record<string, Attachment[]> = {};
        for (const [key, items] of Object.entries(currentMap)) {
          next[key] = items.filter((entry) => entry.id !== item.id);
        }
        return next;
      });
      if (selectedAttachment()?.id === item.id) {
        setSelectedAttachment(null);
        setRenamingAttachment(false);
        setImageViewerOpen(false);
      }
      await refreshTree();
      if (item.parentId) void loadTreeAttachments(item.parentId);
      setMessage(`Anexo "${item.fileName}" excluído.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível remover o anexo");
    }
  }

  function formatAttachmentSize(size: number): string {
    if (size < 1024) return `${size} B`;
    if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
    return `${(size / (1024 * 1024)).toFixed(1)} MB`;
  }

  function attachmentIcon(item: Attachment) {
    return item.mediaType.startsWith("image/") ? "image" : "paperclip";
  }

  function attachmentKindLabel(item: Attachment): string {
    if (item.mediaType.startsWith("image/")) return "Imagem";
    if (item.mediaType.startsWith("text/")) return "Texto";
    if (item.mediaType === "application/pdf") return "PDF";
    return item.mediaType || "Arquivo";
  }

  function isPdfAttachment(item: Attachment): boolean {
    return item.mediaType.split(";")[0]?.trim().toLowerCase() === "application/pdf";
  }

  function noteTitleById(noteId: string): string {
    for (const collection of Object.values(treeCollections())) {
      for (const item of collection.items) {
        if (item.noteId === noteId) return item.title;
      }
    }
    return noteId === note()?.id ? title() || note()?.title || "Nota" : "Nota";
  }

  async function loadSearchSession(id: string, query: string) {
    setSearchSessions(current => current.map(item => item.id === id
      ? { ...item, loading: true, error: "" }
      : item));
    try {
      const response = await api.hybridSearch(query);
      setSearchSessions(current => current.map(item => item.id === id
        ? { ...item, response, loading: false, error: "" }
        : item));
    } catch (error) {
      setSearchSessions(current => current.map(item => item.id === id
        ? { ...item, loading: false, error: error instanceof Error ? error.message : "Falha na pesquisa" }
        : item));
    }
  }

  async function search(event: SubmitEvent) {
    event.preventDefault();
    const query = searchQuery().trim();
    setTreeMenu(null);
    if (!query) return;
    const id = `search-${Date.now()}-${++searchSessionSerial}`;
    setSearchSessions(current => [...current, { id, query, response: null, loading: true, error: "" }]);
    setActiveSearchId(id);
    setSidebarMode("search");
    setMainView("search");
    void loadSearchSession(id, query);
  }

  function selectSearchSession(id: string) {
    setActiveSearchId(id);
    setSidebarMode("search");
    setMainView("search");
    closeMobileSidebar();
    const session = searchSessions().find(item => item.id === id);
    if (session && !session.response && !session.loading) void loadSearchSession(id, session.query);
  }

  function closeSearchSession(id: string) {
    const remaining = searchSessions().filter(item => item.id !== id);
    setSearchSessions(remaining);
    if (activeSearchId() === id) {
      const next = remaining[remaining.length - 1];
      setActiveSearchId(next?.id ?? null);
      if (next) {
        setSidebarMode("search");
        setMainView("search");
      } else {
        setMainView("note");
      }
    }
  }

  function searchSnippetParts(result: HybridSearchResult): { text: string; kind?: string }[] {
    const chars = Array.from(result.snippet);
    const ranges = [...(result.highlights ?? [])]
      .filter(item => item.start >= 0 && item.end > item.start && item.start < chars.length)
      .sort((a, b) => a.start - b.start);
    const parts: { text: string; kind?: string }[] = [];
    let cursor = 0;
    for (const range of ranges) {
      const start = Math.min(range.start, chars.length);
      const end = Math.min(range.end, chars.length);
      if (start < cursor || end <= start) continue;
      if (start > cursor) parts.push({ text: chars.slice(cursor, start).join("") });
      parts.push({ text: chars.slice(start, end).join(""), kind: range.kind });
      cursor = end;
    }
    if (cursor < chars.length) parts.push({ text: chars.slice(cursor).join("") });
    return parts.length > 0 ? parts : [{ text: result.snippet }];
  }

  function clearSearch() {
    setSearchQuery("");
    searchInput?.focus();
  }

  async function loadTasks() {
    const request = ++taskRequest;
    setTasksLoading(true);
    setTasksError("");
    try {
      const result = await api.tasks();
      if (request !== taskRequest) return;
      setTasks(result);
    } catch (error) {
      if (request !== taskRequest) return;
      setTasksError(error instanceof Error ? error.message : "Falha ao carregar tarefas");
    } finally {
      if (request === taskRequest) setTasksLoading(false);
    }
  }

  async function openTask(task: TaskItem) {
    const reveal: TaskRevealTarget = {
      key: `${Date.now()}-${++taskRevealSerial}`,
      marker: task.marker,
      occurrence: task.occurrence,
    };
    await openNote(task.noteId, undefined, { preserveSidebar: true, reveal });
  }

  function taskExcerptParts(task: TaskItem): { text: string; marker?: boolean }[] {
    const needle = `${task.marker}:`;
    const index = task.excerpt.indexOf(needle);
    if (index < 0) return [{ text: task.excerpt }];
    const parts: { text: string; marker?: boolean }[] = [];
    if (index > 0) parts.push({ text: task.excerpt.slice(0, index) });
    parts.push({ text: needle, marker: true });
    if (index + needle.length < task.excerpt.length) {
      parts.push({ text: task.excerpt.slice(index + needle.length) });
    }
    return parts;
  }

  async function runMenuAction(action: () => Promise<void> | void) {
    let pending: Promise<void> | void;
    try {
      pending = action();
    } finally {
      setTreeMenu(null);
    }
    await pending;
  }

  const warnBeforeUnload = (event: BeforeUnloadEvent) => {
    if (["dirty", "saving", "error", "conflict"].includes(saveState())) {
      event.preventDefault();
      event.returnValue = "";
    }
  };
  const closeMenuOnEscape = (event: KeyboardEvent) => {
    if (event.key === "Escape") setTreeMenu(null);
  };
  const closeMenuOnResize = () => {
    setTreeMenu(null);
    // Crossing the mobile breakpoint restores the preference for that layout
    // without overwriting the desktop sidebar state.
    setSidebarCollapsed(initialSidebarCollapsed());
  };
  onSettled(() => {
    window.addEventListener("beforeunload", warnBeforeUnload);
    window.addEventListener("keydown", closeMenuOnEscape);
    window.addEventListener("resize", closeMenuOnResize);
    // Initial loading runs after the first render settles: component bodies
    // are pure scopes in Solid 2 and reject synchronous signal writes.
    void refreshRoot();
    void loadTreeAttachments(null);
    void api.settings()
      .then((settings) => setTextNoteFontSize(clampTextNoteFontSize(settings.textNoteFontSize ?? DEFAULT_TEXT_NOTE_FONT_SIZE)))
      .catch(() => { /* mantém o tamanho padrão se as configurações não puderem ser carregadas */ });
    return () => {
      cancelAutoSaveTimer();
      window.removeEventListener("beforeunload", warnBeforeUnload);
      window.removeEventListener("keydown", closeMenuOnEscape);
      window.removeEventListener("resize", closeMenuOnResize);
    };
  });

  function toggleInspector() {
    const next = !inspectorOpen();
    setInspectorOpen(next);
    const id = selectedId();
    if (id) persistStoredBoolean(`notes-core.inspector-open.${id}`, next);
  }

  function renderNoteActions() {
    return (
      <div class="toolbar-actions note-actions">
        <span class={`save-indicator save-${saveState()}`} role="status">{saveStatusText()}</span>
        <Show when={message()}><span class="save-message">{message()}</span></Show>
        <button
          class="button button-ghost"
          type="button"
          disabled={attachmentBusy()}
          title="Anexar arquivo (aparece como nota de arquivo)"
          onClick={() => attachmentInput?.click()}
        >
          <Icon name="upload" size={14} /><span>{attachmentBusy() ? "Enviando…" : "Anexar"}</span>
        </button>
        <input
          ref={attachmentInput}
          class="visually-hidden-input"
          type="file"
          tabindex="-1"
          aria-hidden="true"
          onChange={(event) => {
            const input = event.currentTarget;
            const selected = input.files?.[0];
            if (selected) void uploadNoteAttachment(selected);
            input.value = "";
          }}
        />
        <Show when={saveState() === "conflict"} fallback={
          <>
            <button class="button button-ghost danger" type="button" title="Excluir permanentemente a nota" onClick={deleteCurrentNote}>
              <Icon name="trash" size={14} /><span>Excluir</span>
            </button>
          </>
        }>
          <button class="button button-ghost" type="button" onClick={useRemoteVersion}>Usar versão remota</button>
          <button class="button button-primary" type="button" onClick={keepLocalVersion}>Manter minha versão</button>
        </Show>
        <button
          class={inspectorOpen() ? "button button-ghost active" : "button button-ghost"}
          type="button"
          title="Mostrar ou ocultar detalhes da nota"
          aria-pressed={inspectorOpen() ? "true" : "false"}
          onClick={toggleInspector}
        >
          <Icon name="panel-right" size={14} /><span>Detalhes</span>
        </button>
      </div>
    );
  }

  return (
    <div class="app-shell" style={{ "--text-note-font-size": `${textNoteFontSize()}px` }}>
      <header class="topbar">
        <button
          class="icon-button sidebar-toggle"
          type="button"
          title={sidebarCollapsed() ? "Mostrar barra lateral" : "Recolher barra lateral"}
          aria-label={sidebarCollapsed() ? "Mostrar barra lateral" : "Recolher barra lateral"}
          aria-controls="workspace-sidebar"
          aria-expanded={sidebarCollapsed() ? "false" : "true"}
          onClick={toggleSidebar}
        >
          <Icon name="panel-left" size={16} />
        </button>
        <div class="brand">
          <img class="brand-mark-img" src="/brand/core-mark.png" alt="" aria-hidden="true" />
          <img class="brand-wordmark" src="/brand/core-wordmark.png" alt="Core" />
        </div>
        <form class="search-form" onSubmit={search}>
          <span class="search-icon"><Icon name="search" size={15} /></span>
          <input
            ref={searchInput}
            aria-label="Pesquisar notas"
            placeholder="Pesquisar notas… (title:, label:, parent:, in:)"
            title="Pesquisa textual ou filtros: title:termo, label:nome=valor, parent:id, in:id"
            value={searchQuery()}
            onInput={(event) => setSearchQuery(event.currentTarget.value)}
          />
          <Show when={searchQuery().length > 0}>
            <button class="search-clear" type="button" title="Limpar pesquisa" aria-label="Limpar pesquisa" onClick={clearSearch}>
              <Icon name="x" size={13} />
            </button>
          </Show>
          <kbd>Enter</kbd>
        </form>
        <div class="topbar-actions">
          <button class="button button-ghost" type="button" onClick={() => setCaptureOpen(true)}>Capturar web</button>
          <button class="button button-ghost" type="button" onClick={() => setSettingsOpen(true)}>
            Configurações
          </button>
          <Show when={props.onLogout}>
            <button class="button button-ghost session-logout" type="button" title="Encerrar sessão" onClick={() => void props.onLogout?.()}>
              <Icon name="log-out" size={14} /><span>Sair</span>
            </button>
          </Show>
        </div>
        <div class="mobile-topbar-actions" aria-label="Ações rápidas">
          <button class="mobile-action-button" type="button" aria-label="Nova nota" title="Nova nota" disabled={busy()} onClick={() => setNewNoteTarget({ parentId: null })}>
            <Icon name="plus" size={16} /><span>Nova</span>
          </button>
          <button class="mobile-action-button" type="button" aria-label="Capturar web" title="Capturar web" onClick={() => setCaptureOpen(true)}>
            <Icon name="external" size={15} /><span>Capturar</span>
          </button>
          <button class="mobile-action-button" type="button" aria-label="Configurações" title="Configurações" onClick={() => setSettingsOpen(true)}>
            <Icon name="more" size={16} /><span>Ajustes</span>
          </button>
          <Show when={props.onLogout}>
            <button class="mobile-action-button mobile-logout" type="button" aria-label="Sair" title="Encerrar sessão" onClick={() => void props.onLogout?.()}>
              <Icon name="log-out" size={15} />
            </button>
          </Show>
        </div>
      </header>
      <Show when={captureOpen()}>
        <WebCaptureDialog onClose={() => setCaptureOpen(false)} onCaptured={async (created) => {
          setChildOrderRevision(revision => revision + 1);
          await refreshTree();
          await openNote(created.id);
        }} />
      </Show>
      <Show when={settingsOpen()}>
        <SettingsDialog
          onClose={() => setSettingsOpen(false)}
          onRelatedNotesLimitChange={() => {
            const currentId = selectedId();
            if (currentId) loadNoteRecommendations(currentId);
          }}
          onTextNoteFontSizeChange={(size) => setTextNoteFontSize(clampTextNoteFontSize(size))}
          onTaskMarkersChange={() => {
            if (sidebarMode() === "tasks") void loadTasks();
          }}
        />
      </Show>


      <div class="workspace">
        <Show when={!sidebarCollapsed()}>
          <button class="mobile-sidebar-backdrop" type="button" aria-label="Fechar navegação" onClick={toggleSidebar} />
        </Show>
        <Show when={!sidebarCollapsed()}>
        <aside id="workspace-sidebar" class="sidebar" style={{ width: `${sidebarWidth()}px`, flex: `0 0 ${sidebarWidth()}px` }}>
          <div class="sidebar-head">
            <div class="sidebar-heading">
              <div class="sidebar-mode-switch" role="tablist" aria-label="Modo da barra lateral" data-mode={sidebarMode()}>
                <button type="button" role="tab" aria-selected={sidebarMode() === "notes" ? "true" : "false"} class={sidebarMode() === "notes" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => { setSidebarMode("notes"); if (mainView() === "search") setMainView("note"); }}>Notas</button>
                <button type="button" role="tab" aria-selected={sidebarMode() === "search" ? "true" : "false"} class={sidebarMode() === "search" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => { setSidebarMode("search"); if (activeSearchId()) setMainView("search"); }}>Pesquisas</button>
                <button type="button" role="tab" aria-selected={sidebarMode() === "tasks" ? "true" : "false"} class={sidebarMode() === "tasks" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => { setSidebarMode("tasks"); if (mainView() === "search") setMainView("note"); void loadTasks(); }}>Tarefas</button>
                <button type="button" role="tab" aria-selected={sidebarMode() === "limbo" ? "true" : "false"} class={sidebarMode() === "limbo" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => { setSidebarMode("limbo"); if (mainView() === "search") setMainView("note"); }}>Limbo</button>
              </div>
              <Show when={sidebarMode() === "notes"}>
                <button class="icon-button" type="button" title="Nova nota" aria-label="Nova nota" disabled={busy()} onClick={() => setNewNoteTarget({ parentId: null })}>
                  <Icon name="plus" size={15} />
                </button>
              </Show>
              <Show when={sidebarMode() === "tasks"}>
                <button class="icon-button" type="button" title="Atualizar tarefas" aria-label="Atualizar tarefas" disabled={tasksLoading()} onClick={() => void loadTasks()}>
                  <Icon name="restore" size={15} />
                </button>
              </Show>
            </div>
          </div>

          <Show when={sidebarMode() === "search"} fallback={<>
            <Show when={sidebarMode() === "tasks"} fallback={<>
              <Show when={sidebarMode() === "limbo"} fallback={<>
              <div
                class="section-caption tree-root-target"
                onDragOver={(event) => event.preventDefault()}
                onDrop={dropBranchOnRoot}
                title="Solte uma nota ou anexo aqui para mover para a raiz"
              >
                Notas
                <span class="tree-root-drop-hint">solte para mover à raiz</span>
              </div>
              <div class="tree-viewport" ref={attachTreeViewport} onScroll={handleTreeScroll}>
                <div class="tree-window-spacer" style={{ height: `${treeWindow().before}px` }} aria-hidden="true" />
                <ul class="tree-root">
                  <For each={treeWindow().items}>
                    {(entry) => entry.kind === "note" ? (
                      <TreeItem
                        node={entry.node}
                        parentId={entry.parentId}
                        position={entry.position}
                        siblingCount={entry.siblingCount}
                        depth={entry.depth}
                        isExpanded={expandedBranches().has(entry.node.branchId)}
                        canExpand={entry.node.hasChildren || entry.node.hasAttachments || (treeCollections()[entry.node.noteId]?.total ?? 0) > 0}
                        loading={treeCollections()[entry.node.noteId]?.loading ?? false}
                        selectedId={() => selectedBranchId() === entry.node.branchId ? selectedId() : null}
                        titleOverrides={titleOverrides}
                        onExpandedChange={toggleTreeBranch}
                        onSelect={(id, branchId) => void openNote(id, branchId)}
                        onOpenMenu={setTreeMenu}
                        onMoveBranch={moveBranch}
                        onMoveAttachment={(attachmentId, parentId) => moveAttachmentById(attachmentId, parentId)}
                        onDeleteNote={requestDeleteNote}
                        onLinkSelected={linkSelectedNote}
                      />
                    ) : entry.kind === "attachment" ? (
                      <li class="tree-item">
                        <div
                          class={`tree-row attachment-row${selectedAttachment()?.id === entry.attachment.id ? " selected" : ""}`}
                          style={{ "--depth": entry.depth }}
                          data-depth={entry.depth}
                          draggable="true"
                          onDragStart={(event) => {
                            if (!event.dataTransfer) return;
                            event.dataTransfer.setData(ATTACHMENT_DRAG_MIME, entry.attachment.id);
                            event.dataTransfer.effectAllowed = "move";
                          }}
                        >
                          <span class="tree-toggle-spacer" aria-hidden="true" />
                          <button
                            class="tree-label"
                            type="button"
                            title={`${entry.attachment.fileName} — arraste para mover entre notas`}
                            onClick={() => void openAttachment(entry.attachment)}
                          >
                            <span class="tree-icon attachment-icon"><Icon name={attachmentIcon(entry.attachment)} size={14} /></span>
                            <span class="tree-title">{entry.attachment.fileName}</span>
                          </button>
                          <div class="tree-reorder" aria-label="Reordenar anexo">
                            <button
                              class="tree-reorder-button" type="button" title="Mover para cima"
                              aria-label={`Mover "${entry.attachment.fileName}" para cima`}
                              disabled={entry.position <= 0}
                              draggable="false"
                              onPointerDown={(event) => event.stopPropagation()}
                              onClick={(event) => {
                                event.stopPropagation();
                                if (entry.position > 0) {
                                  void moveAttachmentById(entry.attachment.id, entry.attachment.parentId ?? null, entry.position - 1);
                                }
                              }}
                            ><Icon name="arrow-up" size={12} /></button>
                            <button
                              class="tree-reorder-button" type="button" title="Mover para baixo"
                              aria-label={`Mover "${entry.attachment.fileName}" para baixo`}
                              disabled={entry.position >= entry.siblingCount - 1}
                              draggable="false"
                              onPointerDown={(event) => event.stopPropagation()}
                              onClick={(event) => {
                                event.stopPropagation();
                                if (entry.position < entry.siblingCount - 1) {
                                  void moveAttachmentById(entry.attachment.id, entry.attachment.parentId ?? null, entry.position + 1);
                                }
                              }}
                            ><Icon name="arrow-down" size={12} /></button>
                            <button
                              class="tree-reorder-button danger" type="button" title="Excluir anexo"
                              aria-label={`Excluir o anexo "${entry.attachment.fileName}"`}
                              draggable="false"
                              onPointerDown={(event) => event.stopPropagation()}
                              onClick={(event) => {
                                event.stopPropagation();
                                requestDeleteAttachment(entry.attachment);
                              }}
                            ><Icon name="trash" size={12} /></button>
                          </div>
                        </div>
                      </li>
                    ) : (
                      <li
                        class={entry.retryParentId !== undefined ? "tree-status clickable" : "tree-status"}
                        style={{ "--depth": entry.depth }}
                        data-depth={entry.depth}
                        onClick={entry.retryParentId !== undefined ? () => retryTreeCollection(entry.retryParentId ?? null) : undefined}
                        role={entry.retryParentId !== undefined ? "button" : undefined}
                        tabindex={entry.retryParentId !== undefined ? 0 : undefined}
                        onKeyDown={entry.retryParentId !== undefined ? (event) => {
                          if (event.key === "Enter" || event.key === " ") {
                            event.preventDefault();
                            retryTreeCollection(entry.retryParentId ?? null);
                          }
                        } : undefined}
                      >{entry.message}</li>
                    )}
                  </For>
                </ul>
                <div class="tree-window-spacer" style={{ height: `${treeWindow().after}px` }} aria-hidden="true" />
              </div>
              </>}>
                <LimboPanel onRestored={refreshAfterLimboRestore} />
              </Show>
            </>
          }>
            <div class="task-panel">
              <div class="section-caption task-panel-caption">
                <span>Marcações</span>
                <Show when={!tasksLoading() && !tasksError()}>
                  <span class="task-count">{tasks().length}</span>
                </Show>
              </div>
              <Show when={tasksLoading()} fallback={
                <Show when={tasksError()} fallback={
                  <Show when={tasks().length > 0} fallback={
                    <p class="search-session-empty">Nenhuma marcação encontrada nas notas.</p>
                  }>
                    <div class="task-list">
                      <For each={tasks()}>
                        {(task) => (
                          <button
                            type="button"
                            class="task-item"
                            title={`${task.noteTitle} — ${task.marker}:`}
                            onClick={() => void openTask(task)}
                          >
                            <span class="task-item-heading">
                              <span class="task-marker-badge">{task.marker}:</span>
                              <span class="task-note-title">{task.noteTitle}</span>
                            </span>
                            <span class="task-excerpt">
                              <For each={taskExcerptParts(task)}>
                                {(part) => part.marker
                                  ? <mark class="task-marker-highlight">{part.text}</mark>
                                  : <span>{part.text}</span>}
                              </For>
                            </span>
                          </button>
                        )}
                      </For>
                    </div>
                  </Show>
                }>
                  <p class="task-error" role="alert">{tasksError()}</p>
                </Show>
              }>
                <div class="task-loading" role="status">
                  <span class="search-loading-spinner" />
                  <span>Procurando marcações…</span>
                </div>
              </Show>
            </div>
          </Show>
          </>
          }>
            <div class="search-session-list">
              <Show when={searchSessions().length > 0} fallback={
                <p class="search-session-empty">Suas consultas aparecerão aqui.</p>
              }>
                <For each={searchSessions()}>
                  {(session) => (
                    <div class={activeSearchId() === session.id ? "search-session active" : "search-session"}>
                      <button type="button" class="search-session-select" title={session.query} onClick={() => selectSearchSession(session.id)}>
                        <Icon name="search" size={14} />
                        <span>{session.query}</span>
                        <small>{session.loading ? "…" : session.response?.total ?? (session.error ? "!" : "")}</small>
                      </button>
                      <button type="button" class="search-session-close" aria-label={`Fechar pesquisa ${session.query}`} title="Fechar pesquisa" onClick={() => closeSearchSession(session.id)}>
                        <Icon name="x" size={13} />
                      </button>
                    </div>
                  )}
                </For>
              </Show>
            </div>
          </Show>
        </aside>
        </Show>

        <Show when={!sidebarCollapsed()}>
        <div
          class="sidebar-resizer"
          role="separator"
          aria-orientation="vertical"
          aria-label="Redimensionar barra lateral"
          aria-valuemin={SIDEBAR_MIN_WIDTH}
          aria-valuemax={SIDEBAR_MAX_WIDTH}
          aria-valuenow={sidebarWidth()}
          tabindex="0"
          title="Arraste para redimensionar"
          onPointerDown={startSidebarResize}
          onKeyDown={handleResizerKeyDown}
        />
        </Show>

        <div class="main-area">
          <main class="editor-area">
            <Show when={mainView() === "search"} fallback={
              <>
            <Show when={selectedAttachment()} fallback={
              <Show when={note()} fallback={
                <div class="welcome-state">
                  <div class="welcome-art" aria-hidden="true">
                    <img src="/brand/core-illustration.webp" alt="" />
                  </div>
                  <h1>Seu espaço de conhecimento</h1>
                  <p>Selecione uma nota na árvore ou crie uma nova para começar.</p>

                </div>
              }>
                <article onScroll={handleNoteScroll} class={note()?.type === "drawing" ? `note-editor drawing-note${drawingExpanded() ? " drawing-expanded" : ""}` : note()?.type === "mindmap" ? `note-editor mindmap-note${drawingExpanded() ? " mindmap-expanded" : ""}` : note()?.type === "spreadsheet" ? "note-editor spreadsheet-note" : note()?.type === "code" ? "note-editor code-note" : "note-editor"}>
                  <Show when={note()?.type === "drawing"}>
                    <NoteTitleBar
                      title={title()}
                      updatedAt={noteUpdatedAt()}
                      collapsed={drawingTitleCollapsed()}
                      onToggleCollapsed={toggleDrawingTitle}
                      onTitleInput={updateTitle}
                      actions={renderNoteActions()}
                      showExpand
                      expanded={drawingExpanded()}
                      onToggleExpanded={() => setDrawingExpanded(!drawingExpanded())}
                    />
                  </Show>
                  <Show when={note()?.type === "mindmap"}>
                    <NoteTitleBar
                      title={title()}
                      updatedAt={noteUpdatedAt()}
                      collapsed={mapTitleCollapsed()}
                      onToggleCollapsed={toggleMapTitle}
                      onTitleInput={updateTitle}
                      actions={renderNoteActions()}
                      showExpand
                      expanded={drawingExpanded()}
                      onToggleExpanded={() => setDrawingExpanded(!drawingExpanded())}
                    />
                  </Show>
                  <Show when={note()?.type === "spreadsheet"}>
                    <NoteTitleBar
                      title={title()}
                      updatedAt={noteUpdatedAt()}
                      collapsed={sheetTitleCollapsed()}
                      onToggleCollapsed={toggleSheetTitle}
                      onTitleInput={updateTitle}
                      actions={renderNoteActions()}
                    />
                  </Show>
                  <Show when={note()?.type !== "drawing" && note()?.type !== "spreadsheet" && note()?.type !== "mindmap"}>
                  <div class="note-header">
                    <div class="note-header-info">
                      <AutoGrowTextarea class="title-input" ariaLabel="Título da nota" placeholder="Sem título" value={title()} onValueInput={updateTitle} />
                      <div class="note-meta">{noteUpdatedAt() ? `Atualizada em ${new Date(noteUpdatedAt()!).toLocaleString("pt-BR")}` : ""}</div>
                    </div>
                    {renderNoteActions()}
                  </div>
                  </Show>
                  <Show when={note()?.type === "mindmap"} fallback={
                  <Show when={note()?.type === "spreadsheet"} fallback={
                  <Show when={note()?.type === "drawing"} fallback={
                    <Show when={note()?.type === "text"} fallback={
                    <Show when={note()?.type === "code"} fallback={
                      <textarea
                        class="content-input"
                        aria-label="Conteúdo da nota"
                        placeholder="Comece a escrever..."
                        value={content()}
                        onInput={(event) => { setContent(event.currentTarget.value); markDirty(); }}
                        spellcheck={true}
                      />
                    }>
                      <CodeMirrorEditor
                        noteId={note()?.id ?? ""}
                        title={title()}
                        value={content()}
                        onChange={(value) => { setContent(value); markDirty(); }}
                        revealTarget={taskReveal()}
                      />
                    </Show>
                  }>
                    <>
                    <RichTextEditor
                      onOpenNote={(id) => void openNote(id)}
                      onCreateNote={createNoteFromLink}
                      noteId={note()?.id ?? ""}
                      document={richDocument()}
                      text={content()}
                      onChange={(document) => { setRichDocument(document); markDirty(); }}
                      onError={(error) => setMessage(error)}
                      revealTarget={taskReveal()}
                    />
                    </>
                    </Show>
                  }>
                    <Show when={note()?.id ? `${note()!.id}:${drawingRevision()}` : undefined} keyed>{(key) => (
                      <DrawingEditor noteId={key.slice(0, key.lastIndexOf(":"))} value={content()} onChange={(value) => { setContent(value); markDirty(); }} onError={setMessage} />
                    )}</Show>
                  </Show>
                  }>
                    <Show when={note()?.id ? `${note()!.id}:${drawingRevision()}` : undefined} keyed>{(key) => (
                      <SpreadsheetEditor value={content()} onChange={(value) => { setContent(value); markDirty(); }} />
                    )}</Show>
                  </Show>
                  }>
                    <Show when={note()?.id ? `${note()!.id}:${drawingRevision()}` : undefined} keyed>{(key) => (
                      <MindMapEditor value={content()} title={title()} onChange={(value) => { setContent(value); markDirty(); }} onError={setMessage} />
                    )}</Show>
                  </Show>
                  <Show when={note()?.id ? `${note()!.id}:${childOrderRevision()}` : undefined} keyed>{(key) => <ChildNotes id={key.slice(0, key.lastIndexOf(":"))} titleOverrides={titleOverrides} onOpen={(child) => void openNote(child)} />}</Show>
                </article>
              </Show>
            }>
              {(attachment) => (
                <>
                  <article class={isPdfAttachment(attachment()) ? "note-editor file-note pdf-note" : "note-editor file-note"}>
                    <header
                      class={
                        isPdfAttachment(attachment())
                          ? pdfHeaderCollapsed()
                            ? "file-note-header pdf-header collapsed"
                            : "file-note-header pdf-header"
                          : "file-note-header"
                      }
                    >
                      <div class="file-note-header-info">
                        <Show
                          when={renamingAttachment()}
                          fallback={
                            <h1 class="file-note-title">
                              <button
                                class="file-note-title-button"
                                type="button"
                                title="Clique para renomear"
                                onClick={() => startRenamingAttachment(attachment())}
                              >
                                {attachment().fileName}
                              </button>
                            </h1>
                          }
                        >
                          <input
                            ref={(element) => {
                              queueMicrotask(() => {
                                if (document.activeElement === element) return;
                                element.focus();
                                element.select();
                              });
                            }}
                            class="ds-input file-note-rename-input"
                            aria-label="Nome do anexo"
                            value={attachmentNameDraft()}
                            disabled={attachmentRenameBusy()}
                            autofocus
                            onInput={(event) => setAttachmentNameDraft(event.currentTarget.value)}
                            onKeyDown={(event) => {
                              if (event.key === "Enter") {
                                event.preventDefault();
                                void saveAttachmentName();
                              } else if (event.key === "Escape") {
                                event.preventDefault();
                                cancelRenamingAttachment();
                              }
                            }}
                          />
                        </Show>
                        <p class="note-meta">
                          {attachmentKindLabel(attachment())} · {formatAttachmentSize(attachment().size)} · {new Date(attachment().createdAt).toLocaleString("pt-BR")}
                        </p>
                        <p class="file-note-origin">
                          <Show
                            when={attachment().parentId}
                            fallback={
                              <>
                                Na raiz · origem{" "}
                                <button class="link-button" type="button" onClick={() => void openNote(attachment().noteId)}>
                                  {noteTitleById(attachment().noteId)}
                                </button>
                              </>
                            }
                          >
                            {(parentId) => (
                              <>
                                Anexo da nota{" "}
                                <button class="link-button" type="button" onClick={() => void openNote(parentId())}>
                                  {noteTitleById(parentId())}
                                </button>
                              </>
                            )}
                          </Show>
                        </p>
                      </div>
                      <div class="file-note-actions">
                        <Show when={message()}><span class="save-message">{message()}</span></Show>
                        <Show when={renamingAttachment()}>
                          <button class="button button-primary" type="button" disabled={attachmentRenameBusy()} onClick={() => void saveAttachmentName()}>
                            <Icon name="check" size={14} /><span>Salvar nome</span>
                          </button>
                          <button class="button button-ghost" type="button" disabled={attachmentRenameBusy()} onClick={cancelRenamingAttachment}>
                            Cancelar
                          </button>
                        </Show>
                        <Show when={attachment().mediaType.startsWith("image/")}>
                          <button
                            class="button button-ghost"
                            type="button"
                            title="Ver imagem ampliada em tela cheia"
                            onClick={() => setImageViewerOpen(true)}
                          >
                            <Icon name="maximize" size={14} /><span>Ampliar</span>
                          </button>
                        </Show>
                        <button class="button button-ghost danger" type="button" disabled={attachmentRenameBusy()} onClick={() => requestDeleteAttachment(attachment())}>
                          <Icon name="trash" size={14} /><span>Excluir anexo</span>
                        </button>
                        <a
                          class="button button-ghost"
                          href={isPdfAttachment(attachment()) ? api.attachmentPreviewUrl(attachment().id) : api.attachmentDownloadUrl(attachment().id)}
                          target="_blank"
                          rel="noreferrer"
                        >
                          <Icon name="external" size={14} /><span>Abrir</span>
                        </a>
                        <a class="button button-primary" href={api.attachmentDownloadUrl(attachment().id)} download={attachment().fileName}>
                          <Icon name="download" size={14} /><span>Baixar</span>
                        </a>
                        <Show when={isPdfAttachment(attachment())}>
                          <button
                            class="pdf-header-toggle"
                            type="button"
                            title={pdfHeaderCollapsed() ? "Mostrar informações do PDF" : "Recolher informações do PDF"}
                            aria-label={pdfHeaderCollapsed() ? "Mostrar informações do PDF" : "Recolher informações do PDF"}
                            aria-expanded={pdfHeaderCollapsed() ? "false" : "true"}
                            aria-controls="pdf-preview-content"
                            onClick={togglePdfHeader}
                          >
                            <Icon name={pdfHeaderCollapsed() ? "chevron-down" : "chevron-up"} size={14} />
                          </button>
                        </Show>
                      </div>
                    </header>
                    <Show when={attachment().mediaType.startsWith("image/")}>
                      <div class="file-preview">
                        <img
                          src={api.attachmentDownloadUrl(attachment().id)}
                          alt={attachment().fileName}
                          title="Clique para ampliar"
                          onClick={() => setImageViewerOpen(true)}
                        />
                      </div>
                    </Show>
                    <Show when={isPdfAttachment(attachment())}>
                      <div class="pdf-preview" id="pdf-preview-content">
                        <iframe
                          src={api.attachmentPreviewUrl(attachment().id)}
                          title={attachment().fileName}
                        />
                      </div>
                    </Show>
                    <Show when={!attachment().mediaType.startsWith("image/") && !isPdfAttachment(attachment())}>
                      <div class="file-preview file-generic-preview">
                        <div class="file-note-icon"><Icon name={attachmentIcon(attachment())} size={24} /></div>
                        <p>Pré-visualização não disponível para este tipo de arquivo.</p>
                      </div>
                    </Show>
                  </article>
                </>
              )}
            </Show>
              </>
            }>
              <Show when={activeSearchSession()} fallback={
                <div class="search-workspace-empty">
                  <img class="search-empty-mark" src="/brand/core-mark.png" alt="" aria-hidden="true" />
                  <h2>Nenhuma pesquisa selecionada</h2>
                  <p>Digite uma consulta no campo superior para iniciar uma pesquisa.</p>
                </div>
              }>
                {(session) => (
                  <section class="search-workspace">
                    <header class="search-workspace-header">
                      <div>
                        <span class="section-caption">Pesquisa</span>
                        <h1>{session().query}</h1>
                      </div>
                      <span class="search-result-count">{session().loading ? "Pesquisando…" : `${session().response?.total ?? 0} resultados`}</span>
                    </header>
                    <Show when={session().loading}>
                      <div class="search-loading" role="status">
                        <span class="search-loading-spinner" />
                        <span>Pesquisando notas e preparando a busca semântica…</span>
                      </div>
                    </Show>
                    <Show when={session().error}>
                      <p class="search-error" role="alert">{session().error}</p>
                    </Show>
                    <Show when={session().response?.semanticStatus === "unavailable"}>
                      <p class="search-semantic-warning" role="status">
                        {session().response?.semanticMessage || "Busca semântica indisponível; mostrando correspondências textuais."}
                      </p>
                    </Show>
                    <Show when={!session().loading && !session().error && (session().response?.results.length ?? 0) === 0}>
                      <p class="search-no-results">Nenhuma nota correspondeu à pesquisa.</p>
                    </Show>
                    <div class="search-result-list">
                      <For each={session().response?.results ?? []}>
                        {(result) => (
                          <button type="button" class="search-result-card" onClick={() => void openNote(result.noteId)}>
                            <div class="search-result-card-heading">
                              <Icon name={result.type === "code" ? "code" : result.type === "drawing" ? "image" : result.type === "mindmap" ? "file-text" : "file-text"} size={16} />
                              <strong>{result.title}</strong>
                              <span class={`search-match-badge ${result.matchType}`}>
                                {result.matchType === "both" ? "Termos + semântica" : result.matchType === "semantic" ? "Semântica" : "Termos"}
                              </span>
                            </div>
                            <p class="search-result-snippet">
                              <For each={searchSnippetParts(result)}>
                                {(part) => part.kind
                                  ? <mark class={`search-highlight ${part.kind}`}>{part.text}</mark>
                                  : <span>{part.text}</span>}
                              </For>
                            </p>
                            <span class="search-result-meta">{new Date(result.updatedAt).toLocaleDateString("pt-BR")}</span>
                          </button>
                        )}
                      </For>
                    </div>
                  </section>
                )}
              </Show>
            </Show>
            <Show when={mainView() === "note" && note() && !selectedAttachment() && showFloatingDetails()}>
              <button
                class={inspectorOpen() ? "button button-ghost floating-details-button active" : "button button-ghost floating-details-button"}
                type="button"
                title="Mostrar ou ocultar detalhes da nota"
                aria-label="Mostrar ou ocultar detalhes da nota"
                aria-pressed={inspectorOpen() ? "true" : "false"}
                onClick={toggleInspector}
              >
                <Icon name="panel-right" size={16} />
                <span>Detalhes</span>
              </button>
            </Show>
          </main>

          <Show when={mainView() === "note" && inspectorOpen() && note()}>
            <aside class="inspector" aria-label="Detalhes da nota">
              <div class="inspector-head">
                <div class="inspector-title">
                  <span class="inspector-eyebrow">Detalhes</span>
                  <h2>{title() || "Sem título"}</h2>
                </div>
                <button class="icon-button" type="button" title="Fechar detalhes" aria-label="Fechar detalhes" onClick={() => {
                  setInspectorOpen(false);
                  const id = selectedId();
                  if (id) persistStoredBoolean(`notes-core.inspector-open.${id}`, false);
                }}>
                  <Icon name="x" size={15} />
                </button>
              </div>
              <div class="inspector-scroll">
                <section class="inspector-section attributes-panel">
                  <div class="attributes-heading">
                    <span>Atributos</span>
                    <span class="attribute-count">{attributes().length}</span>
                  </div>
                  <Show when={attributes().length > 0} fallback={<p class="attributes-empty">Nenhum atributo nesta nota.</p>}>
                    <div class="attribute-list">
                      <For each={attributes()}>
                        {(attribute) => (
                          <div class="attribute-chip">
                            <strong>{attribute.name}</strong>
                            <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                            <Show when={attribute.isInheritable}><span class="attribute-inheritable" title="Herdável">↳</span></Show>
                            <button type="button" class="attribute-remove" title="Remover atributo" aria-label="Remover atributo" onClick={() => removeAttribute(attribute.id)}>
                              <Icon name="x" size={12} />
                            </button>
                          </div>
                        )}
                      </For>
                    </div>
                  </Show>
                  <form class="attribute-form" onSubmit={addAttribute}>
                    <div class="attribute-form-row">
                      <input class="ds-input" aria-label="Nome do atributo" placeholder="Nome" value={attributeName()} onInput={(event) => setAttributeName(event.currentTarget.value)} />
                    </div>
                    <div class="attribute-form-row">
                      <input class="ds-input" aria-label="Valor do atributo" placeholder="Valor (opcional)" value={attributeValue()} onInput={(event) => setAttributeValue(event.currentTarget.value)} />
                      <button class="button button-ghost" type="submit" disabled={!attributeName().trim()}>Adicionar</button>
                    </div>
                    <label class="attribute-inherit-option">
                      <input type="checkbox" checked={attributeInheritable()} onChange={(event) => setAttributeInheritable(event.currentTarget.checked)} />
                      Herdável para descendentes
                    </label>
                  </form>
                </section>

                <section class="inspector-section semantic-section">
                  <div class="attributes-heading">
                    <span>Notas relacionadas</span>
                    <span class="attribute-count">{noteRecommendations()?.relatedNotes.length ?? 0}</span>
                  </div>
                  <Show when={recommendationError()}>
                    <p class="attributes-empty">{recommendationError()}</p>
                  </Show>
                  <Show when={noteRecommendations()?.status === "indexing"}>
                    <p class="attributes-empty">Preparando relações entre notas…</p>
                  </Show>
                  <Show when={noteRecommendations()?.status === "unavailable"}>
                    <p class="attributes-empty">Indexação semântica indisponível. Verifique se o worker está instalado.</p>
                  </Show>
                  <Show when={noteRecommendations()?.status === "error"}>
                    <p class="attributes-empty">Não foi possível indexar as notas. Consulte o log do servidor.</p>
                  </Show>
                  <Show when={noteRecommendations()?.status === "ready"}>
                    <Show when={(noteRecommendations()?.relatedNotes.length ?? 0) > 0} fallback={<p class="attributes-empty">Ainda não há notas semelhantes.</p>}>
                      <div class="semantic-note-list">
                        <For each={noteRecommendations()?.relatedNotes ?? []}>
                          {(item) => (
                            <button type="button" class="semantic-note" onClick={() => void openNote(item.noteId)}>
                              <Icon name={item.type === "code" ? "code" : item.type === "drawing" ? "image" : item.type === "spreadsheet" ? "table" : "file-text"} size={13} />
                              <span>{item.title}</span>
                            </button>
                          )}
                        </For>
                      </div>
                    </Show>
                  </Show>
                  <div class="semantic-tags-heading">
                    <span>Tags sugeridas</span>
                    <span class="attribute-count">{noteRecommendations()?.suggestedTags.length ?? 0}</span>
                  </div>
                  <Show when={noteRecommendations()?.status === "ready" && (noteRecommendations()?.suggestedTags.length ?? 0) > 0}>
                    <div class="semantic-tag-list">
                      <For each={noteRecommendations()?.suggestedTags ?? []}>
                        {(tag) => (
                          <div class="semantic-tag">
                            <span class="semantic-tag-name">{tag.name}{tag.value ? `: ${tag.value}` : ""}</span>
                            <span class="semantic-tag-count" title={`Usada em ${tag.noteCount} notas semelhantes`}>{tag.noteCount}</span>
                            <button type="button" class="semantic-tag-add" title="Adicionar esta tag" aria-label={`Adicionar tag ${tag.name}`} onClick={() => void addSuggestedTag(tag)}>
                              <Icon name="plus" size={12} />
                            </button>
                          </div>
                        )}
                      </For>
                    </div>
                  </Show>
                  <Show when={noteRecommendations()?.status === "ready" && (noteRecommendations()?.suggestedTags.length ?? 0) === 0}>
                    <p class="attributes-empty">Nenhuma tag para sugerir.</p>
                  </Show>
                </section>
                <section class="inspector-section">
                  <div class="attributes-heading">
                    <span>Herdados dos ancestrais</span>
                    <span class="attribute-count">{inheritedAttributes().length}</span>
                  </div>
                  <Show when={inheritedAttributeError()}>
                    <p class="attributes-empty">{inheritedAttributeError()}</p>
                  </Show>
                  <Show when={inheritedAttributes().length > 0} fallback={<p class="attributes-empty">Nenhum atributo herdável nos ancestrais.</p>}>
                    <div class="attribute-list">
                      <For each={inheritedAttributes()}>
                        {(attribute) => (
                          <div class="attribute-chip inherited" title={`Herdado de ${attribute.sourceNoteTitle}`}>
                            <strong>{attribute.name}</strong>
                            <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                            <span class="attribute-source">de {attribute.sourceNoteTitle}</span>
                          </div>
                        )}
                      </For>
                    </div>
                  </Show>
                </section>

                <section class="inspector-section backlinks-panel">
                  <div class="attributes-heading">
                    <span>Backlinks</span>
                    <span class="attribute-count">{backlinks().length}</span>
                    <button
                      type="button"
                      class="icon-button small"
                      title="Atualizar backlinks"
                      aria-label="Atualizar backlinks"
                      onClick={() => { const id = selectedId(); if (id) void loadBacklinks(id); }}
                    >
                      <Icon name="restore" size={13} />
                    </button>
                  </div>
                  <Show when={backlinkError()}><p class="attributes-empty">{backlinkError()}</p></Show>
                  <Show when={backlinks().length > 0} fallback={<p class="attributes-empty">Nenhuma nota aponta para esta nota.</p>}>
                    <div class="backlink-list">
                      <For each={backlinks()}>
                        {(item) => (
                          <button type="button" class="backlink-item" onClick={() => void openNote(item.noteId)}>
                            <Icon name={item.type === "code" ? "code" : item.type === "drawing" ? "image" : item.type === "spreadsheet" ? "table" : item.type === "mindmap" ? "link" : "file-text"} size={13} />
                            <span>{item.title}</span>
                          </button>
                        )}
                      </For>
                    </div>
                  </Show>
                </section>

                <section class="inspector-section backlinks-panel links-panel">
                  <div class="attributes-heading">
                    <span>Links de saída</span>
                    <span class="attribute-count">{outgoingLinks().length}</span>
                    <button
                      type="button"
                      class="icon-button small"
                      title="Atualizar links de saída"
                      aria-label="Atualizar links de saída"
                      onClick={() => { const id = selectedId(); if (id) void loadLinks(id); }}
                    >
                      <Icon name="restore" size={13} />
                    </button>
                  </div>
                  <Show when={outgoingLinkError()}><p class="attributes-empty">{outgoingLinkError()}</p></Show>
                  <Show when={outgoingLinks().length > 0} fallback={<p class="attributes-empty">Nenhum link de saída nesta nota.</p>}>
                    <div class="backlink-list">
                      <For each={outgoingLinks()}>
                        {(item) => (
                          <button type="button" class="backlink-item" onClick={() => void openNote(item.noteId)}>
                            <Icon name={item.type === "code" ? "code" : item.type === "drawing" ? "image" : "file-text"} size={13} />
                            <span>{item.title}</span>
                          </button>
                        )}
                      </For>
                    </div>
                  </Show>
                </section>
              </div>
            </aside>
          </Show>
        </div>
      </div>

      <nav class="mobile-bottom-nav" aria-label="Navegação principal">
        <button type="button" aria-current={sidebarMode() === "notes" ? "page" : undefined} onClick={() => mobileNavigate("notes")}>
          <Icon name="file-text" size={18} /><span>Notas</span>
        </button>
        <button type="button" aria-current={sidebarMode() === "search" ? "page" : undefined} onClick={() => mobileNavigate("search")}>
          <Icon name="search" size={18} /><span>Pesquisar</span>
        </button>
        <button type="button" aria-current={sidebarMode() === "tasks" ? "page" : undefined} onClick={() => mobileNavigate("tasks")}>
          <Icon name="check" size={18} /><span>Tarefas</span>
        </button>
        <button type="button" aria-current={sidebarMode() === "limbo" ? "page" : undefined} onClick={() => mobileNavigate("limbo")}>
          <Icon name="archive" size={18} /><span>Limbo</span>
        </button>
      </nav>

      <Show when={newNoteTarget()}>
        {(target) => <NoteTypeDialog onClose={() => setNewNoteTarget(null)} onChoose={(type) => {
          const { parentId, branchId } = target();
          setNewNoteTarget(null);
          void createNote(parentId, type, branchId);
        }} />}
      </Show>

      <Show when={pendingDelete()}>
        {(target) => (
          <ConfirmDialog
            title="Excluir nota e subnotas?"
            description={`A nota “${target().noteTitle}” e todas as suas subnotas serão movidas para o Limbo. Elas poderão ser restauradas antes do prazo de exclusão definitiva.`}
            confirmLabel="Mover para o Limbo"
            onClose={() => setPendingDelete(null)}
            onConfirm={() => {
              const item = target();
              setPendingDelete(null);
              void deleteNoteToLimbo(item.noteId, item.noteTitle);
            }}
          />
        )}
      </Show>

      <Show when={pendingAttachmentDelete()}>
        {(item) => (
          <ConfirmDialog
            title="Excluir anexo permanentemente?"
            description={`O anexo “${item().fileName}” será apagado definitivamente. Esta ação não pode ser desfeita.`}
            confirmLabel="Excluir anexo"
            onClose={() => setPendingAttachmentDelete(null)}
            onConfirm={() => {
              const target = item();
              setPendingAttachmentDelete(null);
              void removeNoteAttachment(target);
            }}
          />
        )}
      </Show>

      <Show when={imageViewerOpen() && selectedAttachment()}>
        {(attachment) => <ImageViewerDialog attachment={attachment()} onClose={() => setImageViewerOpen(false)} />}
      </Show>

      <Show when={treeMenu()}>
        {(menu) => (
          <div class="menu-layer" onPointerDown={() => setTreeMenu(null)}>
            <div
              class="context-menu"
              role="menu"
              aria-label={`Ações de ${menu().node.title}`}
              style={{
                left: `${Math.max(8, Math.min(menu().x - 212, window.innerWidth - 224))}px`,
                top: `${Math.max(8, Math.min(menu().y, window.innerHeight - 292))}px`,
              }}
              onPointerDown={(event) => event.stopPropagation()}
            >
              <div class="context-menu-title">{menu().node.title}</div>
              <button class="context-menu-item" type="button" role="menuitem" onClick={() => void runMenuAction(() => createTreeChild(menu().node.noteId, menu().node.branchId))}>
                <Icon name="plus" size={14} /><span>Nova subnota</span>
              </button>
              <button
                class="context-menu-item"
                type="button"
                role="menuitem"
                title="Anexar um arquivo a esta nota"
                disabled={attachmentBusy()}
                onClick={() => requestUploadToNote(menu().node.noteId)}
              >
                <Icon name="upload" size={14} /><span>Anexar arquivo</span>
              </button>
              <Show when={selectedId() && selectedId() !== menu().node.noteId}>
                <div class="context-menu-divider" />
                <button
                  class="context-menu-item"
                  type="button"
                  role="menuitem"
                  title="Cria outra localização para a nota selecionada sem duplicar o conteúdo"
                  onClick={() => void runMenuAction(() => linkSelectedNote(menu().node.noteId, menu().node.title))}
                >
                  <Icon name="link" size={14} /><span>Clonar nota selecionada aqui</span>
                </button>
              </Show>
              <Show when={menu().node.isCloned}>
                <div class="context-menu-divider" />
                <button class="context-menu-item" type="button" role="menuitem" onClick={() => void runMenuAction(() => unlinkBranch(menu().node.branchId))}>
                  <Icon name="unlink" size={14} /><span>Desvincular desta localização</span>
                </button>
              </Show>
              <div class="context-menu-divider" />
              <button
                class="context-menu-item danger"
                type="button"
                role="menuitem"
                title="Mover a nota e suas subnotas para o Limbo"
                onClick={() => void runMenuAction(() => requestDeleteNote(menu().node.noteId, menu().node.title))}
              >
                <Icon name="trash" size={14} /><span>Excluir nota e subnotas</span>
              </button>
            </div>
          </div>
        )}
      </Show>

      <input
        ref={contextAttachmentInput}
        class="visually-hidden-input"
        type="file"
        tabindex="-1"
        aria-hidden="true"
        onChange={(event) => {
          const input = event.currentTarget;
          const selected = input.files?.[0];
          const targetNoteId = pendingAttachmentNoteId();
          input.value = "";
          setPendingAttachmentNoteId(null);
          if (selected && targetNoteId) void uploadNoteAttachment(selected, targetNoteId);
        }}
      />

      <Show when={message() && !note() && !selectedAttachment()}>
        <div class="toast" role="status">{message()}</div>
      </Show>
    </div>
  );
}
