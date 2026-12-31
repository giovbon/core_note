import { describe, expect, it, vi } from "vitest";
import type { Attachment, Note, TreeItem } from "./api";
import { captureClipboardNote, formatQuickCaptureTitle } from "./quickCapture";

const NOW = new Date(2026, 11, 31, 13, 7, 42);
const UPDATED_AT = "2026-12-31T16:00:00Z";

function makeNote(id: string, title: string): Note {
  return {
    id, title, type: "text", mime: "text/plain", content: "",
    document: { type: "doc", content: [{ type: "paragraph" }] },
    documentVersion: 1, createdAt: UPDATED_AT, updatedAt: UPDATED_AT,
  };
}

function textClipboard(value: string): Clipboard {
  const item = {
    types: ["text/plain"],
    getType: async () => new Blob([value], { type: "text/plain" }),
  };
  return {
    read: async () => [item],
    readText: async () => value,
  } as unknown as Clipboard;
}

describe("quick capture", () => {
  it("formata o título com data e minuto locais", () => {
    expect(formatQuickCaptureTitle(NOW)).toBe("2026-12-31 13:07");
  });

  it("cria a pasta uma única vez e salva o texto como subnota", async () => {
    const folder = makeNote("quick-folder", "captura_rápida");
    const captured = makeNote("captured-note", "2026-12-31 13:07");
    const createNote = vi.fn()
      .mockResolvedValueOnce(folder)
      .mockResolvedValueOnce(captured);
    const client = {
      tree: vi.fn().mockResolvedValue([] as TreeItem[]),
      createNote,
      uploadInlineImage: vi.fn(),
      updateNote: vi.fn(),
    };

    const result = await captureClipboardNote(client, textClipboard("Texto capturado\n\n**em negrito**"), NOW);

    expect(createNote).toHaveBeenCalledTimes(2);
    expect(createNote.mock.calls[0][0]).toMatchObject({ title: "captura_rápida", parentId: null });
    expect(createNote.mock.calls[1][0]).toMatchObject({
      title: "2026-12-31 13:07",
      type: "text",
      parentId: "quick-folder",
    });
    expect(createNote.mock.calls[1][0].document.content[0]).toMatchObject({
      type: "paragraph",
      content: [{ type: "text", text: "Texto capturado" }],
    });
    expect(result).toMatchObject({ parentId: "quick-folder", note: { id: "captured-note" } });
  });

  it("reutiliza a pasta existente e insere uma imagem copiada no corpo da nota", async () => {
    const folder: TreeItem = {
      branchId: "quick-branch", noteId: "quick-folder", title: "captura_rápida",
      type: "text", updatedAt: UPDATED_AT, hasChildren: false, hasAttachments: false, isCloned: false,
    };
    const captured = makeNote("captured-note", "2026-12-31 13:07");
    const updated = { ...captured, document: { type: "doc" as const, content: [{ type: "paragraph" as const }] } };
    const attachment = { id: "image-1" } as Attachment;
    const createNote = vi.fn().mockResolvedValue(captured);
    const uploadInlineImage = vi.fn().mockResolvedValue(attachment);
    const updateNote = vi.fn().mockResolvedValue(updated);
    const imageBlob = new Blob(["png-data"], { type: "image/png" });
    const item = {
      types: ["image/png"],
      getType: async () => imageBlob,
    };
    const clipboard = {
      read: async () => [item],
      readText: async () => "",
    } as unknown as Clipboard;
    const client = {
      tree: vi.fn().mockResolvedValue([folder]),
      createNote,
      uploadInlineImage,
      updateNote,
    };

    const result = await captureClipboardNote(client, clipboard, NOW);

    expect(createNote).toHaveBeenCalledTimes(1);
    expect(createNote.mock.calls[0][0].parentId).toBe("quick-folder");
    expect(uploadInlineImage).toHaveBeenCalledTimes(1);
    expect(uploadInlineImage.mock.calls[0][0]).toBe("captured-note");
    expect(uploadInlineImage.mock.calls[0][1].name).toBe("captura-20261231-1307.png");
    expect(updateNote.mock.calls[0][1].document.content.at(-1)).toMatchObject({
      type: "paragraph",
      content: [{ type: "image", attrs: { attachmentId: "image-1" } }],
    });
    expect(result.note.id).toBe("captured-note");
  });

  it("não cria pasta ou nota quando a área de transferência está vazia", async () => {
    const client = {
      tree: vi.fn(),
      createNote: vi.fn(),
      uploadInlineImage: vi.fn(),
      updateNote: vi.fn(),
    };
    await expect(captureClipboardNote(client, textClipboard("  "), NOW))
      .rejects.toThrow("não contém texto nem imagem");
    expect(client.tree).not.toHaveBeenCalled();
    expect(client.createNote).not.toHaveBeenCalled();
  });
});
