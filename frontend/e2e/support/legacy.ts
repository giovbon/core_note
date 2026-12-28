import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import type { TestWorkspace } from "./server";

export interface LegacyFixture {
  noteId: string;
  noteTitle: string;
  noteContent: string;
  attributeId: string;
  attachmentId: string;
  attachmentName: string;
  attachmentContent: string;
  blobSha256: string;
}

function projectRoot(): string {
  return process.env.E2E_ROOT
    ?? path.resolve(fileURLToPath(new URL("../../..", import.meta.url)));
}

/**
 * Cria um banco no formato da migration 003 (anterior a parent_id de anexos,
 * normalização de labels, views e posição de anexos) para que o servidor real
 * execute todas as migrações restantes ao iniciar.
 */
export async function createLegacyVersionThreeDatabase(workspace: TestWorkspace): Promise<LegacyFixture> {
  const { DatabaseSync } = await import("node:sqlite");
  const migrationsDir = path.join(projectRoot(), "backend", "internal", "database", "migrations");
  const migrations = [
    "001_initial.sql",
    "002_document_storage.sql",
    "003_attachment_blobs.sql",
  ];

  const db = new DatabaseSync(workspace.dbPath);
  try {
    db.exec("CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)");
    for (const name of migrations) {
      db.exec(fs.readFileSync(path.join(migrationsDir, name), "utf8"));
      db.prepare("INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)").run(`migrations/${name}`, "legacy");
    }

    const now = "2025-01-02T03:04:05Z";
    const noteId = "legacy-note-e2e";
    const noteTitle = "Nota legada E2E";
    const noteContent = "conteúdo legado preservado";
    const attachmentId = "legacy-attachment-e2e";
    const attachmentName = "legado.txt";
    const attachmentContent = "conteúdo do anexo legado";
    const blobSha256 = createHash("sha256").update(attachmentContent).digest("hex");

    db.prepare(`
      INSERT INTO notes(id, title, type, mime, content, is_deleted, created_at, updated_at)
      VALUES(?, ?, 'text', 'text/plain', ?, 0, ?, ?)
    `).run(noteId, noteTitle, noteContent, now, now);
    db.prepare(`
      INSERT INTO branches(id, parent_id, child_id, position, created_at)
      VALUES('legacy-branch-e2e', NULL, ?, 0, ?)
    `).run(noteId, now);
    db.prepare(`
      INSERT INTO attributes(id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at)
      VALUES('legacy-attribute-e2e', ?, 'relation', 'status', 'legacy', 1, 0, ?, ?)
    `).run(noteId, now, now);
    db.prepare(`
      INSERT INTO blobs(sha256, size, media_type, created_at)
      VALUES(?, ?, 'text/plain; charset=utf-8', ?)
    `).run(blobSha256, Buffer.byteLength(attachmentContent), now);
    db.prepare(`
      INSERT INTO note_attachments(id, note_id, blob_sha256, file_name, created_at)
      VALUES(?, ?, ?, ?, ?)
    `).run(attachmentId, noteId, blobSha256, attachmentName, now);

    const blobPath = path.join(workspace.blobDir, blobSha256.slice(0, 2), blobSha256);
    fs.mkdirSync(path.dirname(blobPath), { recursive: true, mode: 0o700 });
    fs.writeFileSync(blobPath, attachmentContent);

    return {
      noteId,
      noteTitle,
      noteContent,
      attributeId: "legacy-attribute-e2e",
      attachmentId,
      attachmentName,
      attachmentContent,
      blobSha256,
    };
  } finally {
    db.close();
  }
}
