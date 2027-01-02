import { createRoot, createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  APIError,
  api,
  type Attachment,
  type Attribute,
  type InheritedAttribute,
  type Note,
  type ProseMirrorDocument,
  type SearchResult,
  type TreeItem,
} from "../api";
import { createNoteMutations } from "./useNoteMutations";
import type { NoteSaveState } from "./useNoteAutosave";
import { ROOT_TREE_KEY, type TreeCollection } from "./useNoteTree";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      deleteNote: vi.fn(),
      note: vi.fn(),
      updateBranch: vi.fn(),
      moveAttachment: vi.fn(),
      createBranch: vi.fn(),
      deleteBranch: vi.fn(),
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

const noteA = makeNote("note-a", "Nota A");
const noteB = makeNote("note-b", "Nota B");

function createController(initial: {
  note?: Note | null;
  selectedId?: string | null;
  selectedAttachment?: Attachment | null;
  attachmentsByParent?: Record<string, Attachment[]>;
} = {}) {
  let dispose = () => {};
  const deps = createRoot((disposeRoot) => {
    dispose = disposeRoot;
    const [note, setNote] = createSignal<Note | null>(initial.note ?? null);
    const [selectedId, setSelectedId] = createSignal<string | null>(initial.selectedId ?? null);
    const [selectedAttachment, setSelectedAttachment] = createSignal<Attachment | null>(initial.selectedAttachment ?? null);
    const [title, setTitle] = createSignal(initial.note?.title ?? "");
    const [attachmentsByParent, setAttachmentsByParent] = createSignal<Record<string, Attachment[]>>(
      initial.attachmentsByParent ?? {},
    );
    const [treeCollections] = createSignal<Record<string, TreeCollection>>({});
    const [rootNodes] = createSignal<TreeItem[]>([]);
    const [childOrderRevision, setChildOrderRevision] = createSignal(0);
    const [message, setMessage] = createSignal("");
    const [showFloatingDetails, setShowFloatingDetails] = createSignal(false);
    const [content, setContent] = createSignal(initial.note?.content ?? "");
    const [richDocument, setRichDocument] = createSignal<ProseMirrorDocument | null>(null);
    const [attributes, setAttributes] = createSignal<Attribute[]>([]);
    const [inheritedAttributes, setInheritedAttributes] = createSignal<InheritedAttribute[]>([]);
    const [backlinks, setBacklinks] = createSignal<SearchResult[]>([]);
    const [outgoingLinks, setOutgoingLinks] = createSignal<SearchResult[]>([]);
    const [outgoingLinkError, setOutgoingLinkError] = createSignal("");
    const [conflictRemote, setConflictRemote] = createSignal<Note | null>(null);
    const [saveState, setSaveState] = createSignal<NoteSaveState>("saved");
    const refreshNoteLinks = vi.fn();
    const flushPendingSave = vi.fn(async () => true);
    const invalidateNoteSession = vi.fn();
    const refreshTree = vi.fn(async () => {});
    const loadTreeAttachments = vi.fn(async () => {});
    const loadTreePage = vi.fn(async () => {});
    const expandBranchesForNote = vi.fn();
    const moveBranchLocally = vi.fn(() => ({ rollback: vi.fn(), applied: true }));
    const loadInheritedAttributes = vi.fn();
    const noteTitleById = vi.fn((id: string) => id === "note-b" ? "Nota B" : id);
    const mutations = createNoteMutations({
      note,
      selectedId,
      selectedAttachment,
      title,
      attachmentsByParent,
      setAttachmentsByParent,
      treeCollections,
      rootNodes,
      setSelectedAttachment,
      setChildOrderRevision,
      setMessage,
      setNote,
      setShowFloatingDetails,
      setSelectedId,
      setTitle,
      setContent,
      setRichDocument,
      setAttributes,
      setInheritedAttributes,
      setBacklinks,
      setOutgoingLinks,
      setOutgoingLinkError,
      setConflictRemote,
      setSaveState,
      refreshNoteLinks,
      flushPendingSave,
      invalidateNoteSession,
      refreshTree,
      loadTreeAttachments,
      loadTreePage,
      treeKey: (parentId) => parentId ?? ROOT_TREE_KEY,
      expandBranchesForNote,
      moveBranchLocally,
      loadInheritedAttributes,
      noteTitleById,
    });
    return {
      mutations,
      note,
      selectedId,
      selectedAttachment,
      title,
      attachmentsByParent,
      childOrderRevision,
      message,
      showFloatingDetails,
      content,
      richDocument,
      attributes,
      inheritedAttributes,
      backlinks,
      outgoingLinks,
      outgoingLinkError,
      conflictRemote,
      saveState,
      refreshNoteLinks,
      flushPendingSave,
      invalidateNoteSession,
      refreshTree,
      loadTreeAttachments,
      loadTreePage,
      expandBranchesForNote,
      moveBranchLocally,
      loadInheritedAttributes,
      noteTitleById,
    };
  });
  return { ...deps, dispose };
}

