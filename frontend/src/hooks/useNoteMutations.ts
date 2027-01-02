import { flush, type Accessor, type Setter } from "solid-js";
import { APIError, api, type Attachment, type Attribute, type InheritedAttribute, type Note, type ProseMirrorDocument, type SearchResult, type TreeItem as TreeNodeData } from "../api";
import { ATTACHMENT_DRAG_MIME } from "../components/TreeItem";
import type { NoteSaveState } from "./useNoteAutosave";
import { ROOT_TREE_KEY, type LocalBranchMove, type TreeCollection } from "./useNoteTree";

interface NoteMutationDependencies {
  note: Accessor<Note | null>;
  selectedId: Accessor<string | null>;
  selectedAttachment: Accessor<Attachment | null>;
  title: Accessor<string>;
  attachmentsByParent: Accessor<Record<string, Attachment[]>>;
  setAttachmentsByParent: Setter<Record<string, Attachment[]>>;
  treeCollections: Accessor<Record<string, TreeCollection>>;
  rootNodes: Accessor<TreeNodeData[]>;
  setSelectedAttachment: Setter<Attachment | null>;
  setChildOrderRevision: Setter<number>;
  setMessage: Setter<string>;
  setNote: Setter<Note | null>;
  setShowFloatingDetails: Setter<boolean>;
  setSelectedId: Setter<string | null>;
  setTitle: Setter<string>;
  setContent: Setter<string>;
  setRichDocument: Setter<ProseMirrorDocument | null>;
  setAttributes: Setter<Attribute[]>;
  setInheritedAttributes: Setter<InheritedAttribute[]>;
  setBacklinks: Setter<SearchResult[]>;
  setOutgoingLinks: Setter<SearchResult[]>;
  setOutgoingLinkError: Setter<string>;
  setConflictRemote: Setter<Note | null>;
  setSaveState: Setter<NoteSaveState>;
  refreshNoteLinks: (noteId: string) => void;
  flushPendingSave: () => Promise<boolean>;
  invalidateNoteSession: () => void;
  refreshTree: () => Promise<void>;
  loadTreeAttachments: (parentId: string | null) => Promise<void>;
  loadTreePage: (parentId: string | null, reset?: boolean) => Promise<void>;
  treeKey: (parentId: string | null) => string;
  expandBranchesForNote: (noteId: string) => void;
  moveBranchLocally: (branchId: string, parentId: string | null, position?: number) => LocalBranchMove;
  loadInheritedAttributes: (noteId: string) => void | Promise<void>;
  noteTitleById: (noteId: string) => string;
}

export function createNoteMutations(deps: NoteMutationDependencies) {
  const {
    note, selectedId, selectedAttachment, title, attachmentsByParent, setAttachmentsByParent,
    treeCollections, rootNodes, setSelectedAttachment, setChildOrderRevision, setMessage,
    setNote, setShowFloatingDetails, setSelectedId, setTitle, setContent, setRichDocument,
    setAttributes, setInheritedAttributes, setBacklinks, setOutgoingLinks, setOutgoingLinkError,
    setConflictRemote, setSaveState, flushPendingSave, invalidateNoteSession, refreshNoteLinks,
    refreshTree, loadTreeAttachments, loadTreePage, treeKey, expandBranchesForNote,
    moveBranchLocally, loadInheritedAttributes, noteTitleById,
  } = deps;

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
          if (error instanceof APIError && error.status === 404) closeOpenNote = true;
        }
      }
      const attachment = selectedAttachment();
      if (attachment && (attachment.noteId === noteId || attachment.parentId === noteId)) {
        setSelectedAttachment(null);
      }
      setChildOrderRevision((revision) => revision + 1);
      if (closeOpenNote) invalidateNoteSession();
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
      } else if (openNoteId) {
        refreshNoteLinks(openNoteId);
      }
      setMessage("“" + noteTitle + "” e suas subnotas foram movidas para o Limbo");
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
    const currentId = selectedId();
    if (currentId) refreshNoteLinks(currentId);
    if (includeDescendants) {
      setMessage(restored > 1
        ? restored + " notas e sua hierarquia foram restauradas"
        : "Nota e hierarquia restauradas");
    } else {
      setMessage("Nota restaurada");
    }
  }

  async function moveBranch(branchId: string, parentId: string | null, position?: number, throwOnError = false) {
    setMessage("");
    const localMove = moveBranchLocally(branchId, parentId, position);
    try {
      await api.updateBranch(branchId, parentId, position);
      setChildOrderRevision((revision) => revision + 1);
      // Local state already reflects the move; a full tree reload here would
      // rebuild every row and cause a visible flash right after the drop.
      if (!localMove.applied) await refreshTree();
      const currentId = selectedId();
      if (currentId) void loadInheritedAttributes(currentId);
      setMessage("Hierarquia atualizada");
    } catch (error) {
      localMove.rollback();
      setMessage(error instanceof Error ? error.message : "Não foi possível mover a ramificação");
      if (throwOnError) throw error;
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
    const previousMap = attachmentsByParent();
    let optimistic = false;
    if (sameParent && position !== undefined) {
      setAttachmentsByParent((current) => {
        const items = current[treeKey(parentId)] ?? [];
        const rest = items.filter((entry) => entry.id !== attachmentId);
        const index = Math.max(0, Math.min(position, rest.length));
        rest.splice(index, 0, item);
        return { ...current, [treeKey(parentId)]: rest };
      });
      flush();
      optimistic = true;
    } else if (!sameParent && attachmentsByParent()[treeKey(parentId)] !== undefined) {
      setAttachmentsByParent((current) => {
        const next: Record<string, Attachment[]> = {};
        for (const [key, items] of Object.entries(current)) {
          next[key] = items.filter((entry) => entry.id !== attachmentId);
        }
        const targetKey = treeKey(parentId);
        next[targetKey] = [...(next[targetKey] ?? []), { ...item, parentId }];
        return next;
      });
      flush();
      optimistic = true;
    }
    try {
      const moved = await api.moveAttachment(item.id, parentId, position);
      setChildOrderRevision((revision) => revision + 1);
      if (!optimistic) {
        setAttachmentsByParent((current) => {
          const next: Record<string, Attachment[]> = {};
          for (const [key, items] of Object.entries(current)) {
            next[key] = items.filter((entry) => entry.id !== moved.id);
          }
          const targetKey = treeKey(parentId);
          next[targetKey] = [...(next[targetKey] ?? []), moved];
          return next;
        });
        flush();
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
        await Promise.all([
          loadTreeAttachments(parentId),
          loadTreeAttachments(item.parentId),
        ]);
      }
      if (sameParent) {
        setMessage('Anexo "' + moved.fileName + '" reordenado.');
      } else {
        const destination = parentId ? '"' + noteTitleById(parentId) + '"' : "a raiz";
        setMessage('"' + moved.fileName + '" movido para ' + destination + ".");
      }
    } catch (error) {
      if (optimistic) {
        setAttachmentsByParent(previousMap);
        flush();
      }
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
      setMessage('"' + childTitle + '" agora também aparece dentro de "' + parentTitle + '". A localização anterior foi mantida.');
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar a nota aqui");
    }
  }

  async function unlinkBranch(branchId: string, _parentId?: string) {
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

  return {
    deleteNoteToLimbo,
    refreshAfterLimboRestore,
    moveBranch,
    moveAttachmentById,
    dropBranchOnRoot,
    linkSelectedNote,
    unlinkBranch,
  };
}
