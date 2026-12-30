import { createRoot, createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, type Note, type ProseMirrorDocument } from "../api";
import { createNoteAutosave } from "./useNoteAutosave";

vi.mock("../api", () => ({
  APIError: class extends Error {
    status: number;
    constructor(message: string, status: number) {
      super(message);
      this.status = status;
    }
  },
  api: {
    updateNote: vi.fn(),
    note: vi.fn(),
  },
}));

const note: Note = {
  id: "note-1",
  title: "Nota original",
  type: "text",
  mime: "text/plain",
  content: "Conteúdo",
  documentVersion: 1,
  createdAt: "2026-12-29T00:00:00Z",
  updatedAt: "2026-12-29T00:00:00Z",
};

describe("createNoteAutosave", () => {
  let dispose = () => {};

  afterEach(() => {
    dispose();
    dispose = () => {};
    vi.clearAllMocks();
  });

  it("atualiza backlinks e links de saída após salvar a última edição", async () => {
    const refreshNoteLinks = vi.fn();
    const updatedNote = { ...note, title: "Título atualizado", updatedAt: "2026-12-30T00:00:00Z" };
    vi.mocked(api.updateNote).mockResolvedValue(updatedNote);

    const controller = createRoot((disposeRoot) => {
      dispose = disposeRoot;
      const [currentNote, setNote] = createSignal<Note | null>(note);
      const [title, setTitle] = createSignal("Título atualizado");
      const [content, setContent] = createSignal(note.content);
      const [richDocument, setRichDocument] = createSignal<ProseMirrorDocument | null>(null);
      const [saveState, setSaveState] = createSignal<"saved" | "dirty" | "saving" | "error" | "conflict">("saved");
      const [conflictRemote, setConflictRemote] = createSignal<Note | null>(null);
      const [, setMessage] = createSignal("");
      const [, setTitleOverrides] = createSignal<Record<string, string>>({});
      const [, setDrawingRevision] = createSignal(0);

      return createNoteAutosave({
        note: currentNote,
        setNote,
        title,
        setTitle,
        content,
        setContent,
        richDocument,
        setRichDocument,
        selectedId: () => note.id,
        saveState,
        setSaveState,
        setMessage,
        setTitleOverrides,
        conflictRemote,
        setConflictRemote,
        setDrawingRevision,
        sidebarMode: () => "notes",
        scheduleNoteRecommendationsRefresh: vi.fn(),
        cancelNoteRecommendationsRefresh: vi.fn(),
        refreshNoteLinks,
        loadTasks: vi.fn(),
      });
    });

    controller.markDirty();
    expect(await controller.flushPendingSave()).toBe(true);
    expect(refreshNoteLinks).toHaveBeenCalledTimes(1);
    expect(refreshNoteLinks).toHaveBeenCalledWith(note.id);
  });
});
