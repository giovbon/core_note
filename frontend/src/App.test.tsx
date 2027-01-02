import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import App from "./App";
import { APIError, api, type Attachment, type Attribute, type InheritedAttribute, type Note, type SearchResult, type TreeItem } from "./api";

// Excalidraw é pesado e importa módulos ESM sem extensão que o Node do Vitest
// não resolve; nos testes de fluxo da nota o editor de desenho não é exercitado.
vi.mock("./components/DrawingEditor", () => ({ default: () => null }));
vi.mock("./components/EpubPreview", () => ({ default: () => <div class="epub-reader-test" /> }));

vi.mock("./api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      treePage: vi.fn(),
      note: vi.fn(),
      updateNote: vi.fn(),
      attributes: vi.fn(),
      inheritedAttributes: vi.fn(),
      backlinks: vi.fn(),
      links: vi.fn(),
      attachmentsAt: vi.fn(),
      deleteNote: vi.fn(),
      restoreNote: vi.fn(),
      limboPage: vi.fn(),
      createNote: vi.fn(),
      uploadAttachment: vi.fn(),
      deleteAttachment: vi.fn(),
      moveAttachment: vi.fn(),
      renameAttachment: vi.fn(),
      updateBranch: vi.fn(),
      createBranch: vi.fn(),
      deleteBranch: vi.fn(),
      createAttribute: vi.fn(),
      updateAttribute: vi.fn(),
      deleteAttribute: vi.fn(),
      search: vi.fn(),
      hybridSearch: vi.fn(),
      tasks: vi.fn(),
      suggestNotes: vi.fn(),
      noteRecommendations: vi.fn(),
      uploadInlineImage: vi.fn(),
      settings: vi.fn(),
      updateSettings: vi.fn(),
    },
  };
});

const UPDATED_AT = "2026-12-24T12:00:00Z";

const noteA: Note = {
  id: "note-a",
  title: "Alpha",
  type: "text",
  mime: "text/plain",
  content: "conteúdo alpha",
  document: { type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "conteúdo alpha" }] }] },
  documentVersion: 1,
  createdAt: UPDATED_AT,
  updatedAt: UPDATED_AT,
};

const noteB: Note = {
  id: "note-b",
  title: "Beta",
  type: "text",
  mime: "text/plain",
  content: "conteúdo beta",
  document: { type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "conteúdo beta" }] }] },
  documentVersion: 1,
  createdAt: UPDATED_AT,
  updatedAt: UPDATED_AT,
};

const rootItems: TreeItem[] = [
  { branchId: "branch-a", noteId: "note-a", title: "Alpha", type: "text", updatedAt: UPDATED_AT, hasChildren: true, hasAttachments: false, isCloned: false },
  { branchId: "branch-b", noteId: "note-b", title: "Beta", type: "text", updatedAt: UPDATED_AT, hasChildren: false, hasAttachments: false, isCloned: true },
];

const childItem: TreeItem = {
  branchId: "branch-child",
  noteId: "note-child",
  title: "Filha",
  type: "text",
  updatedAt: UPDATED_AT,
  hasChildren: false,
  hasAttachments: false,
  isCloned: false,
  preview: "prévia da filha",
};

let serverNotes: Record<string, Note>;

function setupDefaults() {
  serverNotes = { "note-a": noteA, "note-b": noteB };

  vi.mocked(api.treePage).mockImplementation(async (parentId, _limit = 200, offset = 0, preview = false) => {
    if (!parentId) return { items: rootItems, total: rootItems.length, hasMore: false };
    if (parentId === "note-a" && preview) {
      return { items: offset > 0 ? [] : [childItem], total: offset > 0 ? 0 : 1, hasMore: false };
    }
    return { items: [], total: 0, hasMore: false };
  });
  vi.mocked(api.note).mockImplementation(async (id) => serverNotes[id] ?? noteB);
  vi.mocked(api.updateNote).mockImplementation(async (id, input) => {
    const current = serverNotes[id] ?? noteA;
    const saved: Note = {
      ...current,
      title: input.title,
      content: "content" in input && typeof input.content === "string" ? input.content : current.content,
      document: "document" in input && input.document ? input.document : current.document,
      updatedAt: "2026-12-24T12:05:00Z",
    };
    serverNotes[id] = saved;
    return saved;
  });
  vi.mocked(api.attributes).mockResolvedValue([] as Attribute[]);
  vi.mocked(api.inheritedAttributes).mockResolvedValue([] as InheritedAttribute[]);
  vi.mocked(api.backlinks).mockResolvedValue([] as SearchResult[]);
  vi.mocked(api.links).mockResolvedValue([] as SearchResult[]);
  vi.mocked(api.tasks).mockResolvedValue([]);
  vi.mocked(api.noteRecommendations).mockResolvedValue({ status: "unavailable", relatedNotes: [], suggestedTags: [], indexedNotes: 0 });
  vi.mocked(api.attachmentsAt).mockResolvedValue([] as Attachment[]);
  vi.mocked(api.limboPage).mockResolvedValue({ items: [], total: 0, hasMore: false });
  vi.mocked(api.settings).mockResolvedValue({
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
  });
  vi.mocked(api.updateSettings).mockImplementation(async (settings) => settings);
}

