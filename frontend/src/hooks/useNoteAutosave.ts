import type { Accessor, Setter } from "solid-js";
import { APIError, api, type Note, type ProseMirrorDocument } from "../api";

export type NoteSaveState = "saved" | "dirty" | "saving" | "error" | "conflict";

interface NoteAutosaveDependencies {
  note: Accessor<Note | null>;
  setNote: Setter<Note | null>;
  title: Accessor<string>;
  setTitle: Setter<string>;
  content: Accessor<string>;
  setContent: Setter<string>;
  richDocument: Accessor<ProseMirrorDocument | null>;
  setRichDocument: Setter<ProseMirrorDocument | null>;
  selectedId: Accessor<string | null>;
  saveState: Accessor<NoteSaveState>;
  setSaveState: Setter<NoteSaveState>;
  setMessage: Setter<string>;
  setTitleOverrides: Setter<Record<string, string>>;
  conflictRemote: Accessor<Note | null>;
  setConflictRemote: Setter<Note | null>;
  setDrawingRevision: Setter<number>;
  sidebarMode: Accessor<"notes" | "search" | "tasks" | "limbo">;
  scheduleNoteRecommendationsRefresh: (id: string) => void;
  cancelNoteRecommendationsRefresh: () => void;
  refreshNoteLinks: (id: string) => void;
  loadTasks: () => void | Promise<void>;
}

export function createNoteAutosave(deps: NoteAutosaveDependencies) {
  const {
    note, setNote, title, setTitle, content, setContent, richDocument, setRichDocument,
    selectedId, saveState, setSaveState, setMessage, setTitleOverrides,
    conflictRemote, setConflictRemote, setDrawingRevision, sidebarMode,
    scheduleNoteRecommendationsRefresh, cancelNoteRecommendationsRefresh, refreshNoteLinks, loadTasks,
  } = deps;
  let debounceTimer: number | undefined;
  let activeSave: Promise<void> | null = null;
  let editRevision = 0;
  let noteSession = 0;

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
    cancelNoteRecommendationsRefresh();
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
          setTitleOverrides((items) => ({ ...items, [saved.id]: saved.title }));
          if (editRevision === revision) {
            setSaveState("saved");
            setMessage("");
            scheduleNoteRecommendationsRefresh(saved.id);
            refreshNoteLinks(saved.id);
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
    cancelNoteRecommendationsRefresh();
    setNote(remote);
    setConflictRemote(null);
    setSaveState("dirty");
    setMessage("Salvando sua versão sobre a versão mais recente…");
    scheduleAutoSave(0);
  }

  function useRemoteVersion() {
    const remote = conflictRemote();
    if (!remote) return;
    cancelNoteRecommendationsRefresh();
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



  function beginNoteSession() {
    cancelAutoSaveTimer();
    cancelNoteRecommendationsRefresh();
    noteSession += 1;
    editRevision = 0;
  }

  function invalidateNoteSession() {
    beginNoteSession();
  }

  return {
    cancelAutoSaveTimer, scheduleAutoSave, markDirty, updateTitle, noteUpdatedAt,
    flushPendingSave, saveStatusText, keepLocalVersion, useRemoteVersion,
    beginNoteSession, invalidateNoteSession,
  };
}
