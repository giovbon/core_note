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
  renamingAttachmentTarget: Accessor<Attachment | null>;
  setRenamingAttachmentTarget: Setter<Attachment | null>;
  attachmentRenameBusy: Accessor<boolean>;
  setAttachmentRenameBusy: Setter<boolean>;
  setAttachmentRenameError: Setter<string>;
  setAttachmentNameDraft: Setter<string>;
  attachmentDialogNameDraft: Accessor<string>;
  setAttachmentDialogNameDraft: Setter<string>;
  setImageViewerOpen: Setter<boolean>;
}

export function createAttachments(deps: AttachmentDependencies) {
  const {
    note, attachmentBusy, setAttachmentBusy, setChildOrderRevision,
    attachmentsByParent, setAttachmentsByParent, treeKey, expandBranchesForNote,
    refreshTree, loadTreePage, loadTreeAttachments, setMessage, setPendingAttachmentNoteId,
    setTreeMenu, contextAttachmentInput, setPendingAttachmentDelete,
    selectedAttachment, setSelectedAttachment,
    renamingAttachmentTarget, setRenamingAttachmentTarget,
    attachmentRenameBusy, setAttachmentRenameBusy,
    setAttachmentRenameError, setAttachmentNameDraft,
    attachmentDialogNameDraft, setAttachmentDialogNameDraft, setImageViewerOpen,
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

  let inlineRenameTimer: number | undefined;
  let inlineRenameRevision = 0;
  let inlineRenamePending: { attachmentId: string; fileName: string; revision: number } | null = null;
  let inlineRenameTask: Promise<void> | null = null;

  function applyRenamedAttachment(renamed: Attachment, notify = true) {
    setAttachmentsByParent((currentMap) => {
      const next: Record<string, Attachment[]> = {};
      for (const [key, items] of Object.entries(currentMap)) {
        next[key] = items.map((entry) => entry.id === renamed.id ? renamed : entry);
      }
      return next;
    });
    if (selectedAttachment()?.id === renamed.id) {
      setSelectedAttachment(renamed);
      if (inlineRenamePending?.attachmentId !== renamed.id) {
        setAttachmentNameDraft(renamed.fileName);
      }
    }
    setChildOrderRevision((revision) => revision + 1);
    if (notify) setMessage(`Anexo renomeado para "${renamed.fileName}".`);
  }

  function updateAttachmentTitle(item: Attachment, value: string) {
    setAttachmentNameDraft(value);
    setMessage("");
    const revision = ++inlineRenameRevision;
    inlineRenamePending = { attachmentId: item.id, fileName: value, revision };
    if (inlineRenameTimer !== undefined) window.clearTimeout(inlineRenameTimer);
    inlineRenameTimer = window.setTimeout(() => {
      inlineRenameTimer = undefined;
      void flushAttachmentTitleRename();
    }, 700);
  }

  async function flushAttachmentTitleRename(): Promise<void> {
    if (inlineRenameTimer !== undefined) {
      window.clearTimeout(inlineRenameTimer);
      inlineRenameTimer = undefined;
    }
    const pending = inlineRenamePending;
    if (!pending) return;

    const name = pending.fileName.trim();
    if (!name) {
      if (inlineRenamePending?.revision === pending.revision) {
        inlineRenamePending = null;
        if (selectedAttachment()?.id === pending.attachmentId) {
          setAttachmentNameDraft(selectedAttachment()?.fileName ?? "");
        }
        setMessage("Informe um nome para o anexo");
      }
      return;
    }

    if (inlineRenameTask) {
      await inlineRenameTask;
      if (inlineRenamePending && inlineRenamePending.revision !== pending.revision) {
        await flushAttachmentTitleRename();
      }
      return;
    }

    let current: Attachment | undefined;
    for (const items of Object.values(attachmentsByParent())) {
      current = items.find((entry) => entry.id === pending.attachmentId);
      if (current) break;
    }
    if (!current && selectedAttachment()?.id === pending.attachmentId) current = selectedAttachment() ?? undefined;
    if (!current) {
      inlineRenamePending = null;
      return;
    }
    if (name === current.fileName) {
      if (inlineRenamePending?.revision === pending.revision) inlineRenamePending = null;
      return;
    }

    const revision = pending.revision;
    const task = (async () => {
      try {
        const renamed = await api.renameAttachment(current!.id, name);
        applyRenamedAttachment(renamed, false);
        if (inlineRenamePending?.revision === revision) {
          inlineRenamePending = null;
          if (selectedAttachment()?.id === renamed.id) setAttachmentNameDraft(renamed.fileName);
        }
      } catch (error) {
        if (inlineRenamePending?.revision === revision) {
          inlineRenamePending = null;
          if (selectedAttachment()?.id === pending.attachmentId) {
            setAttachmentNameDraft(selectedAttachment()?.fileName ?? "");
          }
          setMessage(error instanceof Error ? error.message : "Não foi possível renomear o anexo");
        }
      }
    })();
    inlineRenameTask = task;
    await task;
    if (inlineRenameTask === task) inlineRenameTask = null;
    if (inlineRenamePending && inlineRenamePending.revision !== revision) {
      await flushAttachmentTitleRename();
    }
  }

  function requestRenameAttachment(item: Attachment) {
    setTreeMenu(null);
    setAttachmentDialogNameDraft(item.fileName);
    setAttachmentRenameError("");
    setRenamingAttachmentTarget(item);
    setMessage("");
  }

  function cancelAttachmentRenameDialog() {
    setRenamingAttachmentTarget(null);
    setAttachmentDialogNameDraft("");
    setAttachmentRenameError("");
  }

  async function saveAttachmentRenameDialog() {
    const target = renamingAttachmentTarget();
    if (!target || attachmentRenameBusy()) return;
    const name = attachmentDialogNameDraft().trim();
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
      setAttachmentDialogNameDraft("");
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
    if (item.mediaType.startsWith("image/")) return "image";
    if (isPdfAttachment(item)) return "file-pdf";
    if (isEpubAttachment(item)) return "file-epub";
    return "paperclip";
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
    updateAttachmentTitle, flushAttachmentTitleRename,
    requestRenameAttachment, cancelAttachmentRenameDialog, saveAttachmentRenameDialog,
    removeNoteAttachment, formatAttachmentSize, attachmentIcon,
    attachmentKindLabel, isPdfAttachment, isEpubAttachment,
  };
}
