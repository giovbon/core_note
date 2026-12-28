import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import SettingsDialog from "./SettingsDialog";
import { api, type AppSettings } from "../api";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      settings: vi.fn(),
      updateSettings: vi.fn(),
    },
  };
});

const defaults: AppSettings = {
  maxAttachmentMiB: 16,
  maxRelatedNotes: 6,
  unloadSemanticWorkerWhenIdle: true,
  searchTextWeight: 60,
  searchSemanticWeight: 40,
};

describe("SettingsDialog", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  beforeEach(() => {
    vi.clearAllMocks();
    HTMLDialogElement.prototype.showModal = vi.fn();
    vi.mocked(api.settings).mockResolvedValue(defaults);
    vi.mocked(api.updateSettings).mockImplementation(async (settings) => settings);
  });

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  async function renderDialog(onClose = vi.fn(), onRelatedNotesLimitChange?: () => void) {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => <SettingsDialog onClose={onClose} onRelatedNotesLimitChange={onRelatedNotesLimitChange} />, container);
    await vi.waitFor(() => {
      expect(vi.mocked(api.settings)).toHaveBeenCalled();
    });
    await vi.waitFor(() => {
      expect(container!.querySelector<HTMLInputElement>("#attachment-limit")?.disabled).toBe(false);
    });
    return container;
  }

  async function openSemanticsTab(root: HTMLElement) {
    const tab = Array.from(root.querySelectorAll<HTMLButtonElement>(".settings-tab"))
      .find(button => button.textContent === "Semântica");
    expect(tab).toBeTruthy();
    tab!.click();
    await vi.waitFor(() => {
      expect(root.querySelector("#unload-semantic-worker")).not.toBeNull();
    });
  }

  it("mantém o descarregamento por ociosidade ativo por padrão e permite desativar", async () => {
    const root = await renderDialog();
    await openSemanticsTab(root);

    const checkbox = root.querySelector<HTMLInputElement>("#unload-semantic-worker");
    expect(checkbox).not.toBeNull();
    expect(checkbox!.checked).toBe(true);

    checkbox!.checked = false;
    checkbox!.dispatchEvent(new Event("change", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({
        maxAttachmentMiB: 16,
        maxRelatedNotes: 6,
        unloadSemanticWorkerWhenIdle: false,
        searchTextWeight: 60,
        searchSemanticWeight: 40,
      });
    });
  });

  it("preserva a preferência ao alterar o limite de anexos", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      maxAttachmentMiB: 16,
      maxRelatedNotes: 6,
      unloadSemanticWorkerWhenIdle: false,
      searchTextWeight: 60,
      searchSemanticWeight: 40,
    });
    const root = await renderDialog();
    const input = root.querySelector<HTMLInputElement>("#attachment-limit")!;
    expect(input.value).toBe("16");

    input.value = "8";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({
        maxAttachmentMiB: 8,
        maxRelatedNotes: 6,
        unloadSemanticWorkerWhenIdle: false,
        searchTextWeight: 60,
        searchSemanticWeight: 40,
      });
    });
  });

  it("salva o limite de notas relacionadas e atualiza a recomendação aberta", async () => {
    const changed = vi.fn();
    const root = await renderDialog(vi.fn(), changed);
    await openSemanticsTab(root);
    const select = root.querySelector<HTMLSelectElement>("#related-notes-limit")!;
    select.value = "12";
    select.dispatchEvent(new Event("change", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({
        maxAttachmentMiB: 16,
        maxRelatedNotes: 12,
        unloadSemanticWorkerWhenIdle: true,
        searchTextWeight: 60,
        searchSemanticWeight: 40,
      });
      expect(changed).toHaveBeenCalled();
    });
  });

  it("carrega o estado salvo no modal", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      maxAttachmentMiB: 16,
      maxRelatedNotes: 6,
      unloadSemanticWorkerWhenIdle: false,
      searchTextWeight: 60,
      searchSemanticWeight: 40,
    });
    const root = await renderDialog();
    await openSemanticsTab(root);
    expect(root.querySelector<HTMLInputElement>("#unload-semantic-worker")!.checked).toBe(false);
  });
});
