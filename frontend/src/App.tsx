import { createSignal, createEffect, onCleanup, onSettled, Show } from "solid-js";
import { APIError, api, DEFAULT_TEXT_NOTE_FONT_SIZE, TEXT_NOTE_FONT_SIZE_MAX, TEXT_NOTE_FONT_SIZE_MIN, type Attachment, type Note, type SearchResult, type TaskItem } from "./api";
import { ATTACHMENT_DRAG_MIME, type TreeMenuAnchor } from "./components/TreeItem";
import { Icon } from "./components/Icons";
import SettingsDialog from "./components/SettingsDialog";
import NoteTypeDialog, { type NoteType } from "./components/NoteTypeDialog";
import WebCaptureDialog from "./components/WebCaptureDialog";
import ImageViewerDialog from "./components/ImageViewerDialog";
import ConfirmDialog from "./components/ConfirmDialog";
import Inspector from "./components/Inspector";
import SearchWorkspace from "./components/SearchWorkspace";
import NoteEditorHeader from "./components/NoteEditorHeader";
import NoteEditorBody from "./components/NoteEditorBody";
import MobileBottomNav from "./components/MobileBottomNav";
import TreeContextMenu from "./components/TreeContextMenu";
import AttachmentWorkspace from "./components/AttachmentWorkspace";
import AppSidebar from "./components/AppSidebar";
import { createNoteTree, ROOT_TREE_KEY } from "./hooks/useNoteTree";
import { createNoteAutosave, type NoteSaveState } from "./hooks/useNoteAutosave";
import { createNoteNavigation } from "./hooks/useNoteNavigation";
import { createAttachments } from "./hooks/useAttachments";
import { createSidebarLayout, initialStoredBoolean, persistStoredBoolean, type SidebarMode } from "./hooks/useSidebarLayout";
import { createNoteRecommendations } from "./hooks/useNoteRecommendations";
import { createTasks } from "./hooks/useTasks";
import { createSearchSessions } from "./hooks/useSearchSessions";
import { createNoteAttributes } from "./hooks/useNoteAttributes";

function clampTextNoteFontSize(size: number): number {
  return Math.max(TEXT_NOTE_FONT_SIZE_MIN, Math.min(TEXT_NOTE_FONT_SIZE_MAX, Math.round(size)));
}

