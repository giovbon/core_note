import { createSignal, For, Show, type Accessor } from "solid-js";
import type { Attachment, TaskItem } from "../api";
import type { FlatTreeEntry, IsolatedTreeRoot, TreeCollection } from "../hooks/useNoteTree";
import { SIDEBAR_MAX_WIDTH, SIDEBAR_MIN_WIDTH, type SidebarMode } from "../hooks/useSidebarLayout";
import { Icon, type IconName } from "./Icons";
import LimboPanel from "./LimboPanel";
import type { SearchSession } from "./SearchWorkspace";
import TaskPanel from "./TaskPanel";
import TreeItem, { ATTACHMENT_DRAG_MIME, type AttachmentMenuAnchor, type TreeMenuAnchor } from "./TreeItem";

export interface TreeWindow {
  items: FlatTreeEntry[];
  before: number;
  after: number;
}

const ATTACHMENT_DRAG_META_MIME = "application/x-notes-attachment-meta";

interface AttachmentDragPayload {
  attachmentId: string;
  parentId: string | null;
  position: number;
}

let activeAttachmentDrag: AttachmentDragPayload | null = null;

function readAttachmentDrag(transfer: DataTransfer): AttachmentDragPayload | null {
  const raw = transfer.getData(ATTACHMENT_DRAG_META_MIME);
  if (raw) {
    try {
      const parsed = JSON.parse(raw) as Partial<AttachmentDragPayload>;
      if (typeof parsed.attachmentId === "string" && typeof parsed.position === "number") {
        return {
          attachmentId: parsed.attachmentId,
          parentId: typeof parsed.parentId === "string" ? parsed.parentId : null,
          position: parsed.position,
        };
      }
    } catch {
      // Fall back to the payload kept while the drag is active.
    }
  }
  if (activeAttachmentDrag) return activeAttachmentDrag;
  const attachmentId = transfer.getData(ATTACHMENT_DRAG_MIME);
  if (!attachmentId) return null;
  return { attachmentId, parentId: null, position: -1 };
}

interface AppSidebarProps {
  sidebarCollapsed: Accessor<boolean>;
  sidebarWidth: Accessor<number>;
  sidebarMode: Accessor<SidebarMode>;
  activeSearchId: Accessor<string | null>;
  searchSessions: Accessor<SearchSession[]>;
  tasks: Accessor<TaskItem[]>;
  tasksLoading: Accessor<boolean>;
  tasksError: Accessor<string>;
  busy: Accessor<boolean>;
  treeWindow: Accessor<TreeWindow>;
  treeCollections: Accessor<Record<string, TreeCollection>>;
  expandedBranches: Accessor<Set<string>>;
  isolatedRoot: Accessor<IsolatedTreeRoot | null>;
  onExitIsolation: () => void;
  selectedId: Accessor<string | null>;
  selectedBranchId: Accessor<string | null>;
  selectedAttachment: Accessor<Attachment | null>;
  titleOverrides: Accessor<Record<string, string>>;
  toggleSidebar: () => void;
  startSidebarResize: (event: PointerEvent) => void;
  handleResizerKeyDown: (event: KeyboardEvent) => void;
  onSelectMode: (mode: SidebarMode) => void;
  onNewNote: () => void;
  onRefreshTasks: () => void;
  attachTreeViewport: (viewport: HTMLDivElement) => void;
  handleTreeScroll: (event: Event) => void;
  dropBranchOnRoot: (event: DragEvent) => void;
  toggleTreeBranch: (branchId: string, noteId: string, expanded: boolean) => void;
  openNote: (id: string, branchId?: string) => Promise<void>;
  setTreeMenu: (anchor: TreeMenuAnchor | null) => void;
  setAttachmentMenu: (anchor: AttachmentMenuAnchor | null) => void;
  moveBranch: (branchId: string, parentId: string | null, position?: number) => Promise<void>;
  moveAttachment: (attachmentId: string, parentId: string | null, position?: number) => Promise<void>;
  requestDeleteNote: (noteId: string, noteTitle: string) => void;
  createTreeChild: (noteId: string, branchId: string) => void;
  linkSelectedNote: (parentId: string, parentTitle: string) => Promise<void>;
  retryTreeCollection: (parentId: string | null) => void;
  openAttachment: (attachment: Attachment) => Promise<void>;
  requestDeleteAttachment: (attachment: Attachment) => void;
  attachmentIcon: (attachment: Attachment) => IconName;
  refreshAfterLimboRestore: (noteId: string, includeDescendants: boolean, restored: number) => Promise<void>;
  taskExcerptParts: (task: TaskItem) => { text: string; marker?: boolean }[];
  openTask: (task: TaskItem) => Promise<void>;
  selectSearchSession: (id: string) => void;
  closeSearchSession: (id: string) => void;
}

