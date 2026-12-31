import { createRoot, createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  api,
  type Attachment,
  type Attribute,
  type InheritedAttribute,
  type Note,
  type ProseMirrorDocument,
  type SearchResult,
} from "../api";
import type { TreeMenuAnchor } from "../components/TreeItem";
import type { TaskRevealTarget } from "../taskMarkers";
import { createNoteNavigation } from "./useNoteNavigation";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      note: vi.fn(),
      attributes: vi.fn(),
      inheritedAttributes: vi.fn(),
      notePath: vi.fn(),
    },
  };
});

function makeNote(id: string, title: string): Note {
  return {
    id,
    title,
    type: "text",
    mime: "text/plain",
    content: title,
    documentVersion: 1,
    createdAt: "2026-12-29T00:00:00Z",
    updatedAt: "2026-12-29T00:00:00Z",
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const noteA = makeNote("note-a", "Nota A");
const noteB = makeNote("note-b", "Nota B");

function createController() {
  let dispose = () => {};
  const deps = createRoot((disposeRoot) => {
    dispose = disposeRoot;
    const [selectedId, setSelectedId] = createSignal<string | null>(null);
    const [selectedBranchId, setSelectedBranchId] = createSignal<string | null>(null);
    const [selectedAttachment, setSelectedAttachment] = createSignal<Attachment | null>(null);
    const [note, setNote] = createSignal<Note | null>(null);
    const [title, setTitle] = createSignal("");
    const [content, setContent] = createSignal("");
    const [richDocument, setRichDocument] = createSignal<ProseMirrorDocument | null>(null);
    const [attributes, setAttributes] = createSignal<Attribute[]>([]);
    const [inheritedAttributes, setInheritedAttributes] = createSignal<InheritedAttribute[]>([]);
    const [inheritedAttributeError, setInheritedAttributeError] = createSignal("");
    const [backlinks, setBacklinks] = createSignal<SearchResult[]>([]);
    const [backlinkError, setBacklinkError] = createSignal("");
    const [outgoingLinks, setOutgoingLinks] = createSignal<SearchResult[]>([]);
    const [outgoingLinkError, setOutgoingLinkError] = createSignal("");
    const [conflictRemote, setConflictRemote] = createSignal<Note | null>(null);
    const [saveState, setSaveState] = createSignal<"saved" | "dirty" | "saving" | "error" | "conflict">("saved");
    const [busy, setBusy] = createSignal(false);
    const [childOrderRevision, setChildOrderRevision] = createSignal(0);
    const [titleOverrides, setTitleOverrides] = createSignal<Record<string, string>>({});
    const [message, setMessage] = createSignal("");
    const [mainView, setMainView] = createSignal<"note" | "search">("note");
    const [sidebarMode, setSidebarMode] = createSignal<"notes" | "search" | "tasks" | "limbo">("notes");
    const flushPendingSave = vi.fn(async () => true);
    const refreshNoteLinks = vi.fn();
    const loadNoteRecommendations = vi.fn();
    const invalidateNoteRecommendations = vi.fn();
    const beginNoteSession = vi.fn();
    const refreshTree = vi.fn(async () => {});
    const loadTreePage = vi.fn(async () => {});
    const loadTreeAttachments = vi.fn(async () => {});
    const setBranchExpanded = vi.fn();
    const closeMobileSidebar = vi.fn();
    const controller = createNoteNavigation({
      setMainView,
      setSidebarMode,
      selectedId,
      setSelectedId,
      selectedBranchId,
      setSelectedBranchId,
      selectedAttachment,
      setTaskReveal: createSignal<TaskRevealTarget | null>(null)[1],
      closeMobileSidebar,
      treeCollections: () => ({}),
      treeKey: (parentId) => parentId ?? "__root__",
      loadTreePage,
      loadTreeAttachments,
      refreshTree,
      setBranchExpanded,
      visibleTreeEntries: () => [],
      getTreeViewport: () => undefined,
      setScrollTop: createSignal(0)[1],
      flushPendingSave,
      cancelAutoSaveTimer: vi.fn(),
      beginNoteSession,
      setMessage,
      setTreeMenu: createSignal<TreeMenuAnchor | null>(null)[1],
      setShowFloatingDetails: createSignal(false)[1],
      setInspectorOpen: createSignal(false)[1],
      setSelectedAttachment,
      setRenamingAttachment: createSignal(false)[1],
      setImageViewerOpen: createSignal(false)[1],
      setNote,
      setTitle,
      setContent,
      setRichDocument,
      setAttributes,
      setInheritedAttributes,
      setInheritedAttributeError,
      setBacklinks,
      setBacklinkError,
      setOutgoingLinks,
      setOutgoingLinkError,
      refreshNoteLinks,
      setConflictRemote,
      setSaveState,
      setBusy,
      setChildOrderRevision,
      setTitleOverrides,
      loadNoteRecommendations,
      invalidateNoteRecommendations,
      initialInspectorOpen: () => false,
    });
    return {
      controller,
      selectedId,
      setSelectedId,
      selectedBranchId,
      note,
      title,
      content,
      inheritedAttributes,
      inheritedAttributeError,
      message,
      mainView,
      sidebarMode,
      busy,
      flushPendingSave,
      refreshNoteLinks,
      loadNoteRecommendations,
      invalidateNoteRecommendations,
      beginNoteSession,
      refreshTree,
      loadTreePage,
      loadTreeAttachments,
      closeMobileSidebar,
    };
  });
  return { ...deps, dispose };
}

describe("createNoteNavigation", () => {
  let dispose = () => {};

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.attributes).mockResolvedValue([]);
    vi.mocked(api.inheritedAttributes).mockResolvedValue([]);
    vi.mocked(api.notePath).mockResolvedValue([]);
  });

  afterEach(() => {
    dispose();
    dispose = () => {};
  });

  it("ignora a conclusão de uma abertura antiga quando outra nota foi aberta depois", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const firstNote = deferred<Note>();
    vi.mocked(api.note).mockImplementation((id) => {
      if (id === "note-a") return firstNote.promise;
      return Promise.resolve(noteB);
    });

    const openingA = controller.controller.openNote("note-a");
    await vi.waitFor(() => expect(api.note).toHaveBeenCalledWith("note-a"));
    await controller.controller.openNote("note-b");
    expect(controller.selectedId()).toBe("note-b");
    expect(controller.note()?.id).toBe("note-b");
    expect(controller.title()).toBe("Nota B");

    firstNote.resolve(noteA);
    await openingA;
    expect(controller.selectedId()).toBe("note-b");
    expect(controller.note()?.id).toBe("note-b");
    expect(controller.title()).toBe("Nota B");
    expect(controller.beginNoteSession).toHaveBeenCalledTimes(1);
  });

  it("não busca a nota quando o salvamento pendente não termina", async () => {
    const controller = createController();
    dispose = controller.dispose;
    controller.flushPendingSave.mockResolvedValueOnce(false);

    await controller.controller.openNote("note-a");

    expect(controller.flushPendingSave).toHaveBeenCalledTimes(1);
    expect(api.note).not.toHaveBeenCalled();
    expect(controller.selectedId()).toBeNull();
    expect(controller.note()).toBeNull();
  });

  it("reabre a nota já selecionada sem refazer a carga e atualiza os links", async () => {
    const controller = createController();
    dispose = controller.dispose;
    controller.setSelectedId("note-a");
    await vi.waitFor(() => expect(controller.selectedId()).toBe("note-a"));

    await controller.controller.openNote("note-a");

    expect(api.note).not.toHaveBeenCalled();
    expect(controller.refreshNoteLinks).toHaveBeenCalledWith("note-a");
    expect(api.notePath).toHaveBeenCalledWith("note-a", undefined);
    expect(controller.closeMobileSidebar).toHaveBeenCalledTimes(1);
  });

  it("descarta atributos herdados de uma nota que deixou de estar selecionada", async () => {
    const controller = createController();
    dispose = controller.dispose;
    controller.setSelectedId("note-a");
    await vi.waitFor(() => expect(controller.selectedId()).toBe("note-a"));
    const response = deferred<InheritedAttribute[]>();
    vi.mocked(api.inheritedAttributes).mockReturnValueOnce(response.promise);

    const loading = controller.controller.loadInheritedAttributes("note-a");
    controller.setSelectedId("note-b");
    await vi.waitFor(() => expect(controller.selectedId()).toBe("note-b"));
    response.resolve([{
      id: "tag-1", noteId: "note-a", name: "status", value: "done",
      isInheritable: true, position: 0, createdAt: "now", updatedAt: "now", sourceNoteTitle: "Nota A",
    }]);
    await loading;

    expect(controller.inheritedAttributes()).toEqual([]);
    expect(controller.inheritedAttributeError()).toBe("");
  });

  it("exibe erro ao abrir nota e mantém a seleção anterior", async () => {
    const controller = createController();
    dispose = controller.dispose;
    controller.setSelectedId("note-a");
    await vi.waitFor(() => expect(controller.selectedId()).toBe("note-a"));
    vi.mocked(api.note).mockRejectedValueOnce(new Error("Falha ao abrir"));

    await controller.controller.openNote("note-b");

    expect(controller.message()).toBe("Falha ao abrir");
    expect(controller.selectedId()).toBe("note-a");
  });
});
