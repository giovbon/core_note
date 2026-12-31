import { markdownDocument } from "./markdownDocument";
import type { api } from "./api";

const QUICK_CAPTURE_FOLDER = "captura_rápida";
const IMAGE_EXTENSIONS: Record<string, string> = {
  "image/png": "png",
  "image/jpeg": "jpg",
  "image/webp": "webp",
  "image/gif": "gif",
};

type QuickCaptureClient = Pick<typeof api, "tree" | "createNote" | "uploadInlineImage" | "updateNote">;

export interface QuickCaptureResult {
  note: Awaited<ReturnType<typeof api.createNote>>;
  parentId: string;
}

interface ClipboardPayload {
  text: string;
  image: Blob | null;
}

function pad(value: number): string {
  return String(value).padStart(2, "0");
}

export function formatQuickCaptureTitle(date: Date): string {
  return date.getFullYear() + "-" + pad(date.getMonth() + 1) + "-" + pad(date.getDate())
    + " " + pad(date.getHours()) + ":" + pad(date.getMinutes());
}

function formatQuickCaptureFileStamp(date: Date): string {
  return date.getFullYear() + pad(date.getMonth() + 1) + pad(date.getDate())
    + "-" + pad(date.getHours()) + pad(date.getMinutes());
}

async function readClipboardPayload(clipboard?: Clipboard): Promise<ClipboardPayload> {
  if (!clipboard) {
    throw new Error("O navegador não disponibilizou acesso à área de transferência.");
  }

  let text = "";
  let image: Blob | null = null;
  let items: ClipboardItems | null = null;

  if (typeof clipboard.read === "function") {
    try {
      items = await clipboard.read();
    } catch {
      // Tenta a leitura de texto abaixo; alguns navegadores não liberam read().
    }
  }

  for (const item of items ?? []) {
    for (const type of item.types) {
      if (type === "text/plain" && !text) {
        try {
          text = await (await item.getType(type)).text();
        } catch {
          // Um formato indisponível não deve impedir a leitura dos demais.
        }
      } else if (!image && Object.hasOwn(IMAGE_EXTENSIONS, type)) {
        try {
          image = await item.getType(type);
        } catch {
          // Continua procurando outro formato de imagem suportado.
        }
      }
    }
  }

  if (!text.trim() && typeof clipboard.readText === "function") {
    try {
      text = await clipboard.readText();
    } catch (error) {
      if (!image) {
        throw new Error("Não foi possível ler a área de transferência. Verifique a permissão do navegador e use HTTPS ou localhost.");
      }
    }
  }

  if (!text.trim() && !image) {
    throw new Error("A área de transferência não contém texto nem imagem compatível.");
  }

  return { text, image };
}

export async function captureClipboardNote(
  client: QuickCaptureClient,
  clipboard: Clipboard | undefined = typeof navigator === "undefined" ? undefined : navigator.clipboard,
  now = new Date(),
): Promise<QuickCaptureResult> {
  const payload = await readClipboardPayload(clipboard);
  const folderKey = QUICK_CAPTURE_FOLDER.normalize("NFKC").toLocaleLowerCase("pt-BR");
  const rootItems = await client.tree();
  const existingFolder = rootItems.find((item) =>
    item.type === "text" && item.title.trim().normalize("NFKC").toLocaleLowerCase("pt-BR") === folderKey
  );

  let parentId = existingFolder?.noteId;
  if (!parentId) {
    const folder = await client.createNote({
      title: QUICK_CAPTURE_FOLDER,
      type: "text",
      parentId: null,
      document: { type: "doc", content: [{ type: "paragraph" }] },
    });
    parentId = folder.id;
  }

  const title = formatQuickCaptureTitle(now);
  const textContent = payload.text.trim()
    ? markdownDocument(payload.text, "https://clipboard.invalid/").content
    : [];
  const note = await client.createNote({
    title,
    type: "text",
    parentId,
    document: {
      type: "doc",
      content: textContent.length ? textContent : [{ type: "paragraph" }],
    },
  });

  if (payload.image) {
    const extension = IMAGE_EXTENSIONS[payload.image.type] ?? "png";
    const fileName = "captura-" + formatQuickCaptureFileStamp(now) + "." + extension;
    const file = new File([payload.image], fileName, { type: payload.image.type || "image/png" });
    const attachment = await client.uploadInlineImage(note.id, file);
    const content = textContent.length ? [...textContent] : [];
    content.push({
      type: "paragraph",
      content: [{ type: "image", attrs: { attachmentId: attachment.id, alt: "Imagem copiada" } }],
    });
    const updated = await client.updateNote(note.id, {
      title,
      expectedUpdatedAt: note.updatedAt,
      document: { type: "doc", content },
    });
    return { note: updated, parentId };
  }

  return { note, parentId };
}