export default function AppSidebar(props: AppSidebarProps) {
  const [attachmentDropTarget, setAttachmentDropTarget] = createSignal<{ id: string; intent: "before" | "after" } | null>(null);
  const isolatedTitle = () => {
    const isolated = props.isolatedRoot();
    if (!isolated) return "";
    return props.titleOverrides()[isolated.node.noteId] ?? isolated.node.title;
  };

  return (
    <>
      <Show when={!props.sidebarCollapsed()}>
        <button class="mobile-sidebar-backdrop" type="button" aria-label="Fechar navegação" onClick={props.toggleSidebar} />
      </Show>
      <Show when={!props.sidebarCollapsed()}>
        <aside id="workspace-sidebar" class="sidebar" style={{ width: `${props.sidebarWidth()}px`, flex: `0 0 ${props.sidebarWidth()}px` }}>
          <div class="sidebar-head">
            <div class="sidebar-heading">
              <div class="sidebar-mode-switch" role="tablist" aria-label="Modo da barra lateral" data-mode={props.sidebarMode()}>
                <button type="button" role="tab" aria-selected={props.sidebarMode() === "notes" ? "true" : "false"} class={props.sidebarMode() === "notes" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => props.onSelectMode("notes")}>Notas</button>
                <button type="button" role="tab" aria-selected={props.sidebarMode() === "search" ? "true" : "false"} class={props.sidebarMode() === "search" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => props.onSelectMode("search")}>Pesquisas</button>
                <button type="button" role="tab" aria-selected={props.sidebarMode() === "tasks" ? "true" : "false"} class={props.sidebarMode() === "tasks" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => props.onSelectMode("tasks")}>Tarefas</button>
                <button type="button" role="tab" aria-selected={props.sidebarMode() === "limbo" ? "true" : "false"} class={props.sidebarMode() === "limbo" ? "sidebar-mode-tab active" : "sidebar-mode-tab"}
                  onClick={() => props.onSelectMode("limbo")}>Limbo</button>
              </div>
              <Show when={props.sidebarMode() === "notes"}>
                <button class="icon-button" type="button" title="Nova nota" aria-label="Nova nota" disabled={props.busy()} onClick={props.onNewNote}>
                  <Icon name="plus" size={15} />
                </button>
              </Show>
              <Show when={props.sidebarMode() === "tasks"}>
                <button class="icon-button" type="button" title="Atualizar tarefas" aria-label="Atualizar tarefas" disabled={props.tasksLoading()} onClick={props.onRefreshTasks}>
                  <Icon name="restore" size={15} />
                </button>
              </Show>
            </div>
          </div>

          <Show when={props.sidebarMode() === "search"} fallback={<>
            <Show when={props.sidebarMode() === "tasks"} fallback={<>
              <Show when={props.sidebarMode() === "limbo"} fallback={<>
              <Show when={props.isolatedRoot()} fallback={
                <div
                  class="section-caption tree-root-target"
                  onDragOver={(event) => event.preventDefault()}
                  onDrop={props.dropBranchOnRoot}
                  title="Solte uma nota ou anexo aqui para mover para a raiz"
                >
                  Notas
                  <span class="tree-root-drop-hint">solte para mover à raiz</span>
                </div>
              }>
                <div class="tree-isolation-banner" role="status" aria-live="polite">
                  <div class="tree-isolation-head">
                    <span class="tree-isolation-label">
                      <Icon name="isolate" size={12} />
                      <span>Modo isolado</span>
                    </span>
                    <button
                      class="tree-isolation-exit"
                      type="button"
                      title="Voltar a mostrar todas as notas"
                      onClick={props.onExitIsolation}
                    >
                      <Icon name="x" size={11} />
                      <span>Mostrar todas as notas</span>
                    </button>
                  </div>
                  <span class="tree-isolation-title" title={isolatedTitle()}>{isolatedTitle()}</span>
                </div>
              </Show>
              <div
                class={props.isolatedRoot() ? "tree-viewport isolated" : "tree-viewport"}
                data-isolated={props.isolatedRoot() ? "true" : undefined}
                ref={props.attachTreeViewport}
                onScroll={props.handleTreeScroll}
              >
                <div class="tree-window-spacer" style={{ height: `${props.treeWindow().before}px` }} aria-hidden="true" />
                <ul class="tree-root">
                  <For each={props.treeWindow().items} keyed={(entry) => entry.key}>
                    {(entryAccessor) => {
                      const entry = entryAccessor;
                      const note = () => {
                        const current = entry();
                        return current.kind === "note" ? current : null;
                      };
                      const attachment = () => {
                        const current = entry();
                        return current.kind === "attachment" ? current : null;
                      };
                      const status = () => {
                        const current = entry();
                        return current.kind === "status" ? current : null;
                      };
                      return note() ? (
                      <TreeItem
                        node={note()!.node}
                        parentId={note()!.parentId}
                        position={note()!.position}
                        siblingCount={note()!.siblingCount}
                        depth={note()!.depth}
                        isExpanded={props.expandedBranches().has(note()!.node.branchId)}
                        canExpand={note()!.node.hasChildren || note()!.node.hasAttachments || (props.treeCollections()[note()!.node.noteId]?.total ?? 0) > 0}
                        loading={props.treeCollections()[note()!.node.noteId]?.loading ?? false}
                        selectedId={() => props.selectedBranchId() === note()!.node.branchId ? props.selectedId() : null}
                        titleOverrides={props.titleOverrides}
                        onExpandedChange={props.toggleTreeBranch}
                        onSelect={(id, branchId) => void props.openNote(id, branchId)}
                        onOpenMenu={props.setTreeMenu}
                        onMoveBranch={props.moveBranch}
                        onMoveAttachment={(attachmentId, parentId) => props.moveAttachment(attachmentId, parentId)}
                        onDeleteNote={props.requestDeleteNote}
                        onCreateChild={props.createTreeChild}
                        onLinkSelected={props.linkSelectedNote}
                      />
                    ) : attachment() ? (
                      <li class="tree-item">
                        <div
                          class={{
                            "tree-row": true,
                            "attachment-row": true,
                            selected: props.selectedAttachment()?.id === attachment()!.attachment.id,
                            "drop-before": attachmentDropTarget()?.id === attachment()!.attachment.id && attachmentDropTarget()?.intent === "before",
                            "drop-after": attachmentDropTarget()?.id === attachment()!.attachment.id && attachmentDropTarget()?.intent === "after",
                          }}
                          style={{ "--depth": attachment()!.depth }}
                          data-depth={attachment()!.depth}
                          draggable="true"
                          onContextMenu={(event) => {
                            event.preventDefault();
                            event.stopPropagation();
                            props.setAttachmentMenu({
                              attachment: attachment()!.attachment,
                              x: event.clientX,
                              y: event.clientY,
                            });
                          }}
                          onDragStart={(event) => {
                            if (!event.dataTransfer) return;
                            const payload: AttachmentDragPayload = {
                              attachmentId: attachment()!.attachment.id,
                              parentId: attachment()!.attachment.parentId ?? null,
                              position: attachment()!.position,
                            };
                            activeAttachmentDrag = payload;
                            event.dataTransfer.setData(ATTACHMENT_DRAG_MIME, attachment()!.attachment.id);
                            event.dataTransfer.setData(ATTACHMENT_DRAG_META_MIME, JSON.stringify(payload));
                            event.dataTransfer.effectAllowed = "move";
                          }}
                          onDragEnd={() => {
                            activeAttachmentDrag = null;
                            setAttachmentDropTarget(null);
                          }}
                          onDragOver={(event) => {
                            if (activeAttachmentDrag?.attachmentId === attachment()!.attachment.id) {
                              setAttachmentDropTarget(null);
                              return;
                            }
                            const transfer = event.dataTransfer;
                            if (!transfer) return;
                            const types = Array.from(transfer.types ?? []);
                            if (!activeAttachmentDrag && !types.includes(ATTACHMENT_DRAG_MIME)) return;
                            event.preventDefault();
                            transfer.dropEffect = "move";
                            const rect = event.currentTarget.getBoundingClientRect();
                            const ratio = rect.height > 0 ? (event.clientY - rect.top) / rect.height : 0.5;
                            const intent = ratio < 0.5 ? "before" : "after";
                            const current = attachmentDropTarget();
                            if (!current || current.id !== attachment()!.attachment.id || current.intent !== intent) {
                              setAttachmentDropTarget({ id: attachment()!.attachment.id, intent });
                            }
                          }}
                          onDragLeave={(event) => {
                            const next = event.relatedTarget;
                            if (!(next instanceof Node) || !event.currentTarget.contains(next)) {
                              if (attachmentDropTarget()?.id === attachment()!.attachment.id) setAttachmentDropTarget(null);
                            }
                          }}
                          onDrop={(event) => {
                            event.preventDefault();
                            const transfer = event.dataTransfer;
                            const dragged = transfer ? readAttachmentDrag(transfer) : activeAttachmentDrag;
                            activeAttachmentDrag = null;
                            setAttachmentDropTarget(null);
                            if (!dragged) return;
                            if (dragged.attachmentId === attachment()!.attachment.id) return;
                            const rect = event.currentTarget.getBoundingClientRect();
                            const ratio = rect.height > 0 ? (event.clientY - rect.top) / rect.height : 0.5;
                            const intent = ratio < 0.5 ? "before" : "after";
                            const targetParentId = attachment()!.attachment.parentId ?? null;
                            const sameParent = dragged.parentId === targetParentId;
                            const movingDown = sameParent && dragged.position >= 0 && dragged.position < attachment()!.position;
                            const offset = movingDown ? 1 : 0;
                            const position = intent === "before"
                              ? Math.max(0, attachment()!.position - offset)
                              : Math.max(0, attachment()!.position + 1 - offset);
                            void props.moveAttachment(dragged.attachmentId, targetParentId, position);
                          }}
                        >
                          <span class="tree-toggle-spacer" aria-hidden="true" />
                          <button
                            class="tree-label"
                            type="button"
                            title={`${attachment()!.attachment.fileName} — arraste para mover entre notas`}
                            onClick={() => {
                              props.setAttachmentMenu(null);
                              void props.openAttachment(attachment()!.attachment);
                            }}
                          >
                            <span class="tree-icon attachment-icon"><Icon name={props.attachmentIcon(attachment()!.attachment)} size={14} /></span>
                            <span class="tree-title">{attachment()!.attachment.fileName}</span>
                          </button>
                          <div class="tree-reorder" aria-label="Ações do anexo">
                            <button
                              class="tree-reorder-button danger" type="button" title="Excluir anexo"
                              aria-label={`Excluir o anexo "${attachment()!.attachment.fileName}"`}
                              draggable="false"
                              onPointerDown={(event) => event.stopPropagation()}
                              onClick={(event) => {
                                event.stopPropagation();
                                props.requestDeleteAttachment(attachment()!.attachment);
                              }}
                            ><Icon name="trash" size={12} /></button>
                          </div>
                          <button
                            class="tree-more"
                            type="button"
                            title="Ações do anexo"
                            aria-label={`Ações de "${attachment()!.attachment.fileName}"`}
                            onClick={(event) => {
                              event.stopPropagation();
                              const rect = event.currentTarget.getBoundingClientRect();
                              props.setAttachmentMenu({
                                attachment: attachment()!.attachment,
                                x: rect.right,
                                y: rect.bottom + 4,
                              });
                            }}
                          >
                            <Icon name="more" size={15} />
                          </button>
                        </div>
                      </li>
                    ) : (
                      <li
                        class={status()!.retryParentId !== undefined ? "tree-status clickable" : "tree-status"}
                        style={{ "--depth": status()!.depth }}
                        data-depth={status()!.depth}
                        onClick={status()!.retryParentId !== undefined ? () => props.retryTreeCollection(status()!.retryParentId ?? null) : undefined}
                        role={status()!.retryParentId !== undefined ? "button" : undefined}
                        tabindex={status()!.retryParentId !== undefined ? 0 : undefined}
                        onKeyDown={status()!.retryParentId !== undefined ? (event) => {
                          if (event.key === "Enter" || event.key === " ") {
                            event.preventDefault();
                            props.retryTreeCollection(status()!.retryParentId ?? null);
                          }
                        } : undefined}
                      >{status()!.message}</li>
                    );
                    }}
                  </For>
                </ul>
                <div class="tree-window-spacer" style={{ height: `${props.treeWindow().after}px` }} aria-hidden="true" />
              </div>
              </>}>
                <LimboPanel onRestored={props.refreshAfterLimboRestore} />
              </Show>
            </>
          }>
            <TaskPanel tasks={props.tasks} loading={props.tasksLoading} error={props.tasksError} getExcerptParts={props.taskExcerptParts} onOpenTask={(task) => void props.openTask(task)} />
          </Show>
          </>
          }>
            <div class="search-session-list">
              <Show when={props.searchSessions().length > 0} fallback={
                <p class="search-session-empty">Suas consultas aparecerão aqui.</p>
              }>
                <For each={props.searchSessions()}>
                  {(session) => (
                    <div class={props.activeSearchId() === session.id ? "search-session active" : "search-session"}>
                      <button type="button" class="search-session-select" title={session.query} onClick={() => props.selectSearchSession(session.id)}>
                        <Icon name="search" size={14} />
                        <span>{session.query}</span>
                        <small>{session.loading ? "…" : session.response?.total ?? (session.error ? "!" : "")}</small>
                      </button>
                      <button type="button" class="search-session-close" aria-label={`Fechar pesquisa ${session.query}`} title="Fechar pesquisa" onClick={() => props.closeSearchSession(session.id)}>
                        <Icon name="x" size={13} />
                      </button>
                    </div>
                  )}
                </For>
              </Show>
            </div>
          </Show>
        </aside>
      </Show>
      <Show when={!props.sidebarCollapsed()}>
        <div
          class="sidebar-resizer"
          role="separator"
          aria-orientation="vertical"
          aria-label="Redimensionar barra lateral"
          aria-valuemin={SIDEBAR_MIN_WIDTH}
          aria-valuemax={SIDEBAR_MAX_WIDTH}
          aria-valuenow={props.sidebarWidth()}
          tabindex="0"
          title="Arraste para redimensionar"
          onPointerDown={props.startSidebarResize}
          onKeyDown={props.handleResizerKeyDown}
        />
      </Show>
    </>
  );
}
