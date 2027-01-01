import { createRoot, createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, type Attachment, type Note } from "../api";
import type { TreeMenuAnchor } from "../components/TreeItem";
import { createAttachments } from "./useAttachments";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      uploadAttachment: vi.fn(),
      renameAttachment: vi.fn(),
      deleteAttachment: vi.fn(),
    },
  };
});

const noteA: Note = {
  id: "note-a",
  title: "Nota A",
  type: "text",
  mime: "text/plain",
  content: "conteúdo",
  documentVersion: 1,
  createdAt: "2026-12-29T00:00:00Z",
  updatedAt: "2026-12-29T00:00:00Z",
};

function makeAttachment(overrides: Partial<Attachment> = {}): Attachment {
  return {
    id: "att-1",
    noteId: "note-a",
    parentId: "note-a",
    sha256: "a".repeat(64),
    fileName: "primeiro.txt",
    mediaType: "text/plain",
    size: 10,
    createdAt: "2026-12-29T00:00:00Z",
    position: 0,
    ...overrides,
  };
}

function createController(initial: {
  attachmentBusy?: boolean;
  selectedAttachment?: Attachment | null;
  renamingAttachmentTarget?: Attachment | null;
  attachmentNameDraft?: string;
  attachmentDialogNameDraft?: string;
  attachmentsByParent?: Record<string, Attachment[]>;
} = {}) {
  let dispose = () => {};
  const deps = createRoot((disposeRoot) => {
    dispose = disposeRoot;
    const [note] = createSignal<Note | null>(noteA);
    const [attachmentBusy, setAttachmentBusy] = createSignal(initial.attachmentBusy ?? false);
    const [childOrderRevision, setChildOrderRevision] = createSignal(0);
    const [attachmentsByParent, setAttachmentsByParent] = createSignal<Record<string, Attachment[]>>(
      initial.attachmentsByParent ?? {},
    );
    const [message, setMessage] = createSignal("");
    const [pendingAttachmentNoteId, setPendingAttachmentNoteId] = createSignal<string | null>(null);
    const [treeMenu, setTreeMenu] = createSignal<TreeMenuAnchor | null>(null);
    const [pendingAttachmentDelete, setPendingAttachmentDelete] = createSignal<Attachment | null>(null);
    const [selectedAttachment, setSelectedAttachment] = createSignal<Attachment | null>(
      initial.selectedAttachment ?? null,
    );
    const [renamingAttachmentTarget, setRenamingAttachmentTarget] = createSignal<Attachment | null>(
      initial.renamingAttachmentTarget ?? null,
    );
    const [attachmentRenameBusy, setAttachmentRenameBusy] = createSignal(false);
    const [attachmentRenameError, setAttachmentRenameError] = createSignal("");
    const [attachmentNameDraft, setAttachmentNameDraft] = createSignal(initial.attachmentNameDraft ?? "");
    const [attachmentDialogNameDraft, setAttachmentDialogNameDraft] = createSignal(initial.attachmentDialogNameDraft ?? "");
    const [imageViewerOpen, setImageViewerOpen] = createSignal(false);
    const expandBranchesForNote = vi.fn();
    const refreshTree = vi.fn(async () => {});
    const loadTreePage = vi.fn(async () => {});
    const loadTreeAttachments = vi.fn(async () => {});
    const click = vi.fn();
    const attachments = createAttachments({
      note,
      attachmentBusy,
      setAttachmentBusy,
      setChildOrderRevision,
      attachmentsByParent,
      setAttachmentsByParent,
      treeKey: (parentId) => parentId ?? "__root__",
      expandBranchesForNote,
      refreshTree,
      loadTreePage,
      loadTreeAttachments,
      setMessage,
      setPendingAttachmentNoteId,
      setTreeMenu,
      contextAttachmentInput: () => ({ click }) as unknown as HTMLInputElement | undefined,
      setPendingAttachmentDelete,
      selectedAttachment,
      setSelectedAttachment,
      renamingAttachmentTarget,
      setRenamingAttachmentTarget,
      attachmentRenameBusy,
      setAttachmentRenameBusy,
      setAttachmentRenameError,
      setAttachmentNameDraft,
      attachmentDialogNameDraft,
      setAttachmentDialogNameDraft,
      setImageViewerOpen,
    });
    return {
      attachments,
      attachmentBusy,
      childOrderRevision,
      attachmentsByParent,
      message,
      pendingAttachmentNoteId,
      pendingAttachmentDelete,
      selectedAttachment,
      renamingAttachmentTarget,
      attachmentRenameBusy,
      attachmentRenameError,
      attachmentNameDraft,
      attachmentDialogNameDraft,
      imageViewerOpen,
      expandBranchesForNote,
      refreshTree,
      loadTreePage,
      loadTreeAttachments,
      click,
    };
  });
  return { ...deps, dispose };
}

