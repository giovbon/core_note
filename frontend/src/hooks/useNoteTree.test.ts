import { createRoot, createSignal, flush } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, type Attachment, type TreeItem, type TreePage } from "../api";
import type { TreeMenuAnchor } from "../components/TreeItem";
import { createNoteTree, ROOT_TREE_KEY } from "./useNoteTree";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      treePage: vi.fn(),
      attachmentsAt: vi.fn(),
    },
  };
});

const rootItem: TreeItem = {
  branchId: "branch-a",
  noteId: "note-a",
  title: "Alpha",
  type: "text",
  updatedAt: "2026-12-29T00:00:00Z",
  hasChildren: false,
  hasAttachments: false,
  isCloned: false,
};

const refreshedItem: TreeItem = {
  ...rootItem,
  branchId: "branch-b",
  noteId: "note-b",
  title: "Beta",
};

function makeAttachment(id: string, fileName: string): Attachment {
  return {
    id,
    noteId: "parent",
    parentId: "parent",
    sha256: "a".repeat(64),
    fileName,
    mediaType: "text/plain",
    size: 10,
    createdAt: "2026-12-29T00:00:00Z",
    position: 0,
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((res) => { resolve = res; });
  return { promise, resolve };
}

function createController() {
  let dispose = () => {};
  const deps = createRoot((disposeRoot) => {
    dispose = disposeRoot;
    const [message, setMessage] = createSignal("");
    const [treeMenu, setTreeMenu] = createSignal<TreeMenuAnchor | null>(null);
    const [newNoteTarget, setNewNoteTarget] = createSignal<{ parentId: string | null; branchId?: string } | null>(null);
    const tree = createNoteTree({ setMessage, setTreeMenu, setNewNoteTarget });
    return { tree, message, treeMenu, newNoteTarget };
  });
  return { ...deps, dispose };
}

describe("createNoteTree", () => {
  let dispose = () => {};

  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    window.requestAnimationFrame = ((callback: FrameRequestCallback) => {
      callback(0);
      return 1;
    }) as typeof window.requestAnimationFrame;
  });

  afterEach(() => {
    dispose();
    dispose = () => {};
    localStorage.clear();
  });

  it("agenda uma recarga pendente quando um reset chega durante a carga atual", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const firstPage = deferred<TreePage>();
    const secondPage: TreePage = { items: [refreshedItem], total: 1, hasMore: false };
    vi.mocked(api.treePage)
      .mockReturnValueOnce(firstPage.promise)
      .mockResolvedValueOnce(secondPage);

    const loadingFirst = controller.tree.loadTreePage(null, true);
    await vi.waitFor(() => expect(api.treePage).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(controller.tree.treeCollections()[ROOT_TREE_KEY]?.loading).toBe(true));

    const waitingReload = controller.tree.loadTreePage(null, true);
    firstPage.resolve({ items: [rootItem], total: 1, hasMore: false });
    await Promise.all([loadingFirst, waitingReload]);

    expect(api.treePage).toHaveBeenCalledTimes(2);
    expect(api.treePage).toHaveBeenLastCalledWith(undefined, 200, 0);
    expect(controller.tree.rootNodes()).toEqual([refreshedItem]);
    expect(controller.tree.treeCollections()[ROOT_TREE_KEY]).toMatchObject({
      total: 1,
      loaded: true,
      loading: false,
      error: "",
    });
  });

  it("move uma ramificação localmente de imediato e permite desfazer", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const alpha = { ...rootItem, branchId: "branch-a", title: "Alpha" };
    const beta = { ...rootItem, branchId: "branch-b", noteId: "note-b", title: "Beta" };
    controller.tree.setTreeCollections({
      [ROOT_TREE_KEY]: { items: [alpha, beta], total: 2, loaded: true, loading: false, error: "" },
    });
    flush();

    const localMove = controller.tree.moveBranchLocally("branch-a", null, 1);
    expect(localMove.applied).toBe(true);
    expect(controller.tree.treeCollections()[ROOT_TREE_KEY].items.map((item) => item.title))
      .toEqual(["Beta", "Alpha"]);

    localMove.rollback();
    expect(controller.tree.treeCollections()[ROOT_TREE_KEY].items.map((item) => item.title))
      .toEqual(["Alpha", "Beta"]);
  });

  it("move uma ramificação entre coleções carregadas de imediato", () => {
    const controller = createController();
    dispose = controller.dispose;
    const alpha = { ...rootItem, branchId: "branch-a", title: "Alpha" };
    const beta = { ...rootItem, branchId: "branch-b", noteId: "note-b", title: "Beta" };
    const child = { ...rootItem, branchId: "branch-child", noteId: "note-child", title: "Filha" };
    controller.tree.setTreeCollections({
      [ROOT_TREE_KEY]: { items: [alpha, beta], total: 2, loaded: true, loading: false, error: "" },
      "note-b": { items: [child], total: 1, loaded: true, loading: false, error: "" },
    });
    flush();

    const localMove = controller.tree.moveBranchLocally("branch-child", null, 0);
    expect(localMove.applied).toBe(true);
    const collections = controller.tree.treeCollections();
    expect(collections[ROOT_TREE_KEY].items.map((item) => item.title)).toEqual(["Filha", "Alpha", "Beta"]);
    expect(collections["note-b"].items).toEqual([]);
    expect(collections[ROOT_TREE_KEY].total).toBe(3);
    expect(collections["note-b"].total).toBe(0);
  });

  it("descarta resposta antiga de anexos quando outra carga começa depois", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const oldAttachments = deferred<Attachment[]>();
    const current = makeAttachment("att-new", "novo.txt");
    vi.mocked(api.attachmentsAt)
      .mockReturnValueOnce(oldAttachments.promise)
      .mockResolvedValueOnce([current]);

    const loadingOld = controller.tree.loadTreeAttachments("parent");
    await vi.waitFor(() => expect(api.attachmentsAt).toHaveBeenCalledTimes(1));
    await controller.tree.loadTreeAttachments("parent");
    await vi.waitFor(() => expect(controller.tree.attachmentsByParent().parent).toEqual([current]));

    oldAttachments.resolve([makeAttachment("att-old", "antigo.txt")]);
    await loadingOld;

    expect(controller.tree.attachmentsByParent().parent).toEqual([current]);
  });

  it("persiste e restaura ramificações expandidas no formato existente", async () => {
    localStorage.setItem("notes-core.expanded-branches", JSON.stringify(["branch-a"]));
    const controller = createController();
    dispose = controller.dispose;
    expect([...controller.tree.expandedBranches()]).toEqual(["branch-a"]);

    controller.tree.setBranchExpanded("branch-b", true);
    await vi.waitFor(() => {
      expect(JSON.parse(localStorage.getItem("notes-core.expanded-branches") ?? "[]")).toEqual(["branch-a", "branch-b"]);
    });

    controller.tree.setBranchExpanded("branch-a", false);
    await vi.waitFor(() => {
      expect(JSON.parse(localStorage.getItem("notes-core.expanded-branches") ?? "[]")).toEqual(["branch-b"]);
    });
  });

  it("isola qualquer nota e seus descendentes até sair do isolamento", async () => {
    const controller = createController();
    dispose = controller.dispose;
    const alpha = { ...rootItem, hasChildren: true };
    const child = {
      ...rootItem,
      branchId: "branch-child",
      noteId: "note-child",
      title: "Filha",
      hasChildren: true,
    };
    const grandchild = {
      ...rootItem,
      branchId: "branch-grandchild",
      noteId: "note-grandchild",
      title: "Neta",
      hasChildren: false,
    };
    vi.mocked(api.attachmentsAt).mockResolvedValue([]);
    vi.mocked(api.treePage).mockImplementation(async (parentId) => {
      if (!parentId) return { items: [alpha, refreshedItem], total: 2, hasMore: false };
      if (parentId === "note-a") return { items: [child], total: 1, hasMore: false };
      if (parentId === "note-child") return { items: [grandchild], total: 1, hasMore: false };
      return { items: [], total: 0, hasMore: false };
    });

    await controller.tree.loadTreePage(null, true);
    await controller.tree.loadTreePage("note-a", true);
    await controller.tree.loadTreePage("note-child", true);
    const childNode = controller.tree.treeCollections()["note-a"].items[0];

    controller.tree.isolateTreeBranch({
      node: childNode,
      parentId: "note-a",
      position: 0,
      siblingCount: 1,
      x: 0,
      y: 0,
    });

    await vi.waitFor(() => {
      const notes = controller.tree.visibleTreeEntries()
        .filter((entry) => entry.kind === "note")
        .map((entry) => [entry.node.title, entry.depth]);
      expect(notes).toEqual([["Filha", 0], ["Neta", 1]]);
    });

    controller.tree.clearIsolation();
    await vi.waitFor(() => {
      const notes = controller.tree.visibleTreeEntries()
        .filter((entry) => entry.kind === "note")
        .map((entry) => entry.node.title);
      expect(notes).toEqual(["Alpha", "Beta"]);
    });
  });

  it("não mostra Sem subnotas para ramificação expandida que ficou vazia", async () => {
    localStorage.setItem("notes-core.expanded-branches", JSON.stringify(["branch-a"]));
    const controller = createController();
    dispose = controller.dispose;
    vi.mocked(api.attachmentsAt).mockResolvedValue([]);
    vi.mocked(api.treePage).mockImplementation(async (parentId) => {
      if (!parentId) return { items: [{ ...rootItem, hasChildren: false }], total: 1, hasMore: false };
      return { items: [], total: 0, hasMore: false };
    });

    await controller.tree.loadTreePage(null, true);
    await controller.tree.loadTreePage("note-a", true);

    await vi.waitFor(() => {
      const entries = controller.tree.visibleTreeEntries();
      expect(entries.map((entry) => entry.kind)).toEqual(["note"]);
      expect(entries.some((entry) => entry.kind === "status" && entry.message === "Sem subnotas")).toBe(false);
    });
  });

  it("mostra erro da coleção e permite nova tentativa", async () => {
    const controller = createController();
    dispose = controller.dispose;
    vi.mocked(api.treePage)
      .mockRejectedValueOnce(new Error("Falha na árvore"))
      .mockResolvedValueOnce({ items: [rootItem], total: 1, hasMore: false });

    await controller.tree.loadTreePage(null, true);
    expect(controller.tree.treeCollections()[ROOT_TREE_KEY]).toMatchObject({
      loading: false,
      error: "Falha na árvore",
    });
    expect(controller.message()).toBe("Falha na árvore");

    await controller.tree.loadTreePage(null, true);
    expect(controller.tree.rootNodes()).toEqual([rootItem]);
    expect(controller.tree.treeCollections()[ROOT_TREE_KEY]?.error).toBe("");
  });
});
