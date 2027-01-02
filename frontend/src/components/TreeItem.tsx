import { createSignal, Show } from "solid-js";
import { type Attachment, type TreeItem as TreeNodeData } from "../api";
import { Icon } from "./Icons";

export const ATTACHMENT_DRAG_MIME = "application/x-notes-attachment";
export const BRANCH_DRAG_MIME = "application/x-notes-branch";

export interface BranchDragPayload {
  branchId: string;
  parentId: string | null;
  position: number;
}

let activeBranchDrag: BranchDragPayload | null = null;

function readBranchPayload(transfer: DataTransfer): BranchDragPayload | null {
  const raw = transfer.getData(BRANCH_DRAG_MIME);
  if (raw) {
    try {
      const parsed = JSON.parse(raw) as Partial<BranchDragPayload>;
      if (typeof parsed.branchId === "string" && typeof parsed.position === "number") {
        return {
          branchId: parsed.branchId,
          parentId: typeof parsed.parentId === "string" ? parsed.parentId : null,
          position: parsed.position,
        };
      }
    } catch {
      // Fall back to the plain branch id below.
    }
  }
  const branchId = transfer.getData("text/plain");
  if (!branchId) return null;
  return { branchId, parentId: null, position: -1 };
}

function hasTransferType(transfer: DataTransfer, type: string): boolean {
  return Array.from(transfer.types ?? []).includes(type);
}

export interface TreeMenuAnchor {
  node: TreeNodeData;
  parentId: string | null;
  position?: number;
  siblingCount?: number;
  x: number;
  y: number;
}

export interface AttachmentMenuAnchor {
  attachment: Attachment;
  x: number;
  y: number;
}

interface Props {
  node: TreeNodeData;
  parentId: string | null;
  position: number;
  siblingCount: number;
  depth: number;
  isExpanded: boolean;
  canExpand: boolean;
  loading: boolean;
  selectedId: () => string | null;
  titleOverrides: () => Record<string, string>;
  onExpandedChange: (branchId: string, noteId: string, expanded: boolean) => void;
  onSelect: (id: string, branchId: string) => void;
  onOpenMenu: (anchor: TreeMenuAnchor) => void;
  onMoveBranch: (branchId: string, parentId: string | null, position?: number) => Promise<void>;
  onMoveAttachment: (attachmentId: string, parentId: string | null) => Promise<void>;
  onDeleteNote?: (noteId: string, noteTitle: string) => void;
  onCreateChild?: (noteId: string, branchId: string) => void;
  onLinkSelected?: (parentId: string, parentTitle: string) => Promise<void>;
}