describe("createNoteMutations", () => {
  let dispose = () => {};

  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    dispose();
    dispose = () => {};
  });

  it("não exclui nota aberta quando o salvamento pendente não conclui", async () => {
    const controller = createController({ note: noteA, selectedId: "note-a" });
    dispose = controller.dispose;
    controller.flushPendingSave.mockResolvedValueOnce(false);

    await controller.mutations.deleteNoteToLimbo("note-a", "Nota A");

    expect(controller.flushPendingSave).toHaveBeenCalledTimes(1);
    expect(api.deleteNote).not.toHaveBeenCalled();
    expect(controller.invalidateNoteSession).not.toHaveBeenCalled();
    expect(controller.selectedId()).toBe("note-a");
  });

  it("fecha a nota aberta e limpa o estado ao movê-la para o Limbo", async () => {
    const controller = createController({
      note: noteA,
      selectedId: "note-a",
      attachmentsByParent: { [ROOT_TREE_KEY]: [], "parent-x": [] },
    });
    dispose = controller.dispose;
    vi.mocked(api.deleteNote).mockResolvedValueOnce(undefined);

    await controller.mutations.deleteNoteToLimbo("note-a", "Nota A");

    expect(api.deleteNote).toHaveBeenCalledWith("note-a");
    expect(controller.flushPendingSave).toHaveBeenCalledTimes(1);
    expect(controller.invalidateNoteSession).toHaveBeenCalledTimes(1);
    expect(controller.refreshTree).toHaveBeenCalledTimes(1);
    expect(controller.loadTreeAttachments).toHaveBeenCalledWith(null);
    expect(controller.loadTreeAttachments).toHaveBeenCalledWith("parent-x");
    expect(controller.note()).toBeNull();
    expect(controller.selectedId()).toBeNull();
    expect(controller.title()).toBe("");
    expect(controller.content()).toBe("");
    expect(controller.richDocument()).toBeNull();
    expect(controller.attributes()).toEqual([]);
    expect(controller.inheritedAttributes()).toEqual([]);
    expect(controller.backlinks()).toEqual([]);
    expect(controller.outgoingLinks()).toEqual([]);
    expect(controller.conflictRemote()).toBeNull();
    expect(controller.saveState()).toBe("saved");
    expect(controller.showFloatingDetails()).toBe(false);
    expect(controller.message()).toBe("“Nota A” e suas subnotas foram movidas para o Limbo");
  });

  it("fecha a nota aberta quando ela foi removida indiretamente junto com uma ancestral", async () => {
    const controller = createController({ note: noteB, selectedId: "note-b" });
    dispose = controller.dispose;
    vi.mocked(api.deleteNote).mockResolvedValueOnce(undefined);
    vi.mocked(api.note).mockRejectedValueOnce(new APIError("Note not found", 404, "note_not_found"));

    await controller.mutations.deleteNoteToLimbo("note-a", "Nota A");

    expect(api.note).toHaveBeenCalledWith("note-b");
    expect(controller.invalidateNoteSession).toHaveBeenCalledTimes(1);
    expect(controller.note()).toBeNull();
    expect(controller.selectedId()).toBeNull();
    expect(controller.message()).toContain("Nota A");
  });

  it("mantém a nota aberta e atualiza links quando outra nota é movida para o Limbo", async () => {
    const controller = createController({ note: noteB, selectedId: "note-b" });
    dispose = controller.dispose;
    vi.mocked(api.deleteNote).mockResolvedValueOnce(undefined);
    vi.mocked(api.note).mockResolvedValueOnce(noteB);

    await controller.mutations.deleteNoteToLimbo("note-a", "Nota A");

    expect(controller.invalidateNoteSession).not.toHaveBeenCalled();
    expect(controller.selectedId()).toBe("note-b");
    expect(controller.note()).toEqual(noteB);
    expect(controller.refreshNoteLinks).toHaveBeenCalledWith("note-b");
  });

  it("informa erro ao mover ramificação, desfaz a prévia local e propaga o erro quando solicitado", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const rollback = vi.fn();
    controller.moveBranchLocally.mockReturnValueOnce({ rollback, applied: true });
    vi.mocked(api.updateBranch).mockRejectedValueOnce(new Error("Falha ao mover"));

    await expect(controller.mutations.moveBranch("branch-1", null, undefined, true)).rejects.toThrow("Falha ao mover");
    expect(controller.moveBranchLocally).toHaveBeenCalledWith("branch-1", null, undefined);
    expect(rollback).toHaveBeenCalledTimes(1);
    expect(controller.message()).toBe("Falha ao mover");
    expect(controller.refreshTree).not.toHaveBeenCalled();
  });

  it("não recarrega a árvore inteira quando a movimentação local foi aplicada", async () => {
    const controller = createController();
    dispose = controller.dispose;
    vi.mocked(api.updateBranch).mockResolvedValueOnce({ branchId: "branch-1", status: "updated" });

    await controller.mutations.moveBranch("branch-1", null, 1);

    expect(api.updateBranch).toHaveBeenCalledWith("branch-1", null, 1);
    expect(controller.refreshTree).not.toHaveBeenCalled();
    expect(controller.message()).toBe("Hierarquia atualizada");
  });

  it("recarrega a árvore quando não foi possível aplicar a movimentação local", async () => {
    const controller = createController();
    dispose = controller.dispose;
    controller.moveBranchLocally.mockReturnValueOnce({ rollback: vi.fn(), applied: false });
    vi.mocked(api.updateBranch).mockResolvedValueOnce({ branchId: "branch-1", status: "updated" });

    await controller.mutations.moveBranch("branch-1", "note-b", 0);

    expect(controller.refreshTree).toHaveBeenCalledTimes(1);
  });
});
