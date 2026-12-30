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
  relatedMinScorePercent: 70,
  relatedScoreFloorPercent: 30,
  hybridSearchSemanticFloorPercent: 20,
  unloadSemanticWorkerWhenIdle: true,
  searchTextWeight: 60,
  searchSemanticWeight: 40,
  textNoteFontSize: 16,
  taskMarkers: ["TODO"],
      limboRetentionDays: 7,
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

  async function renderDialog(
    onClose = vi.fn(),
    onRelatedNotesSettingsChange?: () => void,
    onTextNoteFontSizeChange?: (size: number) => void,
  ) {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <SettingsDialog
          onClose={onClose}
          onRelatedNotesSettingsChange={onRelatedNotesSettingsChange}
          onTextNoteFontSizeChange={onTextNoteFontSizeChange}
        />
      ),
      container,
    );
    await vi.waitFor(() => {
      expect(vi.mocked(api.settings)).toHaveBeenCalled();
    });
    await vi.waitFor(() => {
      expect(container!.querySelector<HTMLButtonElement>('button[aria-label="Aumentar tamanho da fonte"]')?.disabled).toBe(false);
    });
    return container;
  }

  async function openTab(root: HTMLElement, label: string, expectedSelector: string) {
    const tab = Array.from(root.querySelectorAll<HTMLButtonElement>(".settings-tab"))
      .find(button => button.textContent === label);
    expect(tab).toBeTruthy();
    tab!.click();
    await vi.waitFor(() => {
      expect(root.querySelector(expectedSelector)).not.toBeNull();
    });
  }

  async function openSemanticsTab(root: HTMLElement) {
    await openTab(root, "Semântica", "#unload-semantic-worker");
  }

  async function openAttachmentsTab(root: HTMLElement) {
    await openTab(root, "Anexos", "#attachment-limit");
  }

  it("aumenta e diminui o tamanho do texto das notas e aplica a prévia", async () => {
    const changed = vi.fn();
    const root = await renderDialog(vi.fn(), undefined, changed);
    expect(changed).toHaveBeenCalledWith(16);
    const output = root.querySelector<HTMLElement>("#text-note-font-size-value")!;
    const increase = root.querySelector<HTMLButtonElement>('button[aria-label="Aumentar tamanho da fonte"]')!;
    const decrease = root.querySelector<HTMLButtonElement>('button[aria-label="Diminuir tamanho da fonte"]')!;

    increase.click();
    await vi.waitFor(() => {
      expect(output.textContent).toContain("17 px");
      expect(changed).toHaveBeenLastCalledWith(17);
      expect(api.updateSettings).toHaveBeenCalledWith({ ...defaults, textNoteFontSize: 17 });
    });
    expect(root.querySelector<HTMLElement>(".text-size-preview")!.style.fontSize).toBe("17px");

    decrease.click();
    await vi.waitFor(() => {
      expect(output.textContent).toContain("16 px");
      expect(changed).toHaveBeenLastCalledWith(16);
      expect(api.updateSettings).toHaveBeenLastCalledWith({ ...defaults, textNoteFontSize: 16 });
    });
  });

  it("limita o tamanho do texto ao mínimo e ao máximo permitidos", async () => {
    vi.mocked(api.settings).mockResolvedValue({ ...defaults, textNoteFontSize: 12 });
    const root = await renderDialog();
    const decrease = root.querySelector<HTMLButtonElement>('button[aria-label="Diminuir tamanho da fonte"]')!;
    expect(decrease.disabled).toBe(true);
    expect(root.querySelector<HTMLButtonElement>('button[aria-label="Aumentar tamanho da fonte"]')!.disabled).toBe(false);
  });

  it("persists the shared similarity threshold for related notes and capture suggestions", async () => {
    const changed = vi.fn();
    const root = await renderDialog(vi.fn(), changed);
    await openSemanticsTab(root);

    const slider = root.querySelector<HTMLInputElement>("#related-min-score-percent");
    expect(slider).not.toBeNull();
    expect(slider!.value).toBe("70");
    expect(root.querySelector("label[for='related-min-score-percent']")?.textContent).toContain("70%");

    slider!.value = "90";
    slider!.dispatchEvent(new Event("change", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({
        ...defaults,
        relatedMinScorePercent: 90,
      });
      expect(changed).toHaveBeenCalled();
    });
  });

  it("persists the absolute similarity floor for recommendations and capture suggestions", async () => {
    const changed = vi.fn();
    const root = await renderDialog(vi.fn(), changed);
    await openSemanticsTab(root);

    const slider = root.querySelector<HTMLInputElement>("#related-score-floor-percent");
    expect(slider).not.toBeNull();
    expect(slider!.value).toBe("30");
    expect(root.querySelector("label[for='related-score-floor-percent']")?.textContent).toContain("30%");

    slider!.value = "50";
    slider!.dispatchEvent(new Event("change", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({
        ...defaults,
        relatedScoreFloorPercent: 50,
      });
      expect(changed).toHaveBeenCalled();
    });
  });

  it("persists the independent hybrid semantic search floor", async () => {
    const root = await renderDialog();
    await openSemanticsTab(root);

    const slider = root.querySelector<HTMLInputElement>("#hybrid-search-semantic-floor-percent");
    expect(slider).not.toBeNull();
    expect(slider!.value).toBe("20");
    expect(root.querySelector("label[for='hybrid-search-semantic-floor-percent']")?.textContent).toContain("20%");

    slider!.value = "35";
    slider!.dispatchEvent(new Event("change", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({
        ...defaults,
        hybridSearchSemanticFloorPercent: 35,
      });
    });
  });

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
        relatedMinScorePercent: 70,
        relatedScoreFloorPercent: 30,
        hybridSearchSemanticFloorPercent: 20,
        unloadSemanticWorkerWhenIdle: false,
        searchTextWeight: 60,
        searchSemanticWeight: 40,
        textNoteFontSize: 16,
        taskMarkers: ["TODO"],
      limboRetentionDays: 7,
      });
    });
  });

  it("preserva a preferência de fonte ao alterar o limite de anexos", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      maxAttachmentMiB: 16,
      maxRelatedNotes: 6,
      relatedMinScorePercent: 70,
      relatedScoreFloorPercent: 30,
      hybridSearchSemanticFloorPercent: 20,
      unloadSemanticWorkerWhenIdle: false,
      searchTextWeight: 60,
      searchSemanticWeight: 40,
      textNoteFontSize: 20,
      taskMarkers: ["TODO"],
      limboRetentionDays: 7,
    });
    const root = await renderDialog();
    await vi.waitFor(() => {
      expect(root.querySelector<HTMLElement>("#text-note-font-size-value")?.textContent).toContain("20 px");
    });
    await openAttachmentsTab(root);
    const input = root.querySelector<HTMLInputElement>("#attachment-limit")!;
    expect(input.value).toBe("16");

    input.value = "8";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({
        maxAttachmentMiB: 8,
        maxRelatedNotes: 6,
        relatedMinScorePercent: 70,
        relatedScoreFloorPercent: 30,
        hybridSearchSemanticFloorPercent: 20,
        unloadSemanticWorkerWhenIdle: false,
        searchTextWeight: 60,
        searchSemanticWeight: 40,
        textNoteFontSize: 20,
        taskMarkers: ["TODO"],
      limboRetentionDays: 7,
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
        relatedMinScorePercent: 70,
        relatedScoreFloorPercent: 30,
        hybridSearchSemanticFloorPercent: 20,
        unloadSemanticWorkerWhenIdle: true,
        searchTextWeight: 60,
        searchSemanticWeight: 40,
        textNoteFontSize: 16,
        taskMarkers: ["TODO"],
      limboRetentionDays: 7,
      });
      expect(changed).toHaveBeenCalled();
    });
  });

  it("cadastra e remove palavras de marcação de tarefas", async () => {
    const root = await renderDialog();
    await openTab(root, "Tarefas", "#task-marker-input");
    const input = root.querySelector<HTMLInputElement>("#task-marker-input")!;
    input.value = "fixme:";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    const addButton = root.querySelector<HTMLButtonElement>(".task-marker-form button")!;
    await vi.waitFor(() => expect(addButton.disabled).toBe(false));
    addButton.click();

    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({ ...defaults, taskMarkers: ["TODO", "FIXME"] });
    });
    await vi.waitFor(() => {
      expect(root.querySelector(".task-marker-list")?.textContent).toContain("FIXME:");
    });

    root.querySelector<HTMLButtonElement>('button[aria-label="Remover marcador TODO"]')!.click();
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenLastCalledWith({ ...defaults, taskMarkers: ["FIXME"] });
    });
  });

  it("configura o tempo de retenção do Limbo com padrão de 7 dias", async () => {
    const root = await renderDialog();
    await openTab(root, "Limbo", "#limbo-retention-days");
    const input = root.querySelector<HTMLInputElement>("#limbo-retention-days")!;
    expect(input.value).toBe("7");
    input.value = "14";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await vi.waitFor(() => {
      expect(api.updateSettings).toHaveBeenCalledWith({ ...defaults, limboRetentionDays: 14 });
    });
  });

  it("carrega o estado salvo no modal", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      maxAttachmentMiB: 16,
      maxRelatedNotes: 6,
      relatedMinScorePercent: 70,
      relatedScoreFloorPercent: 30,
      hybridSearchSemanticFloorPercent: 20,
      unloadSemanticWorkerWhenIdle: false,
      searchTextWeight: 60,
      searchSemanticWeight: 40,
      textNoteFontSize: 18,
      taskMarkers: ["TODO"],
      limboRetentionDays: 7,
    });
    const root = await renderDialog();
    expect(root.querySelector<HTMLElement>("#text-note-font-size-value")!.textContent).toContain("18 px");
    await openSemanticsTab(root);
    expect(root.querySelector<HTMLInputElement>("#unload-semantic-worker")!.checked).toBe(false);
  });
});
