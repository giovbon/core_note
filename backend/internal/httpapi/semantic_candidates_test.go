package httpapi

import "testing"

func TestInsertScoredRelatedNoteKeepsBoundedStableRanking(t *testing.T) {
	items := make([]scoredRelatedNote, 0, 3)
	add := func(id, title string, score float64) {
		t.Helper()
		items = insertScoredRelatedNote(items, scoredRelatedNote{
			RelatedNote: RelatedNote{NoteID: id, Title: title},
			score: score,
			normalizedTitle: normalizedSuggestionTitle(title),
		}, 3)
	}
	add("z", "Zulu", 0.8)
	add("b", "Beta", 0.8)
	add("a", "Alpha", 0.8)
	add("best", "Best", 0.9)
	add("worst", "Worst", 0.1)

	if len(items) != 3 {
		t.Fatalf("retained %d candidates, want 3", len(items))
	}
	want := []string{"best", "a", "b"}
	for i, id := range want {
		if items[i].NoteID != id {
			t.Fatalf("candidate %d = %q, want %q", i, items[i].NoteID, id)
		}
	}

	// Identical score and title preserve the order in which rows were scanned.
	tied := make([]scoredRelatedNote, 0, 2)
	for _, id := range []string{"first", "second"} {
		tied = insertScoredRelatedNote(tied, scoredRelatedNote{
			RelatedNote: RelatedNote{NoteID: id, Title: "Same"},
			score: 0.7,
			normalizedTitle: "same",
		}, 2)
	}
	if tied[0].NoteID != "first" || tied[1].NoteID != "second" {
		t.Fatalf("identical-title tie order = %#v", tied)
	}
}
