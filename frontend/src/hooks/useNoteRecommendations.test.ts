import { createRoot, createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, type NoteRecommendations } from "../api";
import { createNoteRecommendations } from "./useNoteRecommendations";

vi.mock("../api", () => ({
  api: {
    noteRecommendations: vi.fn(),
  },
}));

function makeRecommendations(title: string): NoteRecommendations {
  return {
    status: "ready",
    relatedNotes: [{ noteId: title, title, type: "text" }],
    suggestedTags: [],
    indexedNotes: 3,
  };
}

function createController() {
  let dispose = () => {};
  const controller = createRoot((disposeRoot) => {
    dispose = disposeRoot;
    const [selectedId] = createSignal<string | null>("note-1");
    return createNoteRecommendations({ selectedId });
  });
  return { ...controller, dispose };
}

describe("createNoteRecommendations", () => {
  beforeEach(() => {
    vi.mocked(api.noteRecommendations).mockReset();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("keeps the previous list visible while a refresh is pending", async () => {
    const controller = createController();
    const current = makeRecommendations("Atual");
    const updated = makeRecommendations("Atualizada");
    vi.mocked(api.noteRecommendations)
      .mockResolvedValueOnce(current)
      .mockImplementationOnce(() => new Promise((resolve) => {
        window.setTimeout(() => resolve(updated), 50);
      }));

    controller.loadNoteRecommendations("note-1");
    await vi.waitFor(() => expect(controller.noteRecommendations()).toEqual(current));

    controller.loadNoteRecommendations("note-1", true);
    expect(controller.noteRecommendations()).toEqual(current);
    await vi.waitFor(() => expect(controller.noteRecommendations()).toEqual(updated));
    controller.dispose();
  });

  it("keeps the previous list while the updated note is being re-indexed", async () => {
    const controller = createController();
    const current = makeRecommendations("Atual");
    vi.mocked(api.noteRecommendations)
      .mockResolvedValueOnce(current)
      .mockResolvedValueOnce({
        status: "indexing",
        relatedNotes: [],
        suggestedTags: [],
        indexedNotes: 2,
      });

    controller.loadNoteRecommendations("note-1");
    await vi.waitFor(() => expect(controller.noteRecommendations()).toEqual(current));

    controller.loadNoteRecommendations("note-1", true);
    await vi.waitFor(() => expect(api.noteRecommendations).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(controller.noteRecommendations()).toEqual(current));
    controller.dispose();
  });

  it("cancels a delayed refresh when editing resumes", async () => {
    vi.useFakeTimers();
    const controller = createController();
    vi.mocked(api.noteRecommendations).mockResolvedValue(makeRecommendations("Atual"));

    controller.scheduleNoteRecommendationsRefresh("note-1");
    await vi.advanceTimersByTimeAsync(1000);
    controller.cancelNoteRecommendationsRefresh();
    await vi.advanceTimersByTimeAsync(2000);
    expect(api.noteRecommendations).not.toHaveBeenCalled();

    controller.scheduleNoteRecommendationsRefresh("note-1");
    await vi.advanceTimersByTimeAsync(1800);
    await vi.waitFor(() => expect(api.noteRecommendations).toHaveBeenCalledTimes(1));
    controller.dispose();
  });
});
