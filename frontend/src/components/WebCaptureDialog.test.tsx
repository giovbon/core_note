import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import { api, type Note } from "../api";
import WebCaptureDialog from "./WebCaptureDialog";

vi.mock("webxtract", () => ({
  extract: vi.fn(async () => ({ title: "Artigo capturado", markdown: "# Conteúdo" })),
}));

const capturedNote: Note = {
  id: "captured-note",
  title: "Artigo capturado",
  type: "text",
  mime: "text/plain",
  content: "# Conteúdo",
  document: { type: "doc", content: [{ type: "paragraph" }] },
  documentVersion: 1,
  createdAt: "2026-12-28T12:00:00Z",
  updatedAt: "2026-12-28T12:00:00Z",
};

describe("WebCaptureDialog", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(api, "tree").mockResolvedValue([]);
    vi.spyOn(api, "createNote").mockResolvedValue(capturedNote);
    vi.stubGlobal("fetch", vi.fn(async () => ({
      ok: true,
      json: async () => ({ html: "<html></html>", url: "https://exemplo.com/artigo" }),
    })));
    if (typeof HTMLDialogElement !== "undefined") {
      HTMLDialogElement.prototype.showModal = vi.fn();
    }
  });

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("fecha o modal automaticamente quando a captura é bem-sucedida", async () => {
    const onClose = vi.fn();
    const onCaptured = vi.fn(() => new Promise<void>(() => {}));
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => <WebCaptureDialog onClose={onClose} onCaptured={onCaptured} />,
      container,
    );

    const input = container.querySelector<HTMLInputElement>("#capture-url")!;
    input.value = "https://exemplo.com/artigo";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    const form = input.closest("form")!;
    form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));

    await vi.waitFor(() => expect(onCaptured).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });
});