export default function TreeItem(props: Props) {
  const nodeTitle = () => props.titleOverrides()[props.node.noteId] ?? props.node.title;
  const [dropIntent, setDropIntent] = createSignal<"before" | "inside" | "after" | null>(null);

  function resolveDropIntent(event: DragEvent, transfer: DataTransfer | null): "before" | "inside" | "after" {
    if (transfer && (hasTransferType(transfer, ATTACHMENT_DRAG_MIME) || transfer.getData(ATTACHMENT_DRAG_MIME))) {
      return "inside";
    }
    const row = event.currentTarget as HTMLElement | null;
    if (!row) return "inside";
    const rect = row.getBoundingClientRect();
    if (rect.height <= 0) return "inside";
    const ratio = (event.clientY - rect.top) / rect.height;
    if (ratio < 0.25) return "before";
    if (ratio > 0.75) return "after";
    return "inside";
  }

  function resolveDraggedBranch(transfer: DataTransfer): BranchDragPayload | null {
    return activeBranchDrag ?? readBranchPayload(transfer);
  }

  function toggle(event: MouseEvent) {
    event.stopPropagation();
    props.onExpandedChange(props.node.branchId, props.node.noteId, !props.isExpanded);
  }

  function startDrag(event: DragEvent) {
    if (!event.dataTransfer) return;
    const payload: BranchDragPayload = {
      branchId: props.node.branchId,
      parentId: props.parentId,
      position: props.position,
    };
    activeBranchDrag = payload;
    event.dataTransfer.setData("text/plain", props.node.branchId);
    event.dataTransfer.setData(BRANCH_DRAG_MIME, JSON.stringify(payload));
    event.dataTransfer.effectAllowed = "move";
  }

  function dragOverNode(event: DragEvent) {
    if (activeBranchDrag?.branchId === props.node.branchId) {
      setDropIntent(null);
      return;
    }
    event.preventDefault();
    if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
    const intent = resolveDropIntent(event, event.dataTransfer);
    if (dropIntent() !== intent) setDropIntent(intent);
  }

  function dropOnNode(event: DragEvent) {
    event.preventDefault();
    const transfer = event.dataTransfer;
    const intent = transfer ? resolveDropIntent(event, transfer) : "inside";
    setDropIntent(null);
    if (!transfer) return;
    const attachmentId = transfer.getData(ATTACHMENT_DRAG_MIME);
    if (attachmentId) {
      void props.onMoveAttachment(attachmentId, props.node.noteId);
      return;
    }
    const dragged = resolveDraggedBranch(transfer);
    activeBranchDrag = null;
    if (!dragged || dragged.branchId === props.node.branchId) return;
    if (intent === "inside") {
      void props.onMoveBranch(dragged.branchId, props.node.noteId);
      return;
    }
    const sameParent = dragged.parentId === props.parentId;
    const movingDown = sameParent && dragged.position >= 0 && dragged.position < props.position;
    const offset = movingDown ? 1 : 0;
    const position = intent === "before"
      ? Math.max(0, props.position - offset)
      : Math.max(0, props.position + 1 - offset);
    void props.onMoveBranch(dragged.branchId, props.parentId, position);
  }

  function openMenu(event: MouseEvent) {
    event.stopPropagation();
    const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
    props.onOpenMenu({
      node: props.node,
      parentId: props.parentId,
      position: props.position,
      siblingCount: props.siblingCount,
      x: rect.right,
      y: rect.bottom + 4,
    });
  }

  async function linkSelected(event: MouseEvent) {
    event.stopPropagation();
    try {
      await props.onLinkSelected?.(props.node.noteId, nodeTitle());
    } catch {
      // The App displays the API error in the editor status area.
    }
  }

  return (
    <li class="tree-item">
      <div
        class={{
          "tree-row": true,
          selected: props.selectedId() === props.node.noteId,
          "drop-target": dropIntent() === "inside",
          "drop-before": dropIntent() === "before",
          "drop-after": dropIntent() === "after",
        }}
        style={{ "--depth": props.depth }}
        data-depth={props.depth}
        draggable="true"
        onContextMenu={(event) => {
          event.preventDefault();
          event.stopPropagation();
          props.onOpenMenu({
            node: props.node,
            parentId: props.parentId,
            position: props.position,
            siblingCount: props.siblingCount,
            x: event.clientX,
            y: event.clientY,
          });
        }}
        onDragStart={startDrag}
        onDragEnd={() => {
          activeBranchDrag = null;
          setDropIntent(null);
        }}
        onDragOver={dragOverNode}
        onDragLeave={(event) => {
          const next = event.relatedTarget;
          if (!(next instanceof Node) || !event.currentTarget.contains(next)) setDropIntent(null);
        }}
        onDrop={dropOnNode}
      >
        <button
          class="tree-toggle"
          type="button"
          aria-label={props.isExpanded ? "Recolher" : "Expandir"}
          aria-expanded={props.isExpanded ? "true" : "false"}
          disabled={!props.canExpand}
          onClick={toggle}
        >
          <Show
            when={props.loading}
            fallback={
              <Show when={props.canExpand}>
                <Icon
                  name="chevron-right"
                  size={14}
                  class={props.isExpanded ? "tree-chevron expanded" : "tree-chevron"}
                />
              </Show>
            }
          >
            <span class="spinner" />
          </Show>
        </button>
        <button
          class="tree-label"
          type="button"
          onClick={() => props.onSelect(props.node.noteId, props.node.branchId)}
          title={nodeTitle()}
        >
          <span class="tree-icon">
            <Icon
              name={props.node.type === "code" ? "code" : props.node.type === "drawing" ? "drawing" : props.node.type === "spreadsheet" ? "table" : props.node.type === "mindmap" ? "mindmap" : "file-text"}
              size={14}
              class={`note-type-${props.node.type}`}
            />
          </span>
          <span class="tree-title">{nodeTitle()}</span>
        </button>
        <Show when={props.onLinkSelected && props.selectedId() && props.selectedId() !== props.node.noteId}>
          <button
            class="tree-clone"
            type="button"
            title={`Clonar a nota selecionada aqui (sem duplicar o conteúdo)`}
            aria-label={`Clonar a nota selecionada dentro de "${nodeTitle()}"`}
            onClick={linkSelected}
          >
            <Icon name="link" size={14} />
          </button>
        </Show>
        <Show when={props.onCreateChild || props.onDeleteNote}>
          <div class="tree-reorder" aria-label="Ações da nota">
            <Show when={props.onCreateChild}>
              <button
                class="tree-reorder-button" type="button" title="Nova subnota"
                aria-label={`Criar subnota em "${nodeTitle()}"`}
                draggable="false"
                onPointerDown={(event) => event.stopPropagation()}
                onClick={(event) => {
                  event.stopPropagation();
                  props.onCreateChild?.(props.node.noteId, props.node.branchId);
                }}
              ><Icon name="plus" size={12} /></button>
            </Show>
            <Show when={props.onDeleteNote}>
              <button
                class="tree-reorder-button danger" type="button" title="Excluir nota"
                aria-label={`Excluir "${nodeTitle()}"`}
                draggable="false"
                onPointerDown={(event) => event.stopPropagation()}
                onClick={(event) => {
                  event.stopPropagation();
                  props.onDeleteNote?.(props.node.noteId, nodeTitle());
                }}
              ><Icon name="trash" size={12} /></button>
            </Show>
          </div>
        </Show>
        <button
          class="tree-more"
          type="button"
          title="Ações da nota"
          aria-label={`Ações de "${nodeTitle()}"`}
          onClick={openMenu}
        >
          <Icon name="more" size={15} />
        </button>
      </div>
    </li>
  );
}
