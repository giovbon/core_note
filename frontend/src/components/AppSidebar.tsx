import { For, Show, type Accessor } from "solid-js";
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
                  <For each={props.treeWindow().items}>
                    {(entry) => entry.kind === "note" ? (
                      <TreeItem
                        node={entry.node}
                        parentId={entry.parentId}
                        position={entry.position}
                        siblingCount={entry.siblingCount}
                        depth={entry.depth}
                        isExpanded={props.expandedBranches().has(entry.node.branchId)}
                        canExpand={entry.node.hasChildren || entry.node.hasAttachments || (props.treeCollections()[entry.node.noteId]?.total ?? 0) > 0}
                        loading={props.treeCollections()[entry.node.noteId]?.loading ?? false}
                        selectedId={() => props.selectedBranchId() === entry.node.branchId ? props.selectedId() : null}
                        titleOverrides={props.titleOverrides}
                        onExpandedChange={props.toggleTreeBranch}
                        onSelect={(id, branchId) => void props.openNote(id, branchId)}
                        onOpenMenu={props.setTreeMenu}
                        onMoveBranch={props.moveBranch}
                        onMoveAttachment={(attachmentId, parentId) => props.moveAttachment(attachmentId, parentId)}
                        onDeleteNote={props.requestDeleteNote}
                        onLinkSelected={props.linkSelectedNote}
                      />
                    ) : entry.kind === "attachment" ? (
                      <li class="tree-item">
                        <div
                          class={`tree-row attachment-row${props.selectedAttachment()?.id === entry.attachment.id ? " selected" : ""}`}
                          style={{ "--depth": entry.depth }}
                          data-depth={entry.depth}
                          draggable="true"
                          onContextMenu={(event) => {
                            event.preventDefault();
                            event.stopPropagation();
                            props.setAttachmentMenu({
                              attachment: entry.attachment,
                              x: event.clientX,
                              y: event.clientY,
                            });
                          }}
                          onDragStart={(event) => {
                            if (!event.dataTransfer) return;
                            event.dataTransfer.setData(ATTACHMENT_DRAG_MIME, entry.attachment.id);
                            event.dataTransfer.effectAllowed = "move";
                          }}
                        >
                          <span class="tree-toggle-spacer" aria-hidden="true" />
                          <button
                            class="tree-label"
                            type="button"
                            title={`${entry.attachment.fileName} — arraste para mover entre notas`}
                            onClick={() => {
                              props.setAttachmentMenu(null);
                              void props.openAttachment(entry.attachment);
                            }}
                          >
                            <span class="tree-icon attachment-icon"><Icon name={props.attachmentIcon(entry.attachment)} size={14} /></span>
                            <span class="tree-title">{entry.attachment.fileName}</span>
                          </button>
                          <div class="tree-reorder" aria-label="Reordenar anexo">
                            <button
                              class="tree-reorder-button" type="button" title="Mover para cima"
                              aria-label={`Mover "${entry.attachment.fileName}" para cima`}
                              disabled={entry.position <= 0}
                              draggable="false"
                              onPointerDown={(event) => event.stopPropagation()}
                              onClick={(event) => {
                                event.stopPropagation();
                                if (entry.position > 0) {
                                  void props.moveAttachment(entry.attachment.id, entry.attachment.parentId ?? null, entry.position - 1);
                                }
                              }}
                            ><Icon name="arrow-up" size={12} /></button>
                            <button
                              class="tree-reorder-button" type="button" title="Mover para baixo"
                              aria-label={`Mover "${entry.attachment.fileName}" para baixo`}
                              disabled={entry.position >= entry.siblingCount - 1}
                              draggable="false"
                              onPointerDown={(event) => event.stopPropagation()}
                              onClick={(event) => {
                                event.stopPropagation();
                                if (entry.position < entry.siblingCount - 1) {
                                  void props.moveAttachment(entry.attachment.id, entry.attachment.parentId ?? null, entry.position + 1);
                                }
                              }}
                            ><Icon name="arrow-down" size={12} /></button>
                            <button
                              class="tree-reorder-button danger" type="button" title="Excluir anexo"
                              aria-label={`Excluir o anexo "${entry.attachment.fileName}"`}
                              draggable="false"
                              onPointerDown={(event) => event.stopPropagation()}
                              onClick={(event) => {
                                event.stopPropagation();
                                props.requestDeleteAttachment(entry.attachment);
                              }}
                            ><Icon name="trash" size={12} /></button>
                          </div>
                          <button
                            class="tree-more"
                            type="button"
                            title="Ações do anexo"
                            aria-label={`Ações de "${entry.attachment.fileName}"`}
                            onClick={(event) => {
                              event.stopPropagation();
                              const rect = event.currentTarget.getBoundingClientRect();
                              props.setAttachmentMenu({
                                attachment: entry.attachment,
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
                        class={entry.retryParentId !== undefined ? "tree-status clickable" : "tree-status"}
                        style={{ "--depth": entry.depth }}
                        data-depth={entry.depth}
                        onClick={entry.retryParentId !== undefined ? () => props.retryTreeCollection(entry.retryParentId ?? null) : undefined}
                        role={entry.retryParentId !== undefined ? "button" : undefined}
                        tabindex={entry.retryParentId !== undefined ? 0 : undefined}
                        onKeyDown={entry.retryParentId !== undefined ? (event) => {
                          if (event.key === "Enter" || event.key === " ") {
                            event.preventDefault();
                            props.retryTreeCollection(entry.retryParentId ?? null);
                          }
                        } : undefined}
                      >{entry.message}</li>
                    )}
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