export default function App(props: { onLogout?: () => void } = {}) {
  const [settingsOpen, setSettingsOpen] = createSignal(false);
  const [textNoteFontSize, setTextNoteFontSize] = createSignal(DEFAULT_TEXT_NOTE_FONT_SIZE);
  const [captureOpen, setCaptureOpen] = createSignal(false);
  const [newNoteTarget, setNewNoteTarget] = createSignal<{ parentId: string | null; branchId?: string } | null>(null);
  const [childOrderRevision, setChildOrderRevision] = createSignal(0);
  const sidebarLayout = createSidebarLayout();
  const {
    sidebarWidth, sidebarCollapsed, setSidebarCollapsed, pdfHeaderCollapsed,
    toggleSidebar, closeMobileSidebar, resetSidebarPreferenceForViewport,
    startSidebarResize, handleResizerKeyDown, togglePdfHeader,
  } = sidebarLayout;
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
  const [titleOverrides, setTitleOverrides] = createSignal<Record<string, string>>({});
  const [note, setNote] = createSignal<Note | null>(null);
  const [title, setTitle] = createSignal("");
  const [content, setContent] = createSignal("");
  const [richDocument, setRichDocument] = createSignal<import("./api").ProseMirrorDocument | null>(null);
  const [sidebarMode, setSidebarMode] = createSignal<SidebarMode>("notes");
  const [mainView, setMainView] = createSignal<"note" | "search">("note");
  const [busy, setBusy] = createSignal(false);
  const [saveState, setSaveState] = createSignal<NoteSaveState>("saved");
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
  let attachmentInput: HTMLInputElement | undefined;
  let contextAttachmentInput: HTMLInputElement | undefined;
  let searchInput: HTMLInputElement | undefined;

  const {
    noteRecommendations, recommendationError, loadNoteRecommendations, invalidateNoteRecommendations,
  } = createNoteRecommendations({ selectedId });
  const {
    tasks, tasksLoading, tasksError, taskReveal, setTaskReveal, loadTasks, taskExcerptParts, nextTaskReveal,
  } = createTasks();
  const {
    searchQuery, setSearchQuery, searchSessions, activeSearchId, activeSearchSession,
    search, selectSearchSession, closeSearchSession, searchSnippetParts, clearSearch,
  } = createSearchSessions({
    focusSearchInput: () => searchInput?.focus(),
    setSidebarMode, setMainView, closeMobileSidebar, setTreeMenu,
  });

  const noteTree = createNoteTree({ setMessage, setTreeMenu, setNewNoteTarget });
  const {
    treeCollections, rootNodes, setScrollTop, expandedBranches,
    attachmentsByParent, setAttachmentsByParent, setBranchExpanded, treeKey,
    loadTreePage, refreshRoot, refreshTree, loadTreeAttachments, toggleTreeBranch,
    createTreeChild, retryTreeCollection, visibleTreeEntries, treeWindow,
    attachTreeViewport, handleTreeScroll, expandBranchesForNote, getTreeViewport,
  } = noteTree;

  const [backlinks, setBacklinks] = createSignal<SearchResult[]>([]);
  const [backlinkError, setBacklinkError] = createSignal("");
  const [outgoingLinks, setOutgoingLinks] = createSignal<SearchResult[]>([]);
  const [outgoingLinkError, setOutgoingLinkError] = createSignal("");
  const [attachmentBusy, setAttachmentBusy] = createSignal(false);
  const {
    attributes, setAttributes, inheritedAttributes, setInheritedAttributes,
    inheritedAttributeError, setInheritedAttributeError,
    attributeName, setAttributeName, attributeValue, setAttributeValue,
    attributeInheritable, setAttributeInheritable,
    addAttribute, removeAttribute, addSuggestedTag,
  } = createNoteAttributes({ note, selectedId, setMessage, loadNoteRecommendations });

  const autosave = createNoteAutosave({
    note, setNote, title, setTitle, content, setContent, richDocument, setRichDocument,
    selectedId, saveState, setSaveState, setMessage, setTitleOverrides,
    conflictRemote, setConflictRemote, setDrawingRevision, sidebarMode,
    loadNoteRecommendations, loadTasks,
  });
  const {
    cancelAutoSaveTimer, scheduleAutoSave, markDirty, updateTitle, noteUpdatedAt,
    flushPendingSave, saveStatusText, keepLocalVersion, useRemoteVersion,
    beginNoteSession, invalidateNoteSession,
  } = autosave;

  const navigation = createNoteNavigation({
    setMainView, setSidebarMode, selectedId, setSelectedId, selectedBranchId, setSelectedBranchId,
    selectedAttachment, setTaskReveal, closeMobileSidebar,
    treeCollections, treeKey, loadTreePage, loadTreeAttachments, refreshTree,
    setBranchExpanded, visibleTreeEntries, getTreeViewport, setScrollTop,
    flushPendingSave, cancelAutoSaveTimer, beginNoteSession,
    setMessage, setTreeMenu, setShowFloatingDetails, setInspectorOpen,
    setSelectedAttachment, setRenamingAttachment, setImageViewerOpen,
    setNote, setTitle, setContent, setRichDocument, setAttributes,
    setInheritedAttributes, setInheritedAttributeError, setBacklinks, setBacklinkError,
    setOutgoingLinks, setOutgoingLinkError, setConflictRemote, setSaveState,
    setBusy, setChildOrderRevision, setTitleOverrides,
    loadNoteRecommendations, invalidateNoteRecommendations,
    initialInspectorOpen: (id: string) => initialStoredBoolean(`notes-core.inspector-open.${id}`),
  });
  const {
    loadInheritedAttributes, loadBacklinks, loadLinks, revealNote,
    openNote, openAttachment, createNote, createNoteFromLink, saveNote,
  } = navigation;

  function mobileNavigate(mode: SidebarMode) {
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

  function selectSidebarMode(mode: SidebarMode) {
    setSidebarMode(mode);
    if (mode === "search") {
      if (activeSearchId()) setMainView("search");
      return;
    }
    if (mainView() === "search") setMainView("note");
    if (mode === "tasks") void loadTasks();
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
        invalidateNoteSession();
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

  const attachments = createAttachments({
    note, attachmentBusy, setAttachmentBusy, setChildOrderRevision,
    attachmentsByParent, setAttachmentsByParent, treeKey, expandBranchesForNote,
    refreshTree, loadTreePage, loadTreeAttachments, setMessage, setPendingAttachmentNoteId,
    setTreeMenu, contextAttachmentInput: () => contextAttachmentInput,
    setPendingAttachmentDelete, selectedAttachment, setSelectedAttachment,
    setRenamingAttachment, attachmentRenameBusy, setAttachmentRenameBusy,
    attachmentNameDraft, setAttachmentNameDraft, setImageViewerOpen,
  });
  const {
    uploadNoteAttachment, requestUploadToNote, requestDeleteAttachment,
    startRenamingAttachment, cancelRenamingAttachment, saveAttachmentName,
    removeNoteAttachment, formatAttachmentSize, attachmentIcon,
    attachmentKindLabel, isPdfAttachment,
  } = attachments;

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

  function noteTitleById(noteId: string): string {
    for (const collection of Object.values(treeCollections())) {
      for (const item of collection.items) {
        if (item.noteId === noteId) return item.title;
      }
    }
    return noteId === note()?.id ? title() || note()?.title || "Nota" : "Nota";
  }

  async function openTask(task: TaskItem) {
    await openNote(task.noteId, undefined, { preserveSidebar: true, reveal: nextTaskReveal(task) });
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
    resetSidebarPreferenceForViewport();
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
        <AppSidebar
          sidebarCollapsed={sidebarCollapsed}
          sidebarWidth={sidebarWidth}
          sidebarMode={sidebarMode}
          activeSearchId={activeSearchId}
          searchSessions={searchSessions}
          tasks={tasks}
          tasksLoading={tasksLoading}
          tasksError={tasksError}
          busy={busy}
          treeWindow={treeWindow}
          treeCollections={treeCollections}
          expandedBranches={expandedBranches}
          selectedId={selectedId}
          selectedBranchId={selectedBranchId}
          selectedAttachment={selectedAttachment}
          titleOverrides={titleOverrides}
          toggleSidebar={toggleSidebar}
          startSidebarResize={startSidebarResize}
          handleResizerKeyDown={handleResizerKeyDown}
          onSelectMode={selectSidebarMode}
          onNewNote={() => setNewNoteTarget({ parentId: null })}
          onRefreshTasks={() => void loadTasks()}
          attachTreeViewport={attachTreeViewport}
          handleTreeScroll={handleTreeScroll}
          dropBranchOnRoot={dropBranchOnRoot}
          toggleTreeBranch={toggleTreeBranch}
          openNote={openNote}
          setTreeMenu={setTreeMenu}
          moveBranch={moveBranch}
          moveAttachment={moveAttachmentById}
          requestDeleteNote={requestDeleteNote}
          linkSelectedNote={linkSelectedNote}
          retryTreeCollection={retryTreeCollection}
          openAttachment={openAttachment}
          requestDeleteAttachment={requestDeleteAttachment}
          attachmentIcon={attachmentIcon}
          refreshAfterLimboRestore={refreshAfterLimboRestore}
          taskExcerptParts={taskExcerptParts}
          openTask={openTask}
          selectSearchSession={selectSearchSession}
          closeSearchSession={closeSearchSession}
        />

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
                  <NoteEditorHeader
                    noteType={note()?.type ?? "text"}
                    title={title()}
                    updatedAt={noteUpdatedAt()}
                    drawingTitleCollapsed={drawingTitleCollapsed()}
                    mapTitleCollapsed={mapTitleCollapsed()}
                    sheetTitleCollapsed={sheetTitleCollapsed()}
                    expanded={drawingExpanded()}
                    actions={renderNoteActions()}
                    onTitleInput={updateTitle}
                    onToggleDrawingTitle={toggleDrawingTitle}
                    onToggleMapTitle={toggleMapTitle}
                    onToggleSheetTitle={toggleSheetTitle}
                    onToggleExpanded={() => setDrawingExpanded(!drawingExpanded())}
                  />
                  <NoteEditorBody
                    note={note}
                    title={title}
                    content={content}
                    setContent={setContent}
                    richDocument={richDocument}
                    setRichDocument={setRichDocument}
                    taskReveal={taskReveal}
                    drawingRevision={drawingRevision}
                    childOrderRevision={childOrderRevision}
                    titleOverrides={titleOverrides}
                    onMarkDirty={markDirty}
                    onOpenNote={(id) => void openNote(id)}
                    onCreateNote={createNoteFromLink}
                    onError={setMessage}
                  />
                </article>
              </Show>
            }>
              {(attachment) => (
                <>
                  <AttachmentWorkspace
                    attachment={attachment}
                    message={message}
                    renaming={renamingAttachment}
                    nameDraft={attachmentNameDraft}
                    setNameDraft={setAttachmentNameDraft}
                    renameBusy={attachmentRenameBusy}
                    pdfHeaderCollapsed={pdfHeaderCollapsed}
                    isPdf={isPdfAttachment}
                    kindLabel={attachmentKindLabel}
                    formatSize={formatAttachmentSize}
                    attachmentIcon={attachmentIcon}
                    noteTitleById={noteTitleById}
                    onStartRename={startRenamingAttachment}
                    onSaveRename={() => void saveAttachmentName()}
                    onCancelRename={cancelRenamingAttachment}
                    onDelete={requestDeleteAttachment}
                    onOpenImage={() => setImageViewerOpen(true)}
                    onOpenNote={(id) => void openNote(id)}
                    onTogglePdfHeader={togglePdfHeader}
                  />
                </>
              )}
            </Show>
              </>
            }>
              <SearchWorkspace
                session={activeSearchSession}
                getSnippetParts={searchSnippetParts}
                onOpenNote={(id) => void openNote(id)}
              />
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

          <Inspector
            mainView={mainView}
            inspectorOpen={inspectorOpen}
            note={note}
            title={title}
            attributes={attributes}
            attributeName={attributeName}
            setAttributeName={setAttributeName}
            attributeValue={attributeValue}
            setAttributeValue={setAttributeValue}
            attributeInheritable={attributeInheritable}
            setAttributeInheritable={setAttributeInheritable}
            onAddAttribute={addAttribute}
            onRemoveAttribute={removeAttribute}
            recommendations={noteRecommendations}
            recommendationError={recommendationError}
            onOpenNote={(id) => void openNote(id)}
            onAddSuggestedTag={(tag) => void addSuggestedTag(tag)}
            inheritedAttributes={inheritedAttributes}
            inheritedAttributeError={inheritedAttributeError}
            backlinks={backlinks}
            backlinkError={backlinkError}
            onRefreshBacklinks={() => { const id = selectedId(); if (id) void loadBacklinks(id); }}
            outgoingLinks={outgoingLinks}
            outgoingLinkError={outgoingLinkError}
            onRefreshLinks={() => { const id = selectedId(); if (id) void loadLinks(id); }}
            onClose={() => {
              setInspectorOpen(false);
              const id = selectedId();
              if (id) persistStoredBoolean(`notes-core.inspector-open.${id}`, false);
            }}
          />

        </div>
      </div>

      <MobileBottomNav mode={sidebarMode} onNavigate={mobileNavigate} />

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

      <TreeContextMenu
        menu={treeMenu}
        selectedId={selectedId}
        attachmentBusy={attachmentBusy}
        onClose={() => setTreeMenu(null)}
        onCreateChild={(noteId, branchId) => { void runMenuAction(() => createTreeChild(noteId, branchId)); }}
        onUpload={requestUploadToNote}
        onCloneSelected={(noteId, title) => { void runMenuAction(() => linkSelectedNote(noteId, title)); }}
        onUnlink={(branchId) => { void runMenuAction(() => unlinkBranch(branchId)); }}
        onDelete={(noteId, title) => { void runMenuAction(() => requestDeleteNote(noteId, title)); }}
      />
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
