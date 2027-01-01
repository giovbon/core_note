import { createMemo, createSignal, flush, For, onSettled, Show } from "solid-js";
import { api, type TreeItem } from "../api";
import { Icon, type IconName } from "./Icons";
import ConfirmDialog from "./ConfirmDialog";

const ROOT_KEY = "__limbo_root__";
const PAGE_SIZE = 200;

interface LimboCollection {
  items: TreeItem[];
  total: number;
  loaded: boolean;
  loading: boolean;
  error: string;
}

type LimboEntry =
  | { kind: "note"; key: string; node: TreeItem; depth: number }
  | { kind: "status"; key: string; depth: number; message: string; action?: "retry" | "more"; parentId: string | null };

const emptyCollection = (): LimboCollection => ({
  items: [],
  total: 0,
  loaded: false,
  loading: false,
  error: "",
});

function noteIcon(type: string): IconName {
  switch (type) {
    case "code": return "code";
    case "drawing": return "drawing";
    case "spreadsheet": return "table";
    case "mindmap": return "mindmap";
    default: return "file-text";
  }
}

function formatDeletedAt(value?: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat("pt-BR", {
    dateStyle: "short",
    timeStyle: "short",
  }).format(date);
}

export default function LimboPanel(props: {
  onRestored: (noteId: string, includeDescendants: boolean, restored: number) => Promise<void> | void;
}) {
  const [collections, setCollections] = createSignal<Record<string, LimboCollection>>({});
  const [expanded, setExpanded] = createSignal<Set<string>>(new Set<string>());
  const [busyId, setBusyId] = createSignal<string | null>(null);
  const [error, setError] = createSignal("");
  const [pendingDelete, setPendingDelete] = createSignal<TreeItem | null>(null);

  function treeKey(parentId: string | null) {
    return parentId ?? ROOT_KEY;
  }

  async function loadCollection(parentId: string | null, reset = false) {
    const key = treeKey(parentId);
    const current = collections()[key] ?? emptyCollection();
    if (current.loading) return;
    if (!reset && current.loaded && current.items.length >= current.total) return;
    const offset = reset ? 0 : current.items.length;
    setCollections((items) => ({
      ...items,
      [key]: { ...current, loading: true, error: "" },
    }));
    try {
      const page = await api.limboPage(parentId ?? undefined, PAGE_SIZE, offset);
      setCollections((items) => {
        const previous = items[key] ?? emptyCollection();
        return {
          ...items,
          [key]: {
            items: reset ? page.items : [...previous.items, ...page.items],
            total: page.total,
            loaded: true,
            loading: false,
            error: "",
          },
        };
      });
    } catch (cause) {
      setCollections((items) => {
        const previous = items[key] ?? emptyCollection();
        return {
          ...items,
          [key]: {
            ...previous,
            loading: false,
            error: cause instanceof Error ? cause.message : "Falha ao carregar o Limbo",
          },
        };
      });
    }
  }

  async function reload() {
    setExpanded(new Set<string>());
    setCollections({});
    flush();
    await loadCollection(null, true);
  }

  onSettled(() => {
    void loadCollection(null, true);
  });

  function toggleBranch(node: TreeItem) {
    if (!node.hasChildren && !collections()[node.noteId]?.items.length) return;
    const wasExpanded = expanded().has(node.branchId);
    setExpanded((current) => {
      const next = new Set(current);
      if (wasExpanded) next.delete(node.branchId);
      else next.add(node.branchId);
      return next;
    });
    if (!wasExpanded) {
      const collection = collections()[node.noteId];
      if (!collection?.loaded || collection.error) void loadCollection(node.noteId, true);
    }
  }

  async function restore(node: TreeItem, includeDescendants: boolean) {
    if (busyId() !== null) return;
    setBusyId(node.noteId);
    setError("");
    try {
      const result = await api.restoreNote(node.noteId, includeDescendants);
      await props.onRestored(node.noteId, includeDescendants, result?.restored ?? 1);
      await reload();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Não foi possível restaurar a nota");
    } finally {
      setBusyId(null);
    }
  }

  async function permanentlyDelete(node: TreeItem) {
    if (busyId() !== null) return;
    setBusyId(node.noteId);
    setError("");
    try {
      await api.permanentlyDeleteLimboNote(node.noteId);
      setPendingDelete(null);
      await reload();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Não foi possível excluir a nota definitivamente");
    } finally {
      setBusyId(null);
    }
  }

  const entries = createMemo<LimboEntry[]>(() => {
    const itemsByParent = collections();
    const open = expanded();
    const entries: LimboEntry[] = [];
    const path = new Set<string>();

    const addStatus = (parentId: string | null, depth: number, message: string, action?: "retry" | "more") => {
      entries.push({
        kind: "status",
        key: `limbo-status:${treeKey(parentId)}:${message}`,
        depth,
        message,
        action,
        parentId,
      });
    };

    const appendCollection = (parentId: string | null, depth: number) => {
      const key = treeKey(parentId);
      const collection = itemsByParent[key];
      if (!collection) {
        addStatus(parentId, depth, "Carregando notas…");
        return;
      }
      if (collection.error) {
        addStatus(parentId, depth, `Erro: ${collection.error} · clique para tentar novamente`, "retry");
        return;
      }
      if (collection.loading && collection.items.length === 0) {
        addStatus(parentId, depth, "Carregando notas…");
        return;
      }
      if (collection.loaded && collection.items.length === 0 && !collection.loading) {
        addStatus(parentId, depth, parentId === null ? "O Limbo está vazio." : "Sem subnotas");
        return;
      }

      collection.items.forEach((node) => {
        entries.push({ kind: "note", key: node.branchId, node, depth });
        if (!open.has(node.branchId)) return;
        if (path.has(node.noteId)) {
          addStatus(node.noteId, depth + 1, "Ciclo detectado; expansão interrompida.");
          return;
        }
        path.add(node.noteId);
        appendCollection(node.noteId, depth + 1);
        path.delete(node.noteId);
      });

      if (collection.loading && collection.items.length > 0) {
        addStatus(parentId, depth, "Carregando mais notas…");
      } else if (collection.items.length < collection.total) {
        addStatus(parentId, depth, "Carregar mais", "more");
      }
    };

    appendCollection(null, 0);
    return entries;
  });

  const rootCollection = () => collections()[ROOT_KEY];

  return (
    <div class="limbo-panel">
      <div class="section-caption limbo-caption">
        <span>Limbo</span>
        <Show when={rootCollection()?.loaded && !rootCollection()?.error}>
          <span class="task-count">{rootCollection()?.total ?? 0}</span>
        </Show>
        <button
          class="icon-button small"
          type="button"
          title="Atualizar Limbo"
          aria-label="Atualizar Limbo"
          disabled={rootCollection()?.loading ?? false}
          onClick={() => void reload()}
        >
          <Icon name="restore" size={13} />
        </button>
      </div>
      <Show when={error()}>
        <p role="alert" class="task-error limbo-error">{error()}</p>
      </Show>
      <div class="limbo-list">
        <ul class="tree-root">
          <For each={entries()}>
            {(entry) => entry.kind === "note" ? (
              <li class="tree-item">
                <div class="tree-row limbo-row" style={{ "--depth": entry.depth }} data-depth={entry.depth}>
                  <button
                    class="tree-toggle"
                    type="button"
                    aria-label={expanded().has(entry.node.branchId) ? "Recolher" : "Expandir"}
                    aria-expanded={expanded().has(entry.node.branchId) ? "true" : "false"}
                    disabled={!entry.node.hasChildren && !(collections()[entry.node.noteId]?.total ?? 0)}
                    onClick={() => toggleBranch(entry.node)}
                  >
                    <Show
                      when={collections()[entry.node.noteId]?.loading}
                      fallback={
                        <Show when={entry.node.hasChildren || (collections()[entry.node.noteId]?.total ?? 0) > 0}>
                          <Icon
                            name="chevron-right"
                            size={14}
                            class={expanded().has(entry.node.branchId) ? "tree-chevron expanded" : "tree-chevron"}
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
                    title={`${entry.node.title} — excluída em ${formatDeletedAt(entry.node.deletedAt)}`}
                    onClick={() => toggleBranch(entry.node)}
                  >
                    <span class="tree-icon"><Icon name={noteIcon(entry.node.type)} size={14} class={`note-type-${entry.node.type}`} /></span>
                    <span class="tree-title">{entry.node.title || "Sem título"}</span>
                  </button>
                  <div class="tree-reorder limbo-actions" aria-label="Ações da nota no Limbo">
                    <button
                      class="tree-reorder-button"
                      type="button"
                      title="Restaurar nota"
                      aria-label={`Restaurar nota "${entry.node.title}"`}
                      disabled={busyId() !== null}
                      onClick={(event) => {
                        event.stopPropagation();
                        void restore(entry.node, false);
                      }}
                    >
                      <Icon name="restore" size={12} />
                    </button>
                    <button
                      class="tree-reorder-button"
                      type="button"
                      title="Restaurar nota + hierarquia"
                      aria-label={`Restaurar nota "${entry.node.title}" com toda a hierarquia`}
                      disabled={busyId() !== null}
                      onClick={(event) => {
                        event.stopPropagation();
                        void restore(entry.node, true);
                      }}
                    >
                      <Icon name="restore-tree" size={12} />
                    </button>
                    <button
                      class="tree-reorder-button danger"
                      type="button"
                      title="Excluir definitivamente a nota e suas subnotas"
                      aria-label={`Excluir definitivamente "${entry.node.title}" e subnotas`}
                      disabled={busyId() !== null}
                      onClick={(event) => {
                        event.stopPropagation();
                        setPendingDelete(entry.node);
                      }}
                    >
                      <Icon name="trash" size={12} />
                    </button>
                  </div>
                </div>
              </li>
            ) : (
              <li
                class={entry.action ? "tree-status clickable" : "tree-status"}
                style={{ "--depth": entry.depth }}
                data-depth={entry.depth}
                role={entry.action ? "button" : undefined}
                tabindex={entry.action ? 0 : undefined}
                onClick={() => {
                  if (entry.action === "retry") void loadCollection(entry.parentId, true);
                  if (entry.action === "more") void loadCollection(entry.parentId);
                }}
                onKeyDown={(event) => {
                  if (!entry.action || (event.key !== "Enter" && event.key !== " ")) return;
                  event.preventDefault();
                  if (entry.action === "retry") void loadCollection(entry.parentId, true);
                  if (entry.action === "more") void loadCollection(entry.parentId);
                }}
              >
                {entry.message}
              </li>
            )}
          </For>
        </ul>
      </div>
      <Show when={pendingDelete()}>
        {(node) => (
          <ConfirmDialog
            title={`Excluir definitivamente “${node().title || "Sem título"}”?`}
            description="A nota e todas as suas subnotas serão apagadas permanentemente, incluindo conteúdo, tags e anexos sem outras referências. Esta ação não pode ser desfeita."
            confirmLabel="Excluir definitivamente"
            onClose={() => setPendingDelete(null)}
            onConfirm={() => { const target = node(); setPendingDelete(null); void permanentlyDelete(target); }}
          />
        )}
      </Show>
    </div>
  );
}