function changeInput(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

describe("App", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  beforeEach(() => {
    vi.clearAllMocks();
    setupDefaults();
    window.localStorage.clear();
    window.requestAnimationFrame = ((callback: FrameRequestCallback) => {
      callback(0);
      return 1;
    }) as typeof window.requestAnimationFrame;
    vi.spyOn(window, "confirm").mockReturnValue(true);
    if (typeof HTMLDialogElement !== "undefined") {
      HTMLDialogElement.prototype.showModal = vi.fn();
    }
  });

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
    vi.restoreAllMocks();
  });

  async function renderApp() {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => <App />, container);
    await vi.waitFor(() => {
      expect(container!.querySelector(".tree-row")).not.toBeNull();
    });
    return container;
  }

  async function openNote(root: HTMLElement, title: string) {
    const label = Array.from(root.querySelectorAll<HTMLButtonElement>(".tree-label")).find(
      (button) => button.querySelector(".tree-title")?.textContent === title,
    );
    expect(label).toBeTruthy();
    label!.click();
    await vi.waitFor(() => {
      expect(root.querySelector<HTMLInputElement>(".title-input")?.value).toBe(title);
    });
  }

  it("abre uma nota e mostra suas notas filhas e anexos", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");

    await vi.waitFor(() => {
      expect(root.querySelector(".child-notes .child-note-title")?.textContent).toBe("Filha");
    });
    expect(root.querySelector(".child-notes")?.textContent).toContain("Notas filhas");
    expect(root.querySelector(".child-notes .child-notes-items")?.classList.contains("child-view-list")).toBe(true);
    expect(root.querySelector(".child-notes .child-note-icon")).not.toBeNull();
  });

  it("aplica o tamanho de fonte configurado para as notas de texto", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      maxAttachmentMiB: 16,
      maxRelatedNotes: 6,
      relatedMinScorePercent: 70,
      relatedScoreFloorPercent: 30,
      hybridSearchSemanticFloorPercent: 20,
      unloadSemanticWorkerWhenIdle: true,
      searchTextWeight: 60,
      searchSemanticWeight: 40,
      textNoteFontSize: 22,
      taskMarkers: ["TODO"],
      limboRetentionDays: 7,
    });
    const root = await renderApp();
    await vi.waitFor(() => {
      expect(root.querySelector<HTMLElement>(".app-shell")?.style.getPropertyValue("--text-note-font-size")).toBe("22px");
    });
  });

  it("salvar o conteúdo não recarrega o painel de notas filhas", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");
    await vi.waitFor(() => {
      expect(root.querySelector(".child-notes .child-note-title")?.textContent).toBe("Filha");
    });

    const childPreviewCalls = vi.mocked(api.treePage).mock.calls.filter(([parentId, , , preview]) => parentId === "note-a" && preview === true).length;
    const attachmentCalls = vi.mocked(api.attachmentsAt).mock.calls.filter(([id]) => id === "note-a").length;
    expect(childPreviewCalls).toBe(1);
    expect(attachmentCalls).toBeGreaterThan(0);

    const titleInput = root.querySelector<HTMLInputElement>(".title-input")!;
    changeInput(titleInput, "Alpha editada");
    expect(root.textContent).not.toContain("Salvar agora");

    await vi.waitFor(() => {
      expect(api.updateNote).toHaveBeenCalledTimes(1);
      expect(root.querySelector(".save-indicator")?.textContent).toBe("Salvo");
    }, { timeout: 2000, interval: 50 });
    const [updatedId, payload] = vi.mocked(api.updateNote).mock.calls[0];
    expect(updatedId).toBe("note-a");
    expect(payload).toMatchObject({ title: "Alpha editada", expectedUpdatedAt: UPDATED_AT });

    expect(vi.mocked(api.treePage).mock.calls.filter(([parentId, , , preview]) => parentId === "note-a" && preview === true)).toHaveLength(childPreviewCalls);
    expect(vi.mocked(api.attachmentsAt).mock.calls.filter(([id]) => id === "note-a")).toHaveLength(attachmentCalls);
    expect(root.querySelector(".child-notes .child-note-title")?.textContent).toBe("Filha");
  });

  it("autossalva após o debounce de digitação", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");

    const titleInput = root.querySelector<HTMLInputElement>(".title-input")!;
    changeInput(titleInput, "Alpha autossalva");
    expect(api.updateNote).not.toHaveBeenCalled();

    await vi.waitFor(() => {
      expect(api.updateNote).toHaveBeenCalledTimes(1);
      expect(vi.mocked(api.updateNote).mock.calls[0][1]).toMatchObject({ title: "Alpha autossalva" });
    }, { timeout: 2000, interval: 50 });
    await vi.waitFor(() => {
      expect(api.backlinks).toHaveBeenCalledTimes(2);
      expect(api.links).toHaveBeenCalledTimes(2);
    }, { timeout: 2000, interval: 50 });
    expect(api.backlinks).toHaveBeenLastCalledWith("note-a");
    expect(api.links).toHaveBeenLastCalledWith("note-a");
  });

  it("grava alterações pendentes antes de abrir outra nota", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");

    const order: string[] = [];
    vi.mocked(api.updateNote).mockImplementation(async (id, input) => {
      order.push(`update:${id}`);
      return { ...serverNotes[id]!, title: input.title, updatedAt: "2026-12-24T12:05:00Z" };
    });
    const baseNote = vi.mocked(api.note).getMockImplementation()!;
    vi.mocked(api.note).mockImplementation(async (id) => {
      order.push(`note:${id}`);
      return baseNote(id);
    });

    const titleInput = root.querySelector<HTMLInputElement>(".title-input")!;
    changeInput(titleInput, "Alteração pendente");
    await vi.waitFor(() => {
      expect(root.querySelector(".save-indicator")?.textContent).toBe("Alterações pendentes…");
    });
    await openNote(root, "Beta");

    expect(order).toEqual(["update:note-a", "note:note-b"]);
    expect(vi.mocked(api.updateNote).mock.calls[0][1]).toMatchObject({ title: "Alteração pendente" });
  });

  it("trata conflito de versão e permite usar a versão remota", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");

    const remoteNote: Note = {
      ...noteA,
      title: "Alpha remota",
      content: "alterada em outra janela",
      document: { type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "alterada em outra janela" }] }] },
      updatedAt: "2026-12-24T13:00:00Z",
    };
    serverNotes["note-a"] = remoteNote;
    vi.mocked(api.updateNote).mockRejectedValueOnce(new APIError("A nota mudou em outra janela", 409, "conflict", "req-1"));

    const titleInput = root.querySelector<HTMLInputElement>(".title-input")!;
    changeInput(titleInput, "Minha versão local");
    await vi.waitFor(() => {
      expect(root.querySelector(".save-indicator")?.textContent).toBe("Conflito de edição");
    }, { timeout: 2000, interval: 50 });
    const remoteButton = Array.from(root.querySelectorAll<HTMLButtonElement>("button")).find((button) => button.textContent?.includes("Usar versão remota"));
    expect(remoteButton).toBeTruthy();
    remoteButton!.click();

    await vi.waitFor(() => {
      expect(root.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Alpha remota");
      expect(root.querySelector(".save-indicator")?.textContent).toBe("Salvo");
    });
    expect(api.updateNote).toHaveBeenCalledTimes(1);
  });

  it("trata conflito de versão e permite manter a versão local", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");

    const remoteNote: Note = {
      ...noteA,
      title: "Alpha remota",
      content: "alterada em outra janela",
      updatedAt: "2026-12-24T13:00:00Z",
    };
    serverNotes["note-a"] = remoteNote;
    vi.mocked(api.updateNote).mockRejectedValueOnce(new APIError("A nota mudou em outra janela", 409, "conflict", "req-1"));

    const titleInput = root.querySelector<HTMLInputElement>(".title-input")!;
    changeInput(titleInput, "Minha versão local");
    await vi.waitFor(() => {
      expect(root.querySelector(".save-indicator")?.textContent).toBe("Conflito de edição");
    }, { timeout: 2000, interval: 50 });
    const keepButton = Array.from(root.querySelectorAll<HTMLButtonElement>("button")).find((button) => button.textContent?.includes("Manter minha versão"));
    expect(keepButton).toBeTruthy();
    keepButton!.click();

    await vi.waitFor(() => {
      expect(api.updateNote).toHaveBeenCalledTimes(2);
      expect(root.querySelector(".save-indicator")?.textContent).toBe("Salvo");
    });
    expect(vi.mocked(api.updateNote).mock.calls[1][1]).toMatchObject({
      title: "Minha versão local",
      expectedUpdatedAt: "2026-12-24T13:00:00Z",
    });
  });

  it("move a nota e suas subnotas para o Limbo após confirmação", async () => {
    vi.mocked(api.deleteNote).mockResolvedValue(undefined);
    const root = await renderApp();
    expect(root.textContent).not.toContain("Lixeira");
    await openNote(root, "Alpha");

    const deleteButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".toolbar-actions button"))
      .find((button) => button.textContent?.trim() === "Excluir");
    expect(deleteButton).toBeTruthy();
    deleteButton!.click();

    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).not.toBeNull());
    const dialog = root.querySelector<HTMLElement>(".confirm-dialog")!;
    expect(dialog.textContent).toContain("Limbo");
    expect(dialog.textContent).toContain("subnotas");
    const confirmButton = Array.from(dialog.querySelectorAll<HTMLButtonElement>("button"))
      .find((button) => button.textContent?.trim() === "Mover para o Limbo");
    expect(confirmButton).toBeTruthy();
    confirmButton!.click();

    await vi.waitFor(() => expect(api.deleteNote).toHaveBeenCalledWith("note-a"));
    await vi.waitFor(() => {
      expect(root.querySelector(".title-input")).toBeNull();
      expect(root.querySelector(".toast")?.textContent).toContain("movidas para o Limbo");
    });
  });

  it("fecha a nota aberta quando ela é movida ao Limbo junto com uma ancestral", async () => {
    const noteChild: Note = {
      ...noteA,
      id: "note-child",
      title: "Filha",
      content: "conteúdo da filha",
    };
    serverNotes["note-child"] = noteChild;
    vi.mocked(api.treePage).mockImplementation(async (parentId, _limit = 200, offset = 0, preview = false) => {
      if (!parentId) return { items: rootItems, total: rootItems.length, hasMore: false };
      if (parentId === "note-a") {
        if (preview) return { items: offset > 0 ? [] : [childItem], total: offset > 0 ? 0 : 1, hasMore: false };
        return { items: offset > 0 ? [] : [childItem], total: offset > 0 ? 0 : 1, hasMore: false };
      }
      return { items: [], total: 0, hasMore: false };
    });
    let ancestorDeleted = false;
    vi.mocked(api.deleteNote).mockImplementation(async (id) => {
      if (id === "note-a") {
        ancestorDeleted = true;
        delete serverNotes["note-a"];
        delete serverNotes["note-child"];
      }
    });
    vi.mocked(api.note).mockImplementation(async (id) => {
      const found = serverNotes[id];
      if (!found) throw new APIError("Note not found", 404, "note_not_found");
      return found;
    });
    const root = await renderApp();
    const alphaRow = Array.from(root.querySelectorAll<HTMLElement>(".tree-row"))
      .find(row => row.querySelector(".tree-title")?.textContent === "Alpha")!;
    alphaRow.querySelector<HTMLButtonElement>(".tree-toggle")!.click();
    await vi.waitFor(() => {
      expect(Array.from(root.querySelectorAll(".tree-title")).some(node => node.textContent === "Filha")).toBe(true);
    });
    await openNote(root, "Filha");
    expect(root.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Filha");

    openTreeMenu(root, "Alpha");
    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());
    const deleteButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find(button => button.textContent?.trim() === "Excluir nota e subnotas");
    deleteButton!.click();
    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).not.toBeNull());
    const confirmButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".confirm-dialog button"))
      .find(button => button.textContent?.trim() === "Mover para o Limbo");
    confirmButton!.click();

    await vi.waitFor(() => expect(api.deleteNote).toHaveBeenCalledWith("note-a"));
    await vi.waitFor(() => expect(ancestorDeleted).toBe(true));
    await vi.waitFor(() => {
      expect(root.querySelector(".title-input")).toBeNull();
      expect(root.querySelector(".toast")?.textContent).toContain("movidas para o Limbo");
    });
  });

  it("não exclui a nota quando a confirmação é cancelada", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");
    const deleteButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".toolbar-actions button"))
      .find((button) => button.textContent?.trim() === "Excluir");
    deleteButton!.click();
    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).not.toBeNull());
    const cancelButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".confirm-dialog button"))
      .find((button) => button.textContent?.trim() === "Cancelar");
    expect(cancelButton).toBeTruthy();
    cancelButton!.click();
    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).toBeNull());
    expect(api.deleteNote).not.toHaveBeenCalled();
    expect(root.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Alpha");
  });

  it("abre a confirmação de exclusão pelo ícone na árvore de notas", async () => {
    const root = await renderApp();
    const row = Array.from(root.querySelectorAll<HTMLElement>(".tree-row"))
      .find((element) => element.querySelector(".tree-title")?.textContent === "Alpha");
    expect(row).toBeTruthy();
    const deleteIcon = row!.querySelector<HTMLButtonElement>('button[title="Excluir nota"]');
    expect(deleteIcon).toBeTruthy();
    deleteIcon!.click();

    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).not.toBeNull());
    expect(root.querySelector(".confirm-dialog")?.textContent).toContain("Alpha");
    expect(root.querySelector(".confirm-dialog")?.textContent).toContain("Limbo");
  });

  it("reordena notas por arraste de forma otimista e sem setas de mover", async () => {
    const items = rootItems.map((item) => ({ ...item }));
    vi.mocked(api.treePage).mockImplementation(async (parentId, _limit = 200, offset = 0) => {
      if (!parentId) return { items: items.map((item) => ({ ...item })), total: items.length, hasMore: false };
      return { items: [], total: 0, hasMore: false };
    });
    let resolveUpdate!: (value: { branchId: string; status: string }) => void;
    vi.mocked(api.updateBranch).mockImplementationOnce((branchId) => new Promise((resolve) => {
      resolveUpdate = resolve;
    }));
    const root = await renderApp();
    await vi.waitFor(() => expect(root.querySelectorAll(".tree-row")).toHaveLength(2));
    expect(root.querySelector('button[title="Mover para cima"]')).toBeNull();
    expect(root.querySelector('button[title="Mover para baixo"]')).toBeNull();

    const rows = Array.from(root.querySelectorAll<HTMLElement>(".tree-row"));
    const sourceRow = rows.find((row) => row.querySelector(".tree-title")?.textContent === "Alpha")!;
    const targetRow = rows.find((row) => row.querySelector(".tree-title")?.textContent === "Beta")!;
    vi.spyOn(targetRow, "getBoundingClientRect").mockReturnValue({
      top: 100, bottom: 132, height: 32, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}),
    } as DOMRect);
    const data = new Map<string, string>();
    const transfer = {
      effectAllowed: "none",
      dropEffect: "none",
      get types() { return Array.from(data.keys()); },
      setData: (type: string, value: string) => { data.set(type, value); },
      getData: (type: string) => data.get(type) ?? "",
    };
    const drag = (element: HTMLElement, type: string, clientY = 0) => {
      const event = new MouseEvent(type, { bubbles: true, cancelable: true, clientY });
      Object.defineProperty(event, "dataTransfer", { value: transfer });
      element.dispatchEvent(event);
    };

    drag(sourceRow, "dragstart");
    drag(targetRow, "drop", 130);
    await Promise.resolve();
    expect(api.updateBranch).toHaveBeenCalledWith("branch-a", null, 1);
    expect(Array.from(root.querySelectorAll(".tree-row .tree-title")).map((node) => node.textContent))
      .toEqual(["Beta", "Alpha"]);
    expect(Array.from(root.querySelectorAll(".tree-row")).includes(sourceRow)).toBe(true);

    items.reverse();
    resolveUpdate({ branchId: "branch-a", status: "updated" });
    await vi.waitFor(() => {
      expect(Array.from(root.querySelectorAll(".tree-row .tree-title")).map((node) => node.textContent))
        .toEqual(["Beta", "Alpha"]);
    });
  });

  it("reordena anexos por arraste de forma otimista e sem setas de mover", async () => {
    const attachments: Attachment[] = [
      { id: "att-1", noteId: "note-a", parentId: null, sha256: "a".repeat(64), fileName: "primeiro.txt", mediaType: "text/plain", size: 10, createdAt: UPDATED_AT, position: 0 },
      { id: "att-2", noteId: "note-a", parentId: null, sha256: "b".repeat(64), fileName: "segundo.txt", mediaType: "text/plain", size: 20, createdAt: UPDATED_AT, position: 1 },
    ];
    vi.mocked(api.attachmentsAt).mockImplementation(async (parentId) => parentId === null ? attachments.map((item) => ({ ...item })) : []);
    let resolveMove!: (value: Attachment) => void;
    vi.mocked(api.moveAttachment).mockImplementationOnce(() => new Promise((resolve) => {
      resolveMove = resolve;
    }));
    const root = await renderApp();
    await vi.waitFor(() => expect(root.querySelectorAll(".attachment-row")).toHaveLength(2));
    const rows = Array.from(root.querySelectorAll<HTMLElement>(".attachment-row"));
    const sourceRow = rows.find((row) => row.querySelector(".tree-title")?.textContent === "primeiro.txt")!;
    const targetRow = rows.find((row) => row.querySelector(".tree-title")?.textContent === "segundo.txt")!;
    expect(sourceRow.querySelector('button[title="Mover para baixo"]')).toBeNull();
    expect(targetRow.querySelector('button[title="Mover para cima"]')).toBeNull();
    vi.spyOn(targetRow, "getBoundingClientRect").mockReturnValue({
      top: 100, bottom: 132, height: 32, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}),
    } as DOMRect);
    const data = new Map<string, string>();
    const transfer = {
      effectAllowed: "none",
      dropEffect: "none",
      get types() { return Array.from(data.keys()); },
      setData: (type: string, value: string) => { data.set(type, value); },
      getData: (type: string) => data.get(type) ?? "",
    };
    const drag = (element: HTMLElement, type: string, clientY = 0) => {
      const event = new MouseEvent(type, { bubbles: true, cancelable: true, clientY });
      Object.defineProperty(event, "dataTransfer", { value: transfer });
      element.dispatchEvent(event);
    };

    drag(sourceRow, "dragstart");
    drag(targetRow, "drop", 130);
    await Promise.resolve();
    expect(api.moveAttachment).toHaveBeenCalledWith("att-1", null, 1);
    expect(Array.from(root.querySelectorAll(".attachment-row .tree-title")).map((node) => node.textContent))
      .toEqual(["segundo.txt", "primeiro.txt"]);

    attachments.reverse();
    resolveMove({ ...attachments[1], position: 1 });
    await vi.waitFor(() => {
      expect(Array.from(root.querySelectorAll(".attachment-row .tree-title")).map((node) => node.textContent))
        .toEqual(["segundo.txt", "primeiro.txt"]);
    });
  });

  it("exclui anexo pela árvore com confirmação modal", async () => {
    const attachments: Attachment[] = [
      { id: "att-1", noteId: "note-a", parentId: null, sha256: "a".repeat(64), fileName: "primeiro.txt", mediaType: "text/plain", size: 10, createdAt: UPDATED_AT, position: 0 },
    ];
    vi.mocked(api.attachmentsAt).mockImplementation(async (parentId) => parentId === null ? attachments.map(item => ({ ...item })) : []);
    vi.mocked(api.deleteAttachment).mockResolvedValue(undefined);
    const root = await renderApp();
    await vi.waitFor(() => expect(root.querySelectorAll(".attachment-row")).toHaveLength(1));

    const deleteIcon = root.querySelector<HTMLButtonElement>('.attachment-row button[title="Excluir anexo"]')!;
    expect(deleteIcon).toBeTruthy();
    deleteIcon.click();
    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).not.toBeNull());
    expect(root.querySelector(".confirm-dialog")?.textContent).toContain("primeiro.txt");
    expect(root.querySelector(".confirm-dialog")?.textContent).toContain("não pode ser desfeita");

    const confirmButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".confirm-dialog button"))
      .find((button) => button.textContent?.trim() === "Excluir anexo");
    expect(confirmButton).toBeTruthy();
    confirmButton!.click();
    await vi.waitFor(() => expect(api.deleteAttachment).toHaveBeenCalledWith("att-1"));
  });

  it("abre menu de contexto do anexo com renomear, abrir, baixar e excluir", async () => {
    const attachment: Attachment = {
      id: "att-1",
      noteId: "note-a",
      parentId: null,
      sha256: "a".repeat(64),
      fileName: "documento.pdf",
      mediaType: "application/pdf",
      size: 1024,
      createdAt: UPDATED_AT,
      position: 0,
    };
    vi.mocked(api.attachmentsAt).mockImplementation(async (parentId) => parentId === null ? [{ ...attachment }] : []);
    vi.mocked(api.deleteAttachment).mockResolvedValue(undefined);
    const root = await renderApp();
    await vi.waitFor(() => expect(root.querySelectorAll(".attachment-row")).toHaveLength(1));

    const row = root.querySelector<HTMLElement>(".attachment-row")!;
    row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 40, clientY: 80 }));
    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());

    const labels = Array.from(root.querySelectorAll<HTMLElement>(".context-menu-item"))
      .map((item) => item.textContent?.trim() ?? "");
    expect(labels).toEqual(["Renomear", "Abrir", "Baixar", "Excluir anexo"]);
    const openLink = Array.from(root.querySelectorAll<HTMLAnchorElement>(".context-menu-item"))
      .find((item) => item.textContent?.trim() === "Abrir")!;
    expect(openLink.getAttribute("href")).toBe(api.attachmentPreviewUrl("att-1"));
    const downloadLink = Array.from(root.querySelectorAll<HTMLAnchorElement>(".context-menu-item"))
      .find((item) => item.textContent?.trim() === "Baixar")!;
    expect(downloadLink.getAttribute("href")).toBe(api.attachmentDownloadUrl("att-1"));

    const deleteButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find((button) => button.textContent?.trim() === "Excluir anexo")!;
    deleteButton.click();
    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).not.toBeNull());
    expect(root.querySelector(".context-menu")).toBeNull();
  });

  it("abre EPUB pelo menu de contexto no leitor interno", async () => {
    const attachment: Attachment = {
      id: "att-epub",
      noteId: "note-a",
      parentId: null,
      sha256: "e".repeat(64),
      fileName: "livro.epub",
      mediaType: "application/epub+zip",
      size: 4096,
      createdAt: UPDATED_AT,
      position: 0,
    };
    vi.mocked(api.attachmentsAt).mockImplementation(async (parentId) => parentId === null ? [{ ...attachment }] : []);
    const root = await renderApp();
    await vi.waitFor(() => expect(root.querySelectorAll(".attachment-row")).toHaveLength(1));

    const row = root.querySelector<HTMLElement>(".attachment-row")!;
    row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 40, clientY: 80 }));
    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());

    const openButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find((button) => button.textContent?.trim() === "Abrir");
    expect(openButton).toBeTruthy();
    expect(openButton!.tagName).toBe("BUTTON");
    openButton!.click();

    await vi.waitFor(() => expect(root.querySelector(".epub-reader-test")).not.toBeNull());
    expect(root.querySelector<HTMLTextAreaElement>(".file-note-title .title-input")?.value).toBe("livro.epub");
  });

  it("renomeia anexo pelo menu de contexto e mantém o título inline em PDF", async () => {
    const attachment: Attachment = {
      id: "att-1",
      noteId: "note-a",
      parentId: null,
      sha256: "a".repeat(64),
      fileName: "antigo.pdf",
      mediaType: "application/pdf",
      size: 2048,
      createdAt: UPDATED_AT,
      position: 0,
    };
    vi.mocked(api.attachmentsAt).mockImplementation(async (parentId) => parentId === null ? [{ ...attachment }] : []);
    vi.mocked(api.renameAttachment).mockImplementation(async (id, fileName) => ({ ...attachment, id, fileName }));
    const root = await renderApp();
    await vi.waitFor(() => expect(root.querySelectorAll(".attachment-row")).toHaveLength(1));

    root.querySelector<HTMLButtonElement>(".attachment-row .tree-label")!.click();
    await vi.waitFor(() => expect(root.querySelector(".pdf-preview")).not.toBeNull());
    expect(root.querySelector(".pdf-preview iframe")?.getAttribute("src")).toBe(api.attachmentPreviewUrl("att-1"));
    expect(root.querySelector(".file-note-header")).not.toBeNull();
    expect(root.querySelector<HTMLTextAreaElement>(".file-note-title .title-input")?.value).toBe("antigo.pdf");
    expect(root.querySelector(".pdf-header-toggle")).toBeNull();

    const row = root.querySelector<HTMLElement>(".attachment-row")!;
    row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 40, clientY: 80 }));
    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());
    const renameButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find((button) => button.textContent?.trim() === "Renomear")!;
    renameButton.click();

    await vi.waitFor(() => expect(root.querySelector(".rename-attachment-dialog")).not.toBeNull());
    const input = root.querySelector<HTMLInputElement>(".rename-input")!;
    expect(input.value).toBe("antigo.pdf");
    changeInput(input, "renomeado.pdf");
    await Promise.resolve();
    root.querySelector<HTMLFormElement>(".rename-panel")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));

    await vi.waitFor(() => expect(api.renameAttachment).toHaveBeenCalledWith("att-1", "renomeado.pdf"));
    await vi.waitFor(() => {
      expect(root.querySelector(".rename-attachment-dialog")).toBeNull();
      expect(root.querySelector(".attachment-row .tree-title")?.textContent).toBe("renomeado.pdf");
      expect(root.querySelector<HTMLTextAreaElement>(".file-note-title .title-input")?.value).toBe("renomeado.pdf");
    });
  });

  it("renomeia anexo editando diretamente o título inline e salva sem botão", async () => {
    const attachment: Attachment = {
      id: "att-1",
      noteId: "note-a",
      parentId: null,
      sha256: "a".repeat(64),
      fileName: "2026-12-26_00-42.png",
      mediaType: "image/png",
      size: 1024,
      createdAt: UPDATED_AT,
      position: 0,
    };
    vi.mocked(api.attachmentsAt).mockImplementation(async (parentId) => parentId === null ? [{ ...attachment }] : []);
    vi.mocked(api.renameAttachment).mockImplementation(async (id, fileName) => ({ ...attachment, id, fileName }));
    const root = await renderApp();
    await vi.waitFor(() => expect(root.querySelectorAll(".attachment-row")).toHaveLength(1));

    root.querySelector<HTMLButtonElement>(".attachment-row .tree-label")!.click();
    const title = await vi.waitFor(() => {
      const field = root.querySelector<HTMLTextAreaElement>(".file-note-title .title-input");
      expect(field?.value).toBe(attachment.fileName);
      return field!;
    });

    const actionLabels = Array.from(root.querySelectorAll<HTMLButtonElement>(".file-note-actions button"))
      .map((button) => button.textContent?.trim() ?? "");
    expect(actionLabels).not.toContain("Renomear");

    changeInput(title, "foto-renomeada.png");
    title.dispatchEvent(new Event("blur"));

    await vi.waitFor(() => expect(api.renameAttachment).toHaveBeenCalledWith("att-1", "foto-renomeada.png"));
    await vi.waitFor(() => expect(root.querySelector<HTMLTextAreaElement>(".file-note-title .title-input")?.value).toBe("foto-renomeada.png"));
  });

  it("lista links de saída no painel de detalhes e abre o destino", async () => {
    const outgoing: SearchResult = {
      noteId: "note-b",
      title: "Beta",
      type: "text",
      updatedAt: UPDATED_AT,
      snippet: "",
    };
    vi.mocked(api.links).mockResolvedValue([outgoing]);
    const root = await renderApp();
    await openNote(root, "Alpha");
    await vi.waitFor(() => expect(api.links).toHaveBeenCalledWith("note-a"));

    const detailsButton = root.querySelector<HTMLButtonElement>('button[title="Mostrar ou ocultar detalhes da nota"]');
    expect(detailsButton).toBeTruthy();
    if (detailsButton!.getAttribute("aria-pressed") !== "true") detailsButton!.click();

    await vi.waitFor(() => {
      const panel = root.querySelector(".links-panel");
      expect(panel?.textContent).toContain("Links de saída");
      expect(panel?.textContent).toContain("Beta");
    });
    const outgoingButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".links-panel .backlink-item"))
      .find((button) => button.textContent?.includes("Beta"));
    expect(outgoingButton).toBeTruthy();
    outgoingButton!.click();
    await vi.waitFor(() => {
      expect(root.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Beta");
    });
  });

  it("envia operadores de busca para a API híbrida e mostra os resultados na área principal", async () => {
    vi.mocked(api.hybridSearch).mockResolvedValue({
      results: [{
        noteId: "note-b",
        title: "Beta",
        type: "text",
        updatedAt: UPDATED_AT,
        snippet: "",
        highlights: [],
        matchType: "text",
        score: 1,
      }],
      total: 1,
      semanticStatus: "ready",
    });
    const root = await renderApp();
    const form = root.querySelector<HTMLFormElement>(".search-form")!;
    const input = root.querySelector<HTMLInputElement>('input[aria-label="Pesquisar notas"]')!;
    changeInput(input, "label:status=draft");
    await vi.waitFor(() => expect(root.querySelector(".search-clear")).not.toBeNull());
    form.requestSubmit();

    await vi.waitFor(() => expect(api.hybridSearch).toHaveBeenCalledWith("label:status=draft"));
    await vi.waitFor(() => {
      expect(root.querySelector(".search-result-card")?.textContent).toContain("Beta");
    });
    expect(root.querySelector(".search-highlight")).toBeNull();
  });

  it("oculta os detalhes da nota anterior enquanto exibe resultados de pesquisa", async () => {
    vi.mocked(api.hybridSearch).mockResolvedValue({
      results: [{
        noteId: "note-b",
        title: "Beta",
        type: "text",
        updatedAt: UPDATED_AT,
        snippet: "conteúdo beta",
        highlights: [],
        matchType: "text",
        score: 1,
      }],
      total: 1,
      semanticStatus: "ready",
    });

    const root = await renderApp();
    await openNote(root, "Alpha");

    const detailsButton = root.querySelector<HTMLButtonElement>('button[title="Mostrar ou ocultar detalhes da nota"]');
    expect(detailsButton).toBeTruthy();
    detailsButton!.click();
    await vi.waitFor(() => expect(root.querySelector(".inspector")).not.toBeNull());

    const input = root.querySelector<HTMLInputElement>('input[aria-label="Pesquisar notas"]')!;
    changeInput(input, "Beta");
    await vi.waitFor(() => expect(root.querySelector(".search-clear")).not.toBeNull());
    root.querySelector<HTMLFormElement>(".search-form")!.requestSubmit();

    await vi.waitFor(() => expect(api.hybridSearch).toHaveBeenCalledWith("Beta"));
    expect(root.querySelector(".inspector")).toBeNull();
  });

  function openTreeMenu(root: HTMLElement, title: string) {
    const row = Array.from(root.querySelectorAll<HTMLElement>(".tree-row"))
      .find((element) => element.querySelector(".tree-title")?.textContent === title);
    expect(row).toBeTruthy();
    row!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 40, clientY: 80 }));
  }

  it("isola uma nota e seus descendentes pelo menu de contexto e permite voltar à árvore completa", async () => {
    vi.mocked(api.treePage).mockImplementation(async (parentId) => {
      if (!parentId) return { items: rootItems, total: rootItems.length, hasMore: false };
      if (parentId === "note-a") return { items: [childItem], total: 1, hasMore: false };
      return { items: [], total: 0, hasMore: false };
    });
    const root = await renderApp();
    openTreeMenu(root, "Alpha");

    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());
    const isolateButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find((button) => button.textContent?.trim() === "Isolar");
    expect(isolateButton).toBeTruthy();
    isolateButton!.click();

    await vi.waitFor(() => {
      const titles = Array.from(root.querySelectorAll(".tree-row .tree-title")).map((node) => node.textContent);
      expect(titles).toEqual(["Alpha", "Filha"]);
    });
    const banner = root.querySelector<HTMLElement>(".tree-isolation-banner");
    expect(banner?.textContent).toContain("Modo isolado");
    expect(banner?.textContent).toContain("Alpha");
    expect(root.querySelector(".tree-viewport.isolated")).not.toBeNull();

    const exitButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".tree-isolation-exit"))
      .find((button) => button.textContent?.includes("Mostrar todas as notas"));
    expect(exitButton).toBeTruthy();
    exitButton!.click();

    await vi.waitFor(() => {
      expect(root.querySelector(".tree-isolation-banner")).toBeNull();
      expect(root.querySelector(".tree-viewport.isolated")).toBeNull();
      const titles = Array.from(root.querySelectorAll(".tree-row .tree-title")).map((node) => node.textContent);
      expect(titles).toContain("Beta");
      expect(titles).toContain("Alpha");
    });
  });

  it("menu de contexto exclui a nota sem oferecer mover ou desvincular nota não clonada", async () => {
    vi.mocked(api.deleteNote).mockResolvedValue(undefined);
    const root = await renderApp();
    openTreeMenu(root, "Alpha");

    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());
    const labels = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .map((button) => button.textContent?.trim() ?? "");
    expect(labels).toContain("Excluir nota e subnotas");
    expect(labels).not.toContain("Mover para cima");
    expect(labels).not.toContain("Mover para baixo");
    expect(labels).not.toContain("Desvincular desta localização");

    const deleteButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find((button) => button.textContent?.trim() === "Excluir nota e subnotas");
    deleteButton!.click();

    await vi.waitFor(() => expect(root.querySelector(".confirm-dialog")).not.toBeNull());
    const confirmation = root.querySelector(".confirm-dialog")?.textContent ?? "";
    expect(confirmation).toContain("Limbo");
    expect(confirmation).toContain("subnotas");
    const confirmButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".confirm-dialog button"))
      .find((button) => button.textContent?.trim() === "Mover para o Limbo");
    expect(confirmButton).toBeTruthy();
    confirmButton!.click();

    await vi.waitFor(() => expect(api.deleteNote).toHaveBeenCalledWith("note-a"));
    await vi.waitFor(() => {
      expect(root.querySelector(".context-menu")).toBeNull();
      expect(root.querySelector(".toast")?.textContent).toContain("movidas para o Limbo");
    });
  });

  it("menu de contexto oferece desvincular apenas para nota clonada", async () => {
    vi.mocked(api.deleteBranch).mockResolvedValue(undefined);
    const root = await renderApp();
    openTreeMenu(root, "Beta");

    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());
    const labels = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .map((button) => button.textContent?.trim() ?? "");
    expect(labels).toContain("Desvincular desta localização");
    expect(labels).not.toContain("Mover para cima");
    expect(labels).not.toContain("Mover para baixo");

    const unlinkButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find((button) => button.textContent?.trim() === "Desvincular desta localização");
    unlinkButton!.click();

    await vi.waitFor(() => expect(api.deleteBranch).toHaveBeenCalledWith("branch-b"));
    expect(api.deleteNote).not.toHaveBeenCalled();
  });

  it("menu de contexto envia arquivo para a nota clicada", async () => {
    vi.mocked(api.uploadAttachment).mockResolvedValue({
      id: "attachment-1",
      noteId: "note-b",
      parentId: "note-b",
      sha256: "abc",
      fileName: "anexo.txt",
      mediaType: "text/plain",
      size: 12,
      createdAt: UPDATED_AT,
    });
    const root = await renderApp();
    openTreeMenu(root, "Beta");

    await vi.waitFor(() => expect(root.querySelector(".context-menu")).not.toBeNull());
    const uploadButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".context-menu-item"))
      .find((button) => button.textContent?.trim() === "Anexar arquivo");
    expect(uploadButton).toBeTruthy();
    uploadButton!.click();
    await vi.waitFor(() => expect(root.querySelector(".context-menu")).toBeNull());

    const inputs = root.querySelectorAll<HTMLInputElement>('input[type="file"]');
    const input = inputs[inputs.length - 1];
    const file = new File(["conteúdo"], "anexo.txt", { type: "text/plain" });
    Object.defineProperty(input, "files", { configurable: true, value: [file] });
    input.dispatchEvent(new Event("change", { bubbles: true }));

    await vi.waitFor(() => expect(api.uploadAttachment).toHaveBeenCalledWith("note-b", file));
  });

  it("lista tarefas encontradas e abre a nota mantendo o painel de tarefas", async () => {
    vi.mocked(api.tasks).mockResolvedValue([{
      noteId: "note-b",
      noteTitle: "Beta",
      noteType: "text",
      marker: "TODO",
      occurrence: 0,
      excerpt: "TODO: revisar contrato",
      updatedAt: UPDATED_AT,
    }]);
    const root = await renderApp();
    const tab = Array.from(root.querySelectorAll<HTMLButtonElement>(".sidebar-mode-tab"))
      .find((button) => button.textContent === "Tarefas");
    expect(tab).toBeTruthy();
    tab!.click();

    await vi.waitFor(() => expect(api.tasks).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => {
      expect(root.querySelector(".task-item")?.textContent).toContain("TODO:");
      expect(root.querySelector(".task-item")?.textContent).toContain("Beta");
    });

    root.querySelector<HTMLButtonElement>(".task-item")!.click();
    await vi.waitFor(() => expect(root.querySelector<HTMLInputElement>(".title-input")?.value).toBe("Beta"));
    expect(vi.mocked(api.note)).toHaveBeenCalledWith("note-b");
    expect(root.querySelector<HTMLButtonElement>(".sidebar-mode-tab.active")?.textContent).toBe("Tarefas");
  });

  it("mantém as hierarquias abertas na árvore após fechar e abrir o aplicativo", async () => {
    vi.mocked(api.treePage).mockImplementation(async (parentId) => {
      if (!parentId) return { items: rootItems, total: rootItems.length, hasMore: false };
      if (parentId === "note-a") return { items: [childItem], total: 1, hasMore: false };
      return { items: [], total: 0, hasMore: false };
    });
    const root = await renderApp();
    const alphaRow = () => Array.from(root.querySelectorAll<HTMLElement>(".tree-row"))
      .find(row => row.querySelector(".tree-title")?.textContent === "Alpha")!;
    const toggle = alphaRow().querySelector<HTMLButtonElement>(".tree-toggle")!;
    expect(toggle.getAttribute("aria-expanded")).toBe("false");

    toggle.click();
    await vi.waitFor(() => {
      expect(Array.from(root.querySelectorAll(".tree-title")).some(node => node.textContent === "Filha")).toBe(true);
    });
    expect(JSON.parse(window.localStorage.getItem("notes-core.expanded-branches") ?? "[]")).toContain("branch-a");

    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;

    const reopened = await renderApp();
    await vi.waitFor(() => {
      expect(Array.from(reopened.querySelectorAll(".tree-title")).some(node => node.textContent === "Filha")).toBe(true);
    });
    const reopenedRow = Array.from(reopened.querySelectorAll<HTMLElement>(".tree-row"))
      .find(row => row.querySelector(".tree-title")?.textContent === "Alpha")!;
    expect(reopenedRow.querySelector(".tree-toggle")?.getAttribute("aria-expanded")).toBe("true");
  });

  it("exibe o Limbo com hierarquia e restaura a nota ou a hierarquia completa", async () => {
    const deletedAt = "2026-12-27T12:00:00Z";
    const limboRoot: TreeItem = {
      branchId: "limbo-branch-root",
      noteId: "limbo-note-root",
      title: "Excluída",
      type: "text",
      updatedAt: UPDATED_AT,
      deletedAt,
      hasChildren: true,
      hasAttachments: false,
      isCloned: false,
    };
    const limboChild: TreeItem = {
      branchId: "limbo-branch-child",
      noteId: "limbo-note-child",
      title: "Subnota excluída",
      type: "text",
      updatedAt: UPDATED_AT,
      deletedAt,
      hasChildren: false,
      hasAttachments: false,
      isCloned: false,
    };
    let restored = false;
    vi.mocked(api.limboPage).mockImplementation(async (parentId) => {
      if (restored) return { items: [], total: 0, hasMore: false };
      if (parentId === "limbo-note-root") return { items: [limboChild], total: 1, hasMore: false };
      if (!parentId) return { items: [limboRoot], total: 1, hasMore: false };
      return { items: [], total: 0, hasMore: false };
    });
    vi.mocked(api.restoreNote).mockImplementation(async () => {
      restored = true;
      return { restored: 2 };
    });
    const root = await renderApp();
    const limboTab = Array.from(root.querySelectorAll<HTMLButtonElement>(".sidebar-mode-tab"))
      .find(button => button.textContent === "Limbo");
    expect(limboTab).toBeTruthy();
    limboTab!.click();

    await vi.waitFor(() => expect(root.querySelector(".limbo-panel .tree-title")?.textContent).toBe("Excluída"));
    const parentRow = root.querySelector<HTMLElement>(".limbo-row")!;
    expect(parentRow.querySelector(".tree-toggle")?.getAttribute("aria-expanded")).toBe("false");
    parentRow.querySelector<HTMLButtonElement>(".tree-toggle")!.click();

    await vi.waitFor(() => {
      const titles = Array.from(root.querySelectorAll(".limbo-panel .tree-title")).map(node => node.textContent);
      expect(titles).toContain("Subnota excluída");
    });
    const restoreHierarchy = root.querySelector<HTMLButtonElement>(
      'button[aria-label*="com toda a hierarquia"]',
    );
    expect(root.querySelector<HTMLButtonElement>('button[aria-label^="Restaurar nota "]')).not.toBeNull();
    restoreHierarchy!.click();

    await vi.waitFor(() => expect(api.restoreNote).toHaveBeenCalledWith("limbo-note-root", true));
    await vi.waitFor(() => expect(root.querySelector(".limbo-panel")?.textContent).toContain("O Limbo está vazio."));
    expect(root.querySelector(".toast")?.textContent ?? root.textContent).toContain("restaurad");
  });

  it("mostra botão flutuante de detalhes ao rolar o cabeçalho da nota para fora", async () => {
    const root = await renderApp();
    await openNote(root, "Alpha");
    const article = root.querySelector<HTMLElement>(".note-editor")!;
    expect(root.querySelector(".floating-details-button")).toBeNull();

    article.scrollTop = 200;
    article.dispatchEvent(new Event("scroll"));
    await vi.waitFor(() => expect(root.querySelector(".floating-details-button")).not.toBeNull());

    root.querySelector<HTMLButtonElement>(".floating-details-button")!.click();
    await vi.waitFor(() => expect(root.querySelector(".inspector")).not.toBeNull());

    article.scrollTop = 0;
    article.dispatchEvent(new Event("scroll"));
    await vi.waitFor(() => expect(root.querySelector(".floating-details-button")).toBeNull());
  });
});
