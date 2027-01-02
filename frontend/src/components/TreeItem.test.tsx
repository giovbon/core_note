import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import TreeItem, { ATTACHMENT_DRAG_MIME } from "./TreeItem";
import type { TreeItem as TreeNodeData } from "../api";

const node: TreeNodeData = {
  branchId: "branch-1",
  noteId: "note-1",
  title: "Nota de teste",
  type: "text",
  updatedAt: "2026-12-24T12:00:00Z",
  hasChildren: true,
  hasAttachments: false,
  isCloned: false,
};

describe("TreeItem", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renders the expand, note type and actions icons", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <ul>
          <TreeItem
            node={node}
            parentId={null}
            position={0}
            siblingCount={1}
            depth={0}
            isExpanded={false}
            canExpand={true}
            loading={false}
            selectedId={() => null}
            titleOverrides={() => ({})}
            onExpandedChange={() => {}}
            onSelect={() => {}}
            onOpenMenu={() => {}}
            onMoveBranch={async () => {}}
            onMoveAttachment={async () => {}}
          />
        </ul>
      ),
      container,
    );

    const icons = Array.from(container.querySelectorAll(".tree-row svg"));
    expect(icons).toHaveLength(3);
    for (const icon of icons) {
      expect(icon.children.length).toBeGreaterThan(0);
    }
  });

  it("opens the note menu on right click and exposes note deletion without reorder arrows", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onOpenMenu = vi.fn();
    const onDeleteNote = vi.fn();
    dispose = render(() => (
      <ul><TreeItem node={node} parentId="parent" position={1} siblingCount={3} depth={0}
        isExpanded={false} canExpand={true} loading={false} selectedId={() => null}
        titleOverrides={() => ({})} onExpandedChange={() => {}} onSelect={() => {}}
        onOpenMenu={onOpenMenu} onMoveBranch={async () => {}} onMoveAttachment={async () => {}}
        onDeleteNote={onDeleteNote}
      /></ul>
    ), container);
    const row = container.querySelector(".tree-row")!;
    const event = new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 50, clientY: 70 });
    expect(row.dispatchEvent(event)).toBe(false);
    expect(onOpenMenu).toHaveBeenCalledWith(expect.objectContaining({ node, parentId: "parent", x: 50, y: 70 }));
    expect(container.querySelector('button[title="Mover para cima"]')).toBeNull();
    expect(container.querySelector('button[title="Mover para baixo"]')).toBeNull();
    container.querySelector<HTMLButtonElement>('[aria-label*="Excluir"]')!.click();
    expect(onDeleteNote).toHaveBeenCalledWith("note-1", "Nota de teste");
  });

  it("cria uma subnota pelo botão de mais ao lado da lixeira", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onCreateChild = vi.fn();
    dispose = render(() => (
      <ul><TreeItem node={node} parentId="parent" position={1} siblingCount={3} depth={0}
        isExpanded={false} canExpand={true} loading={false} selectedId={() => null}
        titleOverrides={() => ({})} onExpandedChange={() => {}} onSelect={() => {}}
        onOpenMenu={() => {}} onMoveBranch={async () => {}} onMoveAttachment={async () => {}}
        onCreateChild={onCreateChild}
      /></ul>
    ), container);
    const addButton = container.querySelector<HTMLButtonElement>('button[title="Nova subnota"]');
    expect(addButton).not.toBeNull();
    expect(addButton!.getAttribute("aria-label")).toBe('Criar subnota em "Nota de teste"');
    addButton!.click();
    expect(onCreateChild).toHaveBeenCalledWith("note-1", "branch-1");
  });

  it("shows a clone action when another note is selected", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onLinkSelected = vi.fn(async () => {});
    dispose = render(
      () => (
        <ul>
          <TreeItem
            node={node}
            parentId={null}
            position={0}
            siblingCount={1}
            depth={0}
            isExpanded={false}
            canExpand={true}
            loading={false}
            selectedId={() => "other-note"}
            titleOverrides={() => ({})}
            onExpandedChange={() => {}}
            onSelect={() => {}}
            onOpenMenu={() => {}}
            onMoveBranch={async () => {}}
            onMoveAttachment={async () => {}}
            onLinkSelected={onLinkSelected}
          />
        </ul>
      ),
      container,
    );

    const cloneButton = container.querySelector<HTMLButtonElement>(".tree-clone");
    expect(cloneButton).not.toBeNull();
    cloneButton!.click();
    expect(onLinkSelected).toHaveBeenCalledWith("note-1", "Nota de teste");
  });

  it("reordena irmãos ao soltar antes ou depois e mantém a ação de tornar filha", async () => {
    const otherNode: TreeNodeData = { ...node, branchId: "branch-2", noteId: "note-2", title: "Outra nota" };
    container = document.createElement("div");
    document.body.appendChild(container);
    const onMoveBranch = vi.fn(async () => {});
    const onMoveAttachment = vi.fn(async () => {});
    dispose = render(() => (
      <ul>
        <TreeItem node={node} parentId={null} position={0} siblingCount={2} depth={0}
          isExpanded={false} canExpand={true} loading={false} selectedId={() => null}
          titleOverrides={() => ({})} onExpandedChange={() => {}} onSelect={() => {}}
          onOpenMenu={() => {}} onMoveBranch={onMoveBranch} onMoveAttachment={onMoveAttachment}
        />
        <TreeItem node={otherNode} parentId={null} position={1} siblingCount={2} depth={0}
          isExpanded={false} canExpand={true} loading={false} selectedId={() => null}
          titleOverrides={() => ({})} onExpandedChange={() => {}} onSelect={() => {}}
          onOpenMenu={() => {}} onMoveBranch={onMoveBranch} onMoveAttachment={onMoveAttachment}
        />
      </ul>
    ), container);

    const rows = Array.from(container.querySelectorAll<HTMLElement>(".tree-row"));
    const [sourceRow, targetRow] = rows;
    const data = new Map<string, string>();
    const transfer = {
      effectAllowed: "none",
      dropEffect: "none",
      get types() { return Array.from(data.keys()); },
      setData: (type: string, value: string) => { data.set(type, value); },
      getData: (type: string) => data.get(type) ?? "",
    };
    const dispatchDrag = (element: HTMLElement, type: string, clientY = 0) => {
      const event = new MouseEvent(type, { bubbles: true, cancelable: true, clientY });
      Object.defineProperty(event, "dataTransfer", { value: transfer });
      element.dispatchEvent(event);
    };
    vi.spyOn(targetRow, "getBoundingClientRect").mockReturnValue({
      top: 100, bottom: 132, height: 32, left: 0, right: 200, width: 200, x: 0, y: 100, toJSON: () => ({}),
    } as DOMRect);

    dispatchDrag(sourceRow, "dragstart");
    dispatchDrag(targetRow, "drop", 130);
    expect(onMoveBranch).toHaveBeenLastCalledWith("branch-1", null, 1);

    dispatchDrag(sourceRow, "dragstart");
    dispatchDrag(targetRow, "drop", 116);
    expect(onMoveBranch).toHaveBeenLastCalledWith("branch-1", "note-2");

    dispatchDrag(sourceRow, "dragstart");
    const beforeEvent = new MouseEvent("dragover", { bubbles: true, cancelable: true, clientY: 101 });
    Object.defineProperty(beforeEvent, "dataTransfer", { value: transfer });
    targetRow.dispatchEvent(beforeEvent);
    await Promise.resolve();
    expect(targetRow.classList.contains("drop-before")).toBe(true);
    dispatchDrag(targetRow, "drop", 101);
    expect(onMoveBranch).toHaveBeenLastCalledWith("branch-1", null, 0);
  });

  it("mantém o arraste de anexo como filho da nota de destino", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onMoveAttachment = vi.fn(async () => {});
    dispose = render(() => (
      <ul>
        <TreeItem node={node} parentId={null} position={0} siblingCount={1} depth={0}
          isExpanded={false} canExpand={true} loading={false} selectedId={() => null}
          titleOverrides={() => ({})} onExpandedChange={() => {}} onSelect={() => {}}
          onOpenMenu={() => {}} onMoveBranch={async () => {}} onMoveAttachment={onMoveAttachment}
        />
      </ul>
    ), container);
    const row = container.querySelector<HTMLElement>(".tree-row")!;
    const event = new MouseEvent("drop", { bubbles: true, cancelable: true, clientY: 0 });
    const data = new Map<string, string>([[ATTACHMENT_DRAG_MIME, "attachment-1"]]);
    Object.defineProperty(event, "dataTransfer", {
      value: {
        types: [ATTACHMENT_DRAG_MIME],
        getData: (type: string) => data.get(type) ?? "",
      },
    });
    row.dispatchEvent(event);
    expect(onMoveAttachment).toHaveBeenCalledWith("attachment-1", "note-1");
  });
});
