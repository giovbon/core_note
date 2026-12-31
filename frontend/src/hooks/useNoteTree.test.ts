import { createRoot, createSignal } from "solid-js";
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
