package semantic

import (
	"math"
	"testing"
)

func TestVectorEncodingRoundTrip(t *testing.T) {
	expected := []float32{1, -0.5, 0, 0.125}
	actual, ok := DecodeVector(EncodeVector(expected), len(expected))
	if !ok {
		t.Fatal("DecodeVector rejected a valid vector")
	}
	for index := range expected {
		if actual[index] != expected[index] {
			t.Fatalf("value %d = %v, want %v", index, actual[index], expected[index])
		}
	}
	if _, ok := DecodeVector(EncodeVector(expected), len(expected)+1); ok {
		t.Fatal("DecodeVector accepted a mismatched dimension")
	}
}

func TestCosineSimilarity(t *testing.T) {
	tests := []struct {
		name string
		a, b []float32
		want float64
	}{
		{"same direction", []float32{1, 0}, []float32{2, 0}, 1},
		{"orthogonal", []float32{1, 0}, []float32{0, 1}, 0},
		{"opposite", []float32{1, 0}, []float32{-1, 0}, -1},
		{"zero vector", []float32{0, 0}, []float32{1, 0}, 0},
		{"different dimensions", []float32{1}, []float32{1, 2}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := CosineSimilarity(test.a, test.b)
			if math.Abs(got-test.want) > 1e-9 {
				t.Fatalf("CosineSimilarity() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestEmbeddingTextPrioritizesNoteTitle(t *testing.T) {
	text := embeddingText(noteSnapshot{
		Title: "Docker volumes", Type: "text",
		Content: "Volumes persist data outside the container.",
	})
	want := "Título: Docker volumes\nTipo: text\n\nVolumes persist data outside the container."
	if text != want {
		t.Fatalf("unexpected embedding text: %q", text)
	}
}

func TestStructuredTextSkipsPresentationFields(t *testing.T) {
	var values []string
	collectStructuredText(map[string]any{
		"topic": "Docker", "style": "dark",
		"children": []any{map[string]any{"topic": "Volumes", "id": "node-1"}},
	}, "", &values)
	if len(values) != 2 || values[0] != "Volumes" || values[1] != "Docker" {
		t.Fatalf("structured text = %#v, want Volumes and Docker", values)
	}
}
