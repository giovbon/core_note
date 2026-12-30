import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import { api } from "../api";
import OrganizeNoteDialog, { type OrganizeTarget } from "./OrganizeNoteDialog";

const target: OrganizeTarget = {
  branchId: "branch-note",
  noteId: "note-a",
  title: "Nota sobre concorrência",
  parentId: "old-folder",
};

describe("OrganizeNoteDialog", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(api, "organizeSuggestions").mockResolvedValue({
      status: "ready",
      destinations: [
        { noteId: "go-folder", title: "Go", path: ["Estudos", "Go"], noteCount: 2, score: 1.4 },
      ],
      suggestedTags: [],
    });
    if (typeof HTMLDialogElement !== "undefined") {
      HTMLDialogElement.prototype.showModal = vi.fn();
    }
    container = document.createElement("div");
    document.body.appendChild(container);
  });

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
    vi.restoreAllMocks();
  });

  it("apresenta os destinos e só move depois da escolha explícita", async () => {
    const onMove = vi.fn(async () => {});
    const onClose = vi.fn();
    dispose = render(() => (
      <OrganizeNoteDialog target={target} onMove={onMove} onClose={onClose} />
    ), container!);

    await vi.waitFor(() => expect(container!.textContent).toContain("Go"));
    expect(container!.querySelector(".web-capture-dialog")).not.toBeNull();
    expect(container!.textContent).toContain("2 notas semelhantes");
    expect(onMove).not.toHaveBeenCalled();

    container!.querySelector<HTMLInputElement>('input[name="organize-destination"][value="go-folder"]')?.click()
      ?? container!.querySelectorAll<HTMLInputElement>('input[name="organize-destination"]')[1].click();
    container!.querySelector<HTMLButtonElement>("button.ds-button-primary")?.click()
      ?? [...container!.querySelectorAll<HTMLButtonElement>("button")].find(button => button.textContent?.includes("Mover nota"))?.click();

    await vi.waitFor(() => expect(onMove).toHaveBeenCalledWith("branch-note", "go-folder"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("explica quando a nota ainda não tem conteúdo para comparar", async () => {
    vi.mocked(api.organizeSuggestions).mockResolvedValue({
      status: "empty", destinations: [], suggestedTags: [],
    });
    dispose = render(() => (
      <OrganizeNoteDialog target={target} onMove={vi.fn(async () => {})} onClose={vi.fn()} />
    ), container!);

    await vi.waitFor(() => expect(container!.textContent).toContain("Esta nota ainda não tem conteúdo para comparar"));
    expect(container!.textContent).toContain("título sozinho não é suficiente");
    expect([...container!.querySelectorAll("button")].some(button => button.textContent?.includes("Mover nota"))).toBe(false);
  });

  it("oferece nova tentativa apenas quando o modelo está indisponível", async () => {
    vi.mocked(api.organizeSuggestions).mockResolvedValue({
      status: "unavailable", destinations: [], suggestedTags: [],
    });
    dispose = render(() => (
      <OrganizeNoteDialog target={target} onMove={vi.fn(async () => {})} onClose={vi.fn()} />
    ), container!);

    await vi.waitFor(() => expect(container!.textContent).toContain("Modelo semântico indisponível"));
    expect([...container!.querySelectorAll("button")].some(button => button.textContent?.includes("Tentar novamente"))).toBe(true);
  });
});
