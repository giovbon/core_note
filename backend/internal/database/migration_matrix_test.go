package database

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// migrationNames returns every embedded migration in application order.
func migrationNames(t *testing.T) []string {
	t.Helper()
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("no migrations embedded")
	}
	return names
}

// openAtMigrationVersion creates a database with exactly the first version
// migrations applied and recorded in the ledger, as if it had been created by
// an older build of the application.
func openAtMigrationVersion(t *testing.T, names []string, version int) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), fmt.Sprintf("v%d.db", version)))
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })

	if _, err := db.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("create migration ledger: %v", err)
	}
	for _, name := range names[:version] {
		contents, err := fs.ReadFile(migrationFiles, name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := db.Exec(string(contents)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?, 'legacy')`, name); err != nil {
			t.Fatalf("record migration %s: %v", name, err)
		}
	}
	return db
}

func seedDatabaseAtVersion(t *testing.T, db *sql.DB, version int) {
	t.Helper()
	const now = "2025-01-02T03:04:05Z"
	const blobHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, is_deleted, created_at, updated_at)
		VALUES('legacy-note', 'Legacy Alpha', 'text', 'text/plain', 'texto legado preservado', 0, ?, ?)
	`, now, now); err != nil {
		t.Fatalf("seed legacy note: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO branches(id, parent_id, child_id, position, created_at)
		VALUES('branch-legacy', NULL, 'legacy-note', 0, ?)
	`, now); err != nil {
		t.Fatalf("seed branch: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, is_deleted, created_at, updated_at)
		VALUES('legacy-drawing', 'Drawing Note', 'drawing', 'application/json',
			'{"elements":[{"type":"text","text":"conteudo desenhotexto","originalText":"conteudo desenhotexto","fontFamily":"5"}],"appState":{"viewBackgroundColor":"#ffffff"}}',
			0, ?, ?)
	`, now, now); err != nil {
		t.Fatalf("seed legacy drawing: %v", err)
	}

	if version < 21 {
		attributeKind := "label"
		if version < 5 {
			// Migration 005 must normalize legacy relation attributes to labels.
			attributeKind = "relation"
		}
		if _, err := db.Exec(`
			INSERT INTO attributes(id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at)
			VALUES('attr-legacy', 'legacy-note', ?, 'status', 'draft', 1, 0, ?, ?)
		`, attributeKind, now, now); err != nil {
			t.Fatalf("seed attribute: %v", err)
		}
	} else {
		if _, err := db.Exec(`
			INSERT INTO attributes(id, note_id, name, value, is_inheritable, position, created_at, updated_at)
			VALUES('attr-legacy', 'legacy-note', 'status', 'draft', 1, 0, ?, ?)
		`, now, now); err != nil {
			t.Fatalf("seed attribute: %v", err)
		}
	}

	if version >= 2 {
		if _, err := db.Exec(`
			INSERT INTO notes(id, title, type, mime, content, document_json, document_version, is_deleted, created_at, updated_at)
			VALUES('rich-note', 'Rich Note', 'text', 'text/plain', 'projeção rica', '{"type":"doc","content":[{"type":"paragraph"}]}', 1, 0, ?, ?)
		`, now, now); err != nil {
			t.Fatalf("seed rich note: %v", err)
		}
		if _, err := db.Exec(`
			INSERT INTO branches(id, parent_id, child_id, position, created_at)
			VALUES('branch-rich', NULL, 'rich-note', 1, ?)
		`, now); err != nil {
			t.Fatalf("seed rich branch: %v", err)
		}
	}

	if version >= 3 {
		if _, err := db.Exec(`
			INSERT INTO blobs(sha256, size, media_type, created_at)
			VALUES(?, 5, 'text/plain', ?)
		`, blobHash, now); err != nil {
			t.Fatalf("seed blob: %v", err)
		}
		if version == 3 {
			if _, err := db.Exec(`
				INSERT INTO note_attachments(id, note_id, blob_sha256, file_name, created_at)
				VALUES('att-legacy', 'legacy-note', ?, 'arquivo.txt', ?)
			`, blobHash, now); err != nil {
				t.Fatalf("seed attachment: %v", err)
			}
		} else if version < 9 {
			if _, err := db.Exec(`
				INSERT INTO note_attachments(id, note_id, parent_id, blob_sha256, file_name, created_at)
				VALUES('att-legacy', 'legacy-note', NULL, ?, 'arquivo.txt', ?)
			`, blobHash, now); err != nil {
				t.Fatalf("seed attachment at root: %v", err)
			}
		} else {
			if _, err := db.Exec(`
				INSERT INTO note_attachments(id, note_id, parent_id, blob_sha256, file_name, created_at, is_inline)
				VALUES('att-legacy', 'legacy-note', NULL, ?, 'arquivo.txt', ?, 1)
			`, blobHash, now); err != nil {
				t.Fatalf("seed inline attachment: %v", err)
			}
		}
	}

	if version >= 6 {
		legacyView, richView := "grid", "list"
		switch {
		case version == 6:
			legacyView, richView = "cards", "grid"
		case version == 7:
			legacyView, richView = "compact", "list"
		}
		if _, err := db.Exec(`INSERT INTO note_views(note_id, view) VALUES('legacy-note', ?), ('rich-note', ?)`, legacyView, richView); err != nil {
			t.Fatalf("seed note views: %v", err)
		}
	}
}

func TestMigrationMatrixUpgradesEveryHistoricalVersion(t *testing.T) {
	names := migrationNames(t)
	for version := 1; version <= len(names); version++ {
		version := version
		t.Run(fmt.Sprintf("v%02d_to_latest", version), func(t *testing.T) {
			db := openAtMigrationVersion(t, names, version)
			seedDatabaseAtVersion(t, db, version)

			if err := migrate(db, migrationFiles); err != nil {
				t.Fatalf("upgrade from v%02d: %v", version, err)
			}
			// Re-running migrations must be a no-op.
			if err := migrate(db, migrationFiles); err != nil {
				t.Fatalf("repeat migrate from v%02d: %v", version, err)
			}

			var recorded int
			if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&recorded); err != nil {
				t.Fatalf("count migrations: %v", err)
			}
			if recorded != len(names) {
				t.Fatalf("recorded migrations = %d, want %d", recorded, len(names))
			}

			var title, content string
			var document sql.NullString
			var documentVersion int
			if err := db.QueryRow(`
				SELECT title, content, document_json, document_version FROM notes WHERE id = 'legacy-note'
			`).Scan(&title, &content, &document, &documentVersion); err != nil {
				t.Fatalf("read legacy note: %v", err)
			}
			if title != "Legacy Alpha" || content != "texto legado preservado" {
				t.Fatalf("legacy note changed: title=%q content=%q", title, content)
			}
			if document.Valid || documentVersion != 1 {
				t.Fatalf("legacy note document = %v version=%d, want null/1", document, documentVersion)
			}

			var richDocument string
			if version >= 2 {
				if err := db.QueryRow(`SELECT document_json FROM notes WHERE id = 'rich-note'`).Scan(&richDocument); err != nil {
					t.Fatalf("read rich note: %v", err)
				}
				if !strings.Contains(richDocument, `"type":"doc"`) {
					t.Fatalf("rich document changed: %q", richDocument)
				}
			}

			wantBranches := 1
			if version >= 2 {
				wantBranches = 2
			}
			var branches int
			if err := db.QueryRow(`SELECT COUNT(*) FROM branches`).Scan(&branches); err != nil {
				t.Fatalf("count branches: %v", err)
			}
			if branches != wantBranches {
				t.Fatalf("branches = %d, want %d", branches, wantBranches)
			}

			var attrName, attrValue string
			var inheritable int
			if err := db.QueryRow(`SELECT name, value, is_inheritable FROM attributes WHERE id = 'attr-legacy'`).Scan(&attrName, &attrValue, &inheritable); err != nil {
				t.Fatalf("read attribute: %v", err)
			}
			if attrName != "status" || attrValue != "draft" || inheritable != 1 {
				t.Fatalf("attribute = %q/%q/%d, want status/draft/1", attrName, attrValue, inheritable)
			}
			var kindColumns int
			if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('attributes') WHERE name = 'kind'`).Scan(&kindColumns); err != nil {
				t.Fatalf("inspect attributes schema: %v", err)
			}
			if kindColumns != 0 {
				t.Fatalf("attributes still has kind column")
			}

			if version >= 3 {
				var parent sql.NullString
				var isInline int
				if err := db.QueryRow(`SELECT parent_id, is_inline FROM note_attachments WHERE id = 'att-legacy'`).Scan(&parent, &isInline); err != nil {
					t.Fatalf("read attachment: %v", err)
				}
				wantParent := ""
				if version == 3 {
					wantParent = "legacy-note"
				}
				if parent.Valid != (wantParent != "") || parent.String != wantParent {
					t.Fatalf("attachment parent = %v, want %q", parent, wantParent)
				}
				wantInline := 0
				if version >= 9 {
					wantInline = 1
				}
				if isInline != wantInline {
					t.Fatalf("attachment is_inline = %d, want %d", isInline, wantInline)
				}
			}

			if version >= 6 {
				wantLegacyView, wantRichView := "grid", "list"
				if version == 6 {
					wantLegacyView, wantRichView = "list", "grid"
				}
				gotViews := map[string]string{}
				rows, err := db.Query(`SELECT note_id, view FROM note_views`)
				if err != nil {
					t.Fatalf("read views: %v", err)
				}
				for rows.Next() {
					var noteID, view string
					if err := rows.Scan(&noteID, &view); err != nil {
						t.Fatalf("scan view: %v", err)
					}
					gotViews[noteID] = view
				}
				rows.Close()
				if gotViews["legacy-note"] != wantLegacyView || gotViews["rich-note"] != wantRichView {
					t.Fatalf("views = %#v, want legacy=%q rich=%q", gotViews, wantLegacyView, wantRichView)
				}
			}

			var drawingSearchContent sql.NullString
			if err := db.QueryRow(`SELECT search_content FROM notes WHERE id = 'legacy-drawing'`).Scan(&drawingSearchContent); err != nil {
				t.Fatalf("read legacy drawing search content: %v", err)
			}
			if !drawingSearchContent.Valid || drawingSearchContent.String != "conteudo desenhotexto" {
				t.Fatalf("legacy drawing search content = %#v, want extracted text", drawingSearchContent)
			}

			var matches int
			if err := db.QueryRow(`SELECT COUNT(*) FROM notes_fts WHERE notes_fts MATCH 'legacy'`).Scan(&matches); err != nil {
				t.Fatalf("query FTS after upgrade: %v", err)
			}
			if matches != 1 {
				t.Fatalf("FTS matches for legacy = %d, want 1", matches)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM notes_fts WHERE notes_fts MATCH 'desenhotexto'`).Scan(&matches); err != nil {
				t.Fatalf("query updated drawing FTS: %v", err)
			}
			if matches != 1 {
				t.Fatalf("FTS matches for drawing text = %d, want 1", matches)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM notes_fts WHERE notes_fts MATCH 'originalText'`).Scan(&matches); err != nil {
				t.Fatalf("query drawing metadata FTS: %v", err)
			}
			if matches != 0 {
				t.Fatalf("FTS matches for drawing JSON metadata = %d, want 0", matches)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM notes_fts WHERE notes_fts MATCH 'arquivo'`).Scan(&matches); err != nil {
				t.Fatalf("query legacy attachment filename FTS: %v", err)
			}
			wantAttachmentMatches := 0
			if version >= 3 && version < 9 {
				wantAttachmentMatches = 1
			}
			if matches != wantAttachmentMatches {
				t.Fatalf("FTS matches for legacy attachment filename = %d, want %d (migration version %d)", matches, wantAttachmentMatches, version)
			}
			if _, err := db.Exec(`UPDATE notes SET title = 'Renamed After Upgrade' WHERE id = 'legacy-note'`); err != nil {
				t.Fatalf("update title after upgrade: %v", err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM notes_fts WHERE notes_fts MATCH 'renamed'`).Scan(&matches); err != nil {
				t.Fatalf("query updated FTS: %v", err)
			}
			if matches != 1 {
				t.Fatalf("FTS matches for renamed = %d, want 1", matches)
			}

			rows, err := db.Query(`PRAGMA foreign_key_check`)
			if err != nil {
				t.Fatalf("foreign_key_check: %v", err)
			}
			defer rows.Close()
			if rows.Next() {
				t.Fatal("foreign_key_check reported violations after upgrade")
			}

			if !slices.Contains(names, "migrations/010_inline_image_gc_index.sql") {
				t.Fatal("expected migration 010 to be embedded")
			}
		})
	}
}
