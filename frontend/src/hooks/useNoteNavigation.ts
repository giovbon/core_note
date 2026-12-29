import type { Accessor, Setter } from "solid-js";
import { api, type Attachment, type Attribute, type InheritedAttribute, type Note, type NoteSuggestion, type NoteRecommendations, type ProseMirrorDocument, type SearchResult } from "../api";
import type { NoteType } from "../components/NoteTypeDialog";
import type { TreeMenuAnchor } from "../components/TreeItem";
import type { TaskRevealTarget } from "../taskMarkers";
import { TREE_ROW_HEIGHT } from "./useNoteTree";
import type { NoteSaveState } from "./useNoteAutosave";
import type { FlatTreeEntry, TreeCollection } from "./useNoteTree";

interface NoteNavigationDependencies {
  setMainView: Setter<"note" | "search">;
  setSidebarMode: Setter<"notes" | "search" | "tasks" | "limbo">;
  selectedId: Accessor<string | null>;
  selectedBranchId: Accessor<string | null>;
  setSelectedBranchId: Setter<string | null>;
  selectedAttachment: Accessor<Attachment | null>;
  setTaskReveal: Setter<TaskRevealTarget | null>;
  closeMobileSidebar: () => void;
  treeCollections: Accessor<Record<string, TreeCollection>>;
  treeKey: (parentId: string | null) => string;
  loadTreePage: (parentId: string | null, reset?: boolean) => Promise<void>;
  loadTreeAttachments: (parentId: string | null) => Promise<void>;
  refreshTree: () => Promise<void>;
  setBranchExpanded: (branchId: string, expanded: boolean) => void;
  visibleTreeEntries: Accessor<FlatTreeEntry[]>;
  getTreeViewport: () => HTMLDivElement | undefined;
  setScrollTop: Setter<number>;
  flushPendingSave: () => Promise<boolean>;
  cancelAutoSaveTimer: () => void;
  beginNoteSession: () => void;
  setMessage: Setter<string>;
  setTreeMenu: Setter<TreeMenuAnchor | null>;
  setShowFloatingDetails: Setter<boolean>;
  setInspectorOpen: Setter<boolean>;
  setSelectedAttachment: Setter<Attachment | null>;
  setRenamingAttachment: Setter<boolean>;
  setImageViewerOpen: Setter<boolean>;
  setNote: Setter<Note | null>;
  setTitle: Setter<string>;
  setContent: Setter<string>;
  setRichDocument: Setter<ProseMirrorDocument | null>;
  setAttributes: Setter<Attribute[]>;
  setInheritedAttributes: Setter<InheritedAttribute[]>;
  setInheritedAttributeError: Setter<string>;
  setBacklinks: Setter<SearchResult[]>;
  setBacklinkError: Setter<string>;
  setOutgoingLinks: Setter<SearchResult[]>;
  setOutgoingLinkError: Setter<string>;
  setConflictRemote: Setter<Note | null>;
  setSaveState: Setter<NoteSaveState>;
  setBusy: Setter<boolean>;
  setChildOrderRevision: Setter<number>;
  setTitleOverrides: Setter<Record<string, string>>;
  loadNoteRecommendations: (id: string) => void;
  invalidateNoteRecommendations: () => void;
  initialInspectorOpen: (id: string) => boolean;
}

export function createNoteNavigation(deps: NoteNavigationDependencies) {
  const {
    setMainView, setSidebarMode, selectedId, selectedBranchId, setSelectedBranchId,
    selectedAttachment, setTaskReveal, closeMobileSidebar,
    treeCollections, treeKey, loadTreePage, loadTreeAttachments, refreshTree,
    setBranchExpanded, visibleTreeEntries, getTreeViewport, setScrollTop,
    flushPendingSave, cancelAutoSaveTimer, beginNoteSession,
    setMessage, setTreeMenu, setShowFloatingDetails, setInspectorOpen,
    setSelectedAttachment, setRenamingAttachment, setImageViewerOpen,
    setNote, setTitle, setContent, setRichDocument, setAttributes,
    setInheritedAttributes, setInheritedAttributeError, setBacklinks, setBacklinkError,
    setOutgoingLinks, setOutgoingLinkError, setConflictRemote, setSaveState,
    setTaskReveal, setBusy, setChildOrderRevision, setTitleOverrides,
    loadNoteRecommendations, invalidateNoteRecommendations, initialInspectorOpen,
  } = deps;
  let openRequest = 0;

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



  return {
    loadInheritedAttributes, loadBacklinks, loadLinks, revealNote,
    openNote, openAttachment, createNote, createNoteFromLink, saveNote,
  };
}
