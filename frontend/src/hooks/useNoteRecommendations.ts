import { createSignal, onCleanup, type Accessor } from "solid-js";
import { api, type NoteRecommendations } from "../api";

const recommendationRefreshDelay = 1800;

export function createNoteRecommendations(deps: { selectedId: Accessor<string | null> }) {
  const { selectedId } = deps;
  const [noteRecommendations, setNoteRecommendations] = createSignal<NoteRecommendations | null>(null);
  const [recommendationError, setRecommendationError] = createSignal("");
  let recommendationRequest = 0;
  let recommendationTimer: number | undefined;
  let refreshTimer: number | undefined;

  function clearRecommendationTimer() {
    if (recommendationTimer !== undefined) {
      window.clearTimeout(recommendationTimer);
      recommendationTimer = undefined;
    }
  }

  function clearRefreshTimer() {
    if (refreshTimer !== undefined) {
      window.clearTimeout(refreshTimer);
      refreshTimer = undefined;
    }
  }

  function loadNoteRecommendations(id: string, preserveExisting = false) {
    const request = ++recommendationRequest;
    clearRecommendationTimer();
    clearRefreshTimer();
    const previous = preserveExisting && selectedId() === id ? noteRecommendations() : null;
    if (!previous) setNoteRecommendations(null);
    setRecommendationError("");
    void fetchNoteRecommendations(id, request, 0, previous);
  }

  // Refresh only after the user has stopped editing. A new keystroke cancels
  // this timer, so the sidebar does not churn while autosaves are still landing.
  function scheduleNoteRecommendationsRefresh(id: string) {
    clearRefreshTimer();
    refreshTimer = window.setTimeout(() => {
      refreshTimer = undefined;
      if (selectedId() === id) loadNoteRecommendations(id, true);
    }, recommendationRefreshDelay);
  }

  // Stop both delayed refreshes and in-flight/polling requests without clearing
  // the last useful result shown in the sidebar.
  function cancelNoteRecommendationsRefresh() {
    recommendationRequest += 1;
    clearRecommendationTimer();
    clearRefreshTimer();
  }

  async function fetchNoteRecommendations(
    id: string,
    request: number,
    attempt: number,
    previous: NoteRecommendations | null,
  ) {
    try {
      const result = await api.noteRecommendations(id);
      if (request !== recommendationRequest || selectedId() !== id) return;
      // The indexer intentionally marks the updated note as indexing while it
      // regenerates the vector. Keep the last ready list visible until the new
      // recommendations are actually available.
      if (result.status !== "indexing" || !previous) setNoteRecommendations(result);
      if (result.status === "indexing" && attempt < 120) {
        recommendationTimer = window.setTimeout(() => {
          recommendationTimer = undefined;
          void fetchNoteRecommendations(id, request, attempt + 1, previous);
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
    clearRefreshTimer();
    setNoteRecommendations(null);
    setRecommendationError("");
  }

  onCleanup(() => {
    clearRecommendationTimer();
    clearRefreshTimer();
  });

  return {
    noteRecommendations,
    recommendationError,
    loadNoteRecommendations,
    scheduleNoteRecommendationsRefresh,
    cancelNoteRecommendationsRefresh,
    invalidateNoteRecommendations,
  };
}
