import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import { extract } from "webxtract";
import { api, type Attribute, type Note } from "../api";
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

function createdAttribute(noteId: string, name: string, value = ""): Attribute {
  return {
    id: "attribute-1",
    noteId,
    name,
    value,
    isInheritable: false,
    position: 0,
    createdAt: capturedNote.createdAt,
    updatedAt: capturedNote.updatedAt,
  };
}

async function submitUrl(container: HTMLDivElement, value = "https://exemplo.com/artigo") {
  const input = container.querySelector<HTMLInputElement>("#capture-url")!;
  input.value = value;
  input.dispatchEvent(new Event("input", { bubbles: true }));
  const form = input.closest("form")!;
  form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
}

async function waitForReview(container: HTMLDivElement) {
  await vi.waitFor(() => expect(container.querySelector("form.capture-review")).not.toBeNull());
}

function submitReview(container: HTMLDivElement) {
  const form = container.querySelector("form.capture-review")!;
  form.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
}

describe("WebCaptureDialog", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  beforeEach(() => {
    vi.restoreAllMocks();
    vi.mocked(extract).mockClear();
    vi.spyOn(api, "tree").mockResolvedValue([]);
    vi.spyOn(api, "createNote").mockResolvedValue(capturedNote);
    vi.spyOn(api, "captureSuggestions").mockResolvedValue({
      status: "ready",
      destinations: [],
      suggestedTags: [],
    });
    vi.spyOn(api, "createAttribute").mockImplementation(async (noteId, input) =>
      createdAttribute(noteId, input.name, input.value),
    );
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

  it("mostra revisão e salva na raiz quando não há destinos sugeridos", async () => {
    const onClose = vi.fn();
    const onCaptured = vi.fn(() => new Promise<void>(() => {}));
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => <WebCaptureDialog onClose={onClose} onCaptured={onCaptured} />,
      container,
    );

    await submitUrl(container);
    await waitForReview(container);
    expect(container.textContent).toContain("Artigo capturado");
    expect(container.textContent).toContain("Raiz");
    expect(container.textContent).not.toContain("jornal/");
    expect(extract).toHaveBeenCalledWith("<html></html>", {
      url: "https://exemplo.com/artigo",
      formats: ["markdown"],
      frontmatter: false,
    });
    expect(api.captureSuggestions).toHaveBeenCalledWith({
      title: "Artigo capturado",
      document: expect.objectContaining({ type: "doc" }),
    });
    expect(JSON.stringify(vi.mocked(api.captureSuggestions).mock.calls[0][0].document)).not.toContain("captured_at");
    expect(JSON.stringify(vi.mocked(api.captureSuggestions).mock.calls[0][0].document)).toContain("https://exemplo.com/artigo");

    submitReview(container);

    await vi.waitFor(() => expect(onCaptured).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    const createNote = vi.mocked(api.createNote);
    expect(createNote).toHaveBeenCalledTimes(1);
    expect(createNote.mock.calls[0][0]).toMatchObject({ title: "Artigo capturado", parentId: null });
    expect(JSON.stringify(createNote.mock.calls[0][0].document)).toContain("Fonte: ");
    expect(JSON.stringify(createNote.mock.calls[0][0].document)).toContain("https://exemplo.com/artigo");
  });

  it("permite escolher uma pasta sugerida e aplicar tags", async () => {
    vi.mocked(api.captureSuggestions).mockResolvedValue({
      status: "ready",
      destinations: [
        { noteId: "go-folder", title: "Go", path: ["Estudos", "Go"], noteCount: 2, score: 1.5 },
      ],
      suggestedTags: [
        { name: "golang", value: "", noteCount: 2 },
        { name: "backend", value: "go", noteCount: 1 },
      ],
    });
    const onClose = vi.fn();
    const onCaptured = vi.fn(() => new Promise<void>(() => {}));
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => <WebCaptureDialog onClose={onClose} onCaptured={onCaptured} />,
      container,
    );

    await submitUrl(container);
    await waitForReview(container);
    expect(container.textContent).toContain("2 notas parecidas");

    const radios = container.querySelectorAll<HTMLInputElement>('input[name="capture-destination"]');
    expect(radios.length).toBe(2);
    radios[1].click();
    const tagButtons = [...container.querySelectorAll<HTMLButtonElement>(".capture-tag")];
    tagButtons.find(button => button.textContent?.includes("golang"))!.click();
    await vi.waitFor(() => {
      const button = [...container!.querySelectorAll<HTMLButtonElement>(".capture-tag")]
        .find(item => item.textContent?.includes("golang"));
      expect(button?.getAttribute("aria-pressed")).toBe("true");
    });

    submitReview(container);

    await vi.waitFor(() => expect(onCaptured).toHaveBeenCalledTimes(1));
    expect(api.tree).not.toHaveBeenCalled();
    expect(api.createNote).toHaveBeenCalledTimes(1);
    expect(vi.mocked(api.createNote).mock.calls[0][0].parentId).toBe("go-folder");
    expect(vi.mocked(api.createNote).mock.calls[0][0].tags).toEqual(["golang"]);
    expect(api.createAttribute).not.toHaveBeenCalled();
  });

  it("salva na raiz quando as sugestões estão indisponíveis", async () => {
    vi.mocked(api.captureSuggestions).mockRejectedValue(new Error("worker off"));
    const onClose = vi.fn();
    const onCaptured = vi.fn(() => new Promise<void>(() => {}));
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => <WebCaptureDialog onClose={onClose} onCaptured={onCaptured} />,
      container,
    );

    await submitUrl(container);
    await waitForReview(container);
    expect(container.textContent).toContain("Raiz");
    expect(container.textContent).not.toContain("jornal/");

    submitReview(container);

    await vi.waitFor(() => expect(onCaptured).toHaveBeenCalledTimes(1));
    expect(api.createNote).toHaveBeenCalledTimes(1);
    expect(vi.mocked(api.createNote).mock.calls[0][0].parentId).toBeNull();
  });
});