describe("createAttachments", () => {
  let dispose = () => {};

  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    dispose();
    dispose = () => {};
  });

  it("ignora novo upload enquanto outro já está em andamento", async () => {
    const controller = createController({ attachmentBusy: true });
    dispose = controller.dispose;

    await controller.attachments.uploadNoteAttachment(new File(["x"], "novo.txt"), "note-a");

    expect(api.uploadAttachment).not.toHaveBeenCalled();
    expect(controller.attachmentBusy()).toBe(true);
  });

  it("faz upload, atualiza cache local e recarrega árvore e anexos", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const created = makeAttachment({ id: "att-created", fileName: "novo.txt" });
    vi.mocked(api.uploadAttachment).mockResolvedValueOnce(created);

    await controller.attachments.uploadNoteAttachment(new File(["x"], "novo.txt"), "note-a");

    expect(api.uploadAttachment).toHaveBeenCalledWith("note-a", expect.any(File));
    await vi.waitFor(() => {
      expect(controller.attachmentsByParent()["note-a"]).toEqual([created]);
      expect(controller.attachmentBusy()).toBe(false);
    });
    expect(controller.expandBranchesForNote).toHaveBeenCalledWith("note-a");
    expect(controller.refreshTree).toHaveBeenCalledTimes(1);
    expect(controller.loadTreePage).toHaveBeenCalledWith("note-a", true);
    expect(controller.loadTreeAttachments).toHaveBeenCalledWith("note-a");
    expect(controller.message()).toBe('"novo.txt" foi anexado como nota de arquivo.');
    expect(controller.childOrderRevision()).toBe(1);
  });

  it("limpa estado de upload e informa erro quando a API falha", async () => {
    const controller = createController();
    dispose = controller.dispose;
    vi.mocked(api.uploadAttachment).mockRejectedValueOnce(new Error("Falha no upload"));

    await controller.attachments.uploadNoteAttachment(new File(["x"], "novo.txt"), "note-a");

    await vi.waitFor(() => expect(controller.attachmentBusy()).toBe(false));
    expect(controller.message()).toBe("Falha no upload");
    expect(controller.refreshTree).not.toHaveBeenCalled();
  });

  it("renomeia o anexo automaticamente e atualiza o cache sem exigir confirmação", async () => {
    const attachment = makeAttachment();
    const sibling = makeAttachment({ id: "att-2", fileName: "segundo.txt" });
    const renamed = { ...attachment, fileName: "renomeado.pdf" };
    const controller = createController({
      selectedAttachment: attachment,
      attachmentsByParent: { "note-a": [attachment, sibling], "note-b": [attachment] },
    });
    dispose = controller.dispose;
    vi.mocked(api.renameAttachment).mockResolvedValueOnce(renamed);

    controller.attachments.updateAttachmentTitle(attachment, "renomeado.pdf");
    await controller.attachments.flushAttachmentTitleRename();

    expect(api.renameAttachment).toHaveBeenCalledWith("att-1", "renomeado.pdf");
    expect(controller.attachmentsByParent()["note-a"]).toEqual([renamed, sibling]);
    expect(controller.attachmentsByParent()["note-b"]).toEqual([renamed]);
    expect(controller.selectedAttachment()).toEqual(renamed);
    expect(controller.attachmentNameDraft()).toBe("renomeado.pdf");
    expect(controller.childOrderRevision()).toBe(1);
    expect(controller.message()).toBe("");
  });

  it("não envia renomeação inline quando o nome está vazio", async () => {
    const attachment = makeAttachment();
    const controller = createController({ selectedAttachment: attachment });
    dispose = controller.dispose;

    controller.attachments.updateAttachmentTitle(attachment, "   ");
    await controller.attachments.flushAttachmentTitleRename();

    expect(api.renameAttachment).not.toHaveBeenCalled();
    expect(controller.message()).toBe("Informe um nome para o anexo");
  });

  it("usa erro local do diálogo ao falhar a renomeação pelo diálogo", async () => {
    const target = makeAttachment();
    const controller = createController({
      renamingAttachmentTarget: target,
      attachmentDialogNameDraft: "novo.pdf",
    });
    dispose = controller.dispose;
    vi.mocked(api.renameAttachment).mockRejectedValueOnce(new Error("Nome duplicado"));

    await controller.attachments.saveAttachmentRenameDialog();

    await vi.waitFor(() => expect(controller.attachmentRenameBusy()).toBe(false));
    expect(controller.attachmentRenameError()).toBe("Nome duplicado");
    expect(controller.renamingAttachmentTarget()).toEqual(target);
    expect(controller.message()).toBe("");
  });

  it("remove anexo do cache e fecha visualização quando era o anexo selecionado", async () => {
    const attachment = makeAttachment();
    const sibling = makeAttachment({ id: "att-2", fileName: "segundo.txt" });
    const controller = createController({
      selectedAttachment: attachment,
      attachmentsByParent: { "note-a": [attachment, sibling] },
    });
    dispose = controller.dispose;
    vi.mocked(api.deleteAttachment).mockResolvedValueOnce(undefined);

    await controller.attachments.removeNoteAttachment(attachment);

    expect(api.deleteAttachment).toHaveBeenCalledWith("att-1");
    await vi.waitFor(() => {
      expect(controller.attachmentsByParent()["note-a"]).toEqual([sibling]);
      expect(controller.selectedAttachment()).toBeNull();
      expect(controller.imageViewerOpen()).toBe(false);
    });
    expect(controller.refreshTree).toHaveBeenCalledTimes(1);
    await vi.waitFor(() => expect(controller.loadTreeAttachments).toHaveBeenCalledWith("note-a"));
    expect(controller.message()).toBe('Anexo "primeiro.txt" excluído.');
  });

  it("mantém utilitários de apresentação de anexos", () => {
    const controller = createController();
    dispose = controller.dispose;
    expect(controller.attachments.formatAttachmentSize(512)).toBe("512 B");
    expect(controller.attachments.formatAttachmentSize(2048)).toBe("2.0 KB");
    expect(controller.attachments.attachmentIcon(makeAttachment({ mediaType: "image/png" }))).toBe("image");
    expect(controller.attachments.attachmentIcon(makeAttachment({ mediaType: "application/pdf" }))).toBe("file-pdf");
    expect(controller.attachments.attachmentIcon(makeAttachment({ fileName: "livro.epub", mediaType: "application/octet-stream" }))).toBe("file-epub");
    expect(controller.attachments.attachmentIcon(makeAttachment({ fileName: "nota.txt", mediaType: "text/plain" }))).toBe("paperclip");
    expect(controller.attachments.attachmentKindLabel(makeAttachment({ mediaType: "application/pdf" }))).toBe("PDF");
    expect(controller.attachments.isPdfAttachment(makeAttachment({ mediaType: "application/pdf; charset=binary" }))).toBe(true);
    expect(controller.attachments.isEpubAttachment(makeAttachment({ fileName: "LIVRO.EPUB", mediaType: "application/octet-stream" }))).toBe(true);
    expect(controller.attachments.isEpubAttachment(makeAttachment({ mediaType: "application/epub+zip" }))).toBe(true);
    expect(controller.attachments.attachmentKindLabel(makeAttachment({ fileName: "livro.epub", mediaType: "application/octet-stream" }))).toBe("EPUB");
  });
});
