import type { Accessor, Setter } from "solid-js";
import { api, type Attachment, type Note } from "../api";
import type { TreeMenuAnchor } from "../components/TreeItem";

interface AttachmentDependencies {
  note: Accessor<Note | null>;
  attachmentBusy: Accessor<boolean>;
  setAttachmentBusy: Setter<boolean>;
  setChildOrderRevision: Setter<number>;
  attachmentsByParent: Accessor<Record<string, Attachment[]>>;
  setAttachmentsByParent: Setter<Record<string, Attachment[]>>;
  treeKey: (parentId: string | null) => string;
  expandBranchesForNote: (noteId: string) => void;
  refreshTree: () => Promise<void>;
  loadTreePage: (parentId: string | null, reset?: boolean) => Promise<void>;
  loadTreeAttachments: (parentId: string | null) => Promise<void>;
  setMessage: Setter<string>;
  setPendingAttachmentNoteId: Setter<string | null>;
  setTreeMenu: Setter<TreeMenuAnchor | null>;
  contextAttachmentInput: () => HTMLInputElement | undefined;
  setPendingAttachmentDelete: Setter<Attachment | null>;
  selectedAttachment: Accessor<Attachment | null>;
  setSelectedAttachment: Setter<Attachment | null>;
  setRenamingAttachment: Setter<boolean>;
  renamingAttachmentTarget: Accessor<Attachment | null>;
  setRenamingAttachmentTarget: Setter<Attachment | null>;
  attachmentRenameBusy: Accessor<boolean>;
  setAttachmentRenameBusy: Setter<boolean>;
  setAttachmentRenameError: Setter<string>;
  attachmentNameDraft: Accessor<string>;
  setAttachmentNameDraft: Setter<string>;
  setImageViewerOpen: Setter<boolean>;
}

export function createAttachments(deps: AttachmentDependencies) {
  const {
    note, attachmentBusy, setAttachmentBusy, setChildOrderRevision,
    attachmentsByParent, setAttachmentsByParent, treeKey, expandBranchesForNote,
    refreshTree, loadTreePage, loadTreeAttachments, setMessage, setPendingAttachmentNoteId,
    setTreeMenu, contextAttachmentInput, setPendingAttachmentDelete,
    selectedAttachment, setSelectedAttachment, setRenamingAttachment,
    renamingAttachmentTarget, setRenamingAttachmentTarget,
    attachmentRenameBusy, setAttachmentRenameBusy,
    setAttachmentRenameError, attachmentNameDraft,
    setAttachmentNameDraft, setImageViewerOpen,
  } = deps;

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
    contextAttachmentInput()?.click();
  }


  function requestDeleteAttachment(item: Attachment) {
    setTreeMenu(null);
    setPendingAttachmentDelete(item);
  }

  function applyRenamedAttachment(renamed: Attachment) {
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
    setChildOrderRevision((revision) => revision + 1);
    setMessage(`Anexo renomeado para "${renamed.fileName}".`);
  }

  function startRenamingAttachment(item: Attachment) {
    setAttachmentNameDraft(item.fileName);
    setAttachmentRenameError("");
    setRenamingAttachment(true);
    setMessage("");
  }

  function cancelRenamingAttachment() {
    setRenamingAttachment(false);
    setAttachmentNameDraft("");
    setAttachmentRenameError("");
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
    setAttachmentRenameError("");
    try {
      const renamed = await api.renameAttachment(current.id, name);
      applyRenamedAttachment(renamed);
      setRenamingAttachment(false);
      setAttachmentNameDraft("");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível renomear o anexo");
    } finally {
      setAttachmentRenameBusy(false);
    }
  }

  function requestRenameAttachment(item: Attachment) {
    setTreeMenu(null);
    setAttachmentNameDraft(item.fileName);
    setAttachmentRenameError("");
    setRenamingAttachmentTarget(item);
    setMessage("");
  }

  function cancelAttachmentRenameDialog() {
    setRenamingAttachmentTarget(null);
    setAttachmentNameDraft("");
    setAttachmentRenameError("");
  }

  async function saveAttachmentRenameDialog() {
    const target = renamingAttachmentTarget();
    if (!target || attachmentRenameBusy()) return;
    const name = attachmentNameDraft().trim();
    if (!name) {
      setAttachmentRenameError("Informe um nome para o anexo");
      return;
    }
    setAttachmentRenameBusy(true);
    setAttachmentRenameError("");
    try {
      const renamed = await api.renameAttachment(target.id, name);
      applyRenamedAttachment(renamed);
      setRenamingAttachmentTarget(null);
      setAttachmentNameDraft("");
    } catch (error) {
      setAttachmentRenameError(error instanceof Error ? error.message : "Não foi possível renomear o anexo");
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
    if (item.mediaType.split(";")[0]?.trim().toLowerCase() === "application/pdf") return "PDF";
    if (isEpubAttachment(item)) return "EPUB";
    return item.mediaType || "Arquivo";
  }

  function isPdfAttachment(item: Attachment): boolean {
    return item.mediaType.split(";")[0]?.trim().toLowerCase() === "application/pdf";
  }

  function isEpubAttachment(item: Attachment): boolean {
    const mediaType = item.mediaType.split(";")[0]?.trim().toLowerCase();
    return mediaType === "application/epub+zip" || item.fileName.toLowerCase().endsWith(".epub");
  }


  return {
    uploadNoteAttachment, requestUploadToNote, requestDeleteAttachment,
    startRenamingAttachment, cancelRenamingAttachment, saveAttachmentName,
    requestRenameAttachment, cancelAttachmentRenameDialog, saveAttachmentRenameDialog,
    removeNoteAttachment, formatAttachmentSize, attachmentIcon,
    attachmentKindLabel, isPdfAttachment, isEpubAttachment,
  };
}
