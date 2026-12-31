import { createRoot, createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, type SearchResult } from "../api";
import { createNoteLinks } from "./useNoteLinks";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      backlinks: vi.fn(),
      links: vi.fn(),
    },
  };
});

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function result(noteId: string): SearchResult {
  return {
    noteId,
    title: noteId,
    type: "text",
    updatedAt: "2026-12-29T00:00:00Z",
    snippet: "",
  };
}

function createController() {
  let dispose = () => {};
  const deps = createRoot((disposeRoot) => {
    dispose = disposeRoot;
    const [selectedId, setSelectedId] = createSignal<string | null>("note-a");
    return { selectedId, setSelectedId, ...createNoteLinks(selectedId) };
  });
  return { ...deps, dispose };
}

describe("createNoteLinks", () => {
  let dispose = () => {};

  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    dispose();
    dispose = () => {};
  });

  it("carrega backlinks e links de saída e limpa erros anteriores", async () => {
    const controller = createController();
    dispose = controller.dispose;
    controller.setBacklinkError("erro antigo");
    controller.setOutgoingLinkError("erro antigo");
    const backlink = result("note-b");
    const outgoing = result("note-c");
    vi.mocked(api.backlinks).mockResolvedValueOnce([backlink]);
    vi.mocked(api.links).mockResolvedValueOnce([outgoing]);

    controller.refreshNoteLinks("note-a");

    await vi.waitFor(() => {
      expect(controller.backlinks()).toEqual([backlink]);
      expect(controller.outgoingLinks()).toEqual([outgoing]);
    });
    expect(controller.backlinkError()).toBe("");
    expect(controller.outgoingLinkError()).toBe("");
  });

  it("ignora resposta de uma requisição que foi substituída por outra", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const oldBacklinks = deferred<SearchResult[]>();
    const oldLinks = deferred<SearchResult[]>();
    vi.mocked(api.backlinks)
      .mockReturnValueOnce(oldBacklinks.promise)
      .mockResolvedValueOnce([result("note-c")]);
    vi.mocked(api.links)
      .mockReturnValueOnce(oldLinks.promise)
      .mockResolvedValueOnce([result("note-d")]);

    controller.refreshNoteLinks("note-a");
    controller.refreshNoteLinks("note-a");
    await vi.waitFor(() => {
      expect(controller.backlinks()).toEqual([result("note-c")]);
      expect(controller.outgoingLinks()).toEqual([result("note-d")]);
    });

    oldBacklinks.resolve([result("note-b")]);
    oldLinks.resolve([result("note-b")]);
    await Promise.resolve();
    expect(controller.backlinks()).toEqual([result("note-c")]);
    expect(controller.outgoingLinks()).toEqual([result("note-d")]);
  });

  it("descarta resposta se a nota selecionada mudou durante a requisição", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const pendingBacklinks = deferred<SearchResult[]>();
    const pendingLinks = deferred<SearchResult[]>();
    vi.mocked(api.backlinks).mockReturnValueOnce(pendingBacklinks.promise);
    vi.mocked(api.links).mockReturnValueOnce(pendingLinks.promise);

    controller.refreshNoteLinks("note-a");
    controller.setSelectedId("note-b");
    await vi.waitFor(() => expect(controller.selectedId()).toBe("note-b"));
    pendingBacklinks.resolve([result("note-b")]);
    pendingLinks.resolve([result("note-b")]);
    await Promise.resolve();

    expect(controller.backlinks()).toEqual([]);
    expect(controller.outgoingLinks()).toEqual([]);
  });

  it("mantém cada lado independente quando uma das buscas falha", async () => {
    const controller = createController();
    dispose = controller.dispose;
    vi.mocked(api.backlinks).mockRejectedValueOnce(new Error("Falha em backlinks"));
    vi.mocked(api.links).mockResolvedValueOnce([result("note-c")]);

    controller.refreshNoteLinks("note-a");

    await vi.waitFor(() => {
      expect(controller.backlinkError()).toBe("Falha em backlinks");
      expect(controller.outgoingLinks()).toEqual([result("note-c")]);
    });
    expect(controller.outgoingLinkError()).toBe("");
  });
});
