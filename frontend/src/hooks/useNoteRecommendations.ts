import { createSignal, onCleanup, type Accessor } from "solid-js";
import { api, type NoteRecommendations } from "../api";

export function createNoteRecommendations(deps: { selectedId: Accessor<string | null> }) {
  const { selectedId } = deps;
  const [noteRecommendations, setNoteRecommendations] = createSignal<NoteRecommendations | null>(null);
  const [recommendationError, setRecommendationError] = createSignal("");
  let recommendationRequest = 0;
  let recommendationTimer: number | undefined;

  function clearRecommendationTimer() {
    if (recommendationTimer !== undefined) {
      window.clearTimeout(recommendationTimer);
      recommendationTimer = undefined;
    }
  }

  function loadNoteRecommendations(id: string) {
    const request = ++recommendationRequest;
    clearRecommendationTimer();
    setNoteRecommendations(null);
    setRecommendationError("");
    void fetchNoteRecommendations(id, request, 0);
  }

  async function fetchNoteRecommendations(id: string, request: number, attempt: number) {
    try {
      const result = await api.noteRecommendations(id);
      if (request !== recommendationRequest || selectedId() !== id) return;
      setNoteRecommendations(result);
      if (result.status === "indexing" && attempt < 120) {
        recommendationTimer = window.setTimeout(() => {
          recommendationTimer = undefined;
          void fetchNoteRecommendations(id, request, attempt + 1);
        }, 2000);
      }
    } catch (error) {
      if (request !== recommendationRequest || selectedId() !== id) return;
      setRecommendationError(error instanceof Error ? error.message : "Falha ao carregar recomendações");
    }
  }

  function invalidateNoteRecommendations() {
    recommendationRequest += 1;
    clearRecommendationTimer();
    setNoteRecommendations(null);
    setRecommendationError("");
  }

  onCleanup(clearRecommendationTimer);

  return {
    noteRecommendations,
    recommendationError,
    loadNoteRecommendations,
    invalidateNoteRecommendations,
  };
}
