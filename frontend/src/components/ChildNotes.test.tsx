import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createSignal } from "solid-js";
import { render } from "@solidjs/web";
import ChildNotes from "./ChildNotes";
import { api, type Attachment, type TreeItem } from "../api";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      noteView: vi.fn(),
      setNoteView: vi.fn(),
      treePage: vi.fn(),
      attachmentsAt: vi.fn(),
    },
  };
});

const UPDATED_AT = "2026-12-24T12:00:00Z";

const firstChild: TreeItem = {
  branchId: "branch-1",
  noteId: "child-1",
  title: "Primeira filha",
  type: "text",
  updatedAt: UPDATED_AT,
  hasChildren: false,
  hasAttachments: false,
  isCloned: false,
  preview: "prévia 1",
};

const secondChild: TreeItem = {
  branchId: "branch-2",
  noteId: "child-2",
  title: "Segunda filha",
  type: "text",
  updatedAt: UPDATED_AT,
  hasChildren: false,
  hasAttachments: false,
  isCloned: false,
  preview: "prévia 2",
};

const attachment: Attachment = {
  id: "attachment-1",
  noteId: "parent",
  parentId: "parent",
  sha256: "abc",
  fileName: "arquivo.txt",
  mediaType: "text/plain",
  size: 2048,
  createdAt: UPDATED_AT,
};

describe("ChildNotes", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.noteView).mockResolvedValue({ view: "grid" });
    vi.mocked(api.setNoteView).mockImplementation(async (_id, view) => ({ view }));
    vi.mocked(api.treePage).mockResolvedValue({ items: [firstChild, secondChild], total: 2, hasMore: false });
    vi.mocked(api.attachmentsAt).mockResolvedValue([attachment]);
  });

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  async function renderChildNotes(onOpen = vi.fn()) {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => <ChildNotes id="parent" onOpen={onOpen} />, container);
    await vi.waitFor(() => {
      expect(container!.querySelector(".child-notes-items")).not.toBeNull();
    });
    return container;
  }

  it("carrega visualização, notas, prévias e anexos e alterna para lista", async () => {
    const onOpen = vi.fn();
    const root = await renderChildNotes(onOpen);

    expect(root.querySelector(".child-notes-items")?.classList.contains("child-view-grid")).toBe(true);
    expect(root.querySelector(".child-notes")?.textContent).toContain("(2)");
    expect(root.querySelectorAll(".child-note-preview")).toHaveLength(2);
    expect(root.querySelectorAll(".child-note-title")[0]?.textContent).toBe("Primeira filha");
    expect(root.querySelector(".child-note-meta")?.textContent).toContain("Anexo");
    expect(api.treePage).toHaveBeenCalledWith("parent", 50, 0, true);
    expect(api.attachmentsAt).toHaveBeenCalledWith("parent");
    expect(api.noteView).toHaveBeenCalledWith("parent");

    root.querySelector<HTMLButtonElement>(".child-note")!.click();
    expect(onOpen).toHaveBeenCalledWith("child-1");

    const listButton = Array.from(root.querySelectorAll<HTMLButtonElement>(".child-view-switch button")).find((button) => button.textContent === "Lista")!;
    listButton.click();
    await vi.waitFor(() => {
      expect(root.querySelector(".child-notes-items")?.classList.contains("child-view-list")).toBe(true);
    });
    expect(api.setNoteView).toHaveBeenCalledWith("parent", "list");
    expect(root.querySelectorAll(".child-note-preview")).toHaveLength(0);
  });

  it("atualiza título via override sem recarregar notas filhas", async () => {
    const [overrides, setOverrides] = createSignal<Record<string, string>>({});
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => <ChildNotes id="parent" titleOverrides={() => overrides()} onOpen={() => {}} />, container);
    await vi.waitFor(() => {
      expect(container!.querySelectorAll(".child-note-title")[0]?.textContent).toBe("Primeira filha");
    });

    const treeCalls = vi.mocked(api.treePage).mock.calls.length;
    const viewCalls = vi.mocked(api.noteView).mock.calls.length;
    const attachmentCalls = vi.mocked(api.attachmentsAt).mock.calls.length;

    setOverrides({ "child-1": "Primeira renomeada" });
    await vi.waitFor(() => {
      expect(container!.querySelectorAll(".child-note-title")[0]?.textContent).toBe("Primeira renomeada");
    });

    expect(vi.mocked(api.treePage).mock.calls.length).toBe(treeCalls);
    expect(vi.mocked(api.noteView).mock.calls.length).toBe(viewCalls);
    expect(vi.mocked(api.attachmentsAt).mock.calls.length).toBe(attachmentCalls);
  });

  it("carrega a próxima página ao clicar em Carregar mais", async () => {
    vi.mocked(api.treePage)
      .mockResolvedValueOnce({ items: [firstChild], total: 2, hasMore: true })
      .mockResolvedValueOnce({ items: [secondChild], total: 2, hasMore: false });
    const root = await renderChildNotes();

    expect(root.querySelectorAll(".child-note-title")).toHaveLength(2);
    const moreButton = Array.from(root.querySelectorAll<HTMLButtonElement>("button")).find((button) => button.textContent?.includes("Carregar mais"));
    expect(moreButton).toBeTruthy();
    moreButton!.click();

    await vi.waitFor(() => {
      expect(api.treePage).toHaveBeenCalledWith("parent", 50, 1, true);
      expect(root.querySelectorAll(".child-note-title")[1]?.textContent).toBe("Segunda filha");
    });
    expect(Array.from(root.querySelectorAll<HTMLButtonElement>("button")).some((button) => button.textContent?.includes("Carregar mais"))).toBe(false);
  });

  it("exibe erro e permite tentar novamente", async () => {
    vi.mocked(api.treePage)
      .mockRejectedValueOnce(new Error("Falha ao consultar"))
      .mockResolvedValueOnce({ items: [firstChild], total: 1, hasMore: false });
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => <ChildNotes id="parent" onOpen={() => {}} />, container);
    const root = container;

    await vi.waitFor(() => {
      expect(root.querySelector('[role="alert"]')?.textContent).toContain("Falha ao consultar");
    });
    const retryButton = root.querySelector<HTMLButtonElement>('[role="alert"] button')!;
    retryButton.click();
    await vi.waitFor(() => {
      expect(root.querySelector(".child-note-title")?.textContent).toBe("Primeira filha");
    });
    expect(root.querySelector('[role="alert"]')).toBeNull();
  });
});
