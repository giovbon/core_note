package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarkdownExportPreservesTablesOrderedListsAndInternalLinks(t *testing.T) {
	document := map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{
				"type":  "orderedList",
				"attrs": map[string]any{"start": float64(3)},
				"content": []any{
					map[string]any{"type": "listItem", "content": []any{
						map[string]any{"type": "paragraph", "content": []any{
							map[string]any{"type": "text", "text": "Primeiro item"},
						}},
					}},
					map[string]any{"type": "listItem", "content": []any{
						map[string]any{"type": "paragraph", "content": []any{
							map[string]any{"type": "text", "text": "Segundo item"},
						}},
					}},
				},
			},
			map[string]any{
				"type": "table",
				"content": []any{
					map[string]any{"type": "tableRow", "content": []any{
						map[string]any{"type": "tableHeader", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "Nome"}}}}},
						map[string]any{"type": "tableHeader", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "Valor"}}}}},
					}},
					map[string]any{"type": "tableRow", "content": []any{
						map[string]any{"type": "tableCell", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "CPU"}}}}},
						map[string]any{"type": "tableCell", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "Xeon"}}}}},
					}},
				},
			},
			map[string]any{"type": "paragraph", "content": []any{
				map[string]any{"type": "text", "text": "Abrir referência", "marks": []any{
					map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": "target-note"}},
				}},
			}},
		},
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	data := portableExport{
		Notes: []portableNote{
			{ID: "source-note", Title: "Origem", Type: "text", Document: encoded},
			{ID: "target-note", Title: "Destino", Type: "text"},
		},
	}
	entries, err := writeMarkdownExport(dir, data)
	if err != nil {
		t.Fatalf("write Markdown export: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("Markdown files = %d, want 2", len(entries))
	}
	content, err := os.ReadFile(filepath.Join(dir, "note-000001.md"))
	if err != nil {
		t.Fatal(err)
	}
	markdown := string(content)
	for _, expected := range []string{
		"3. Primeiro item",
		"4. Segundo item",
		"| Nome | Valor |",
		"| --- | --- |",
		"| CPU | Xeon |",
		"[Abrir referência](<note-000002.md>)",
	} {
		if !strings.Contains(markdown, expected) {
			t.Errorf("Markdown export missing %q:\n%s", expected, markdown)
		}
	}
}

func TestMarkdownExportKeepsCapturedFrontmatterAtDocumentStart(t *testing.T) {
	document := map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{
				"type":  "codeBlock",
				"attrs": map[string]any{"language": "yaml"},
				"content": []any{map[string]any{
					"type": "text",
					"text": "---\ntitle: Capturado\nsource: https://example.com\n---",
				}},
			},
			map[string]any{"type": "paragraph", "content": []any{
				map[string]any{"type": "text", "text": "Conteúdo do artigo"},
			}},
		},
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	_, err = writeMarkdownExport(dir, portableExport{
		Notes: []portableNote{{ID: "captured", Title: "Capturado", Type: "text", Document: encoded}},
	})
	if err != nil {
		t.Fatalf("write Markdown export: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "note-000001.md"))
	if err != nil {
		t.Fatal(err)
	}
	markdown := string(content)
	expectedPrefix := "---\ntitle: Capturado\nsource: https://example.com\n---\n\n# Capturado"
	if !strings.HasPrefix(markdown, expectedPrefix) {
		t.Fatalf("frontmatter is not at the beginning of the exported note:\n%s", markdown)
	}
	fence := strings.Repeat("\x60", 3)
	if strings.Contains(markdown, fence+"yaml") || !strings.Contains(markdown, "Conteúdo do artigo") {
		t.Fatalf("frontmatter block was not converted into metadata and content:\n%s", markdown)
	}
}

func TestMarkdownExportPreservesYouTubeVideoLinkAndTimestampText(t *testing.T) {
	document := map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{
				"type": "youtubeVideo",
				"attrs": map[string]any{
					"blockId": "0123456789abcdef0123456789abcdef",
					"videoId": "dQw4w9WgXcQ",
				},
			},
			map[string]any{
				"type": "paragraph",
				"content": []any{
					map[string]any{
						"type": "text",
						"text": "Goroutines começam aqui [3:06].",
						"marks": []any{
							map[string]any{
								"type": "videoTimestamp",
								"attrs": map[string]any{
									"blockId": "0123456789abcdef0123456789abcdef",
									"seconds": float64(186),
								},
							},
						},
					},
				},
			},
		},
	}
	markdown := markdownNode(document, nil)
	for _, expected := range []string{
		"[Vídeo do YouTube](<https://www.youtube.com/watch?v=dQw4w9WgXcQ>)",
		"Goroutines começam aqui \\[3:06\\].",
	} {
		if !strings.Contains(markdown, expected) {
			t.Errorf("Markdown export missing %q:\n%s", expected, markdown)
		}
	}
}
