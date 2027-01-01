import { createSignal, onSettled, For, Show } from "solid-js";
import { api, type TreeItem, type Attachment } from "../api";
import { Icon, type IconName } from "./Icons";

function noteIcon(type: string): IconName {
  switch (type) {
    case "code": return "code";
    case "drawing": return "drawing";
    case "spreadsheet": return "table";
    case "mindmap": return "mindmap";
    default: return "file-text";
  }
}

export default function ChildNotes(props: { id: string; titleOverrides?: () => Record<string, string>; onOpen: (id: string) => void }) {
  const [items, setItems] = createSignal<TreeItem[]>([]);
  const [attachments, setAttachments] = createSignal<Attachment[]>([]);
  const [total, setTotal] = createSignal(0);
  const [loading, setLoading] = createSignal(true);
  const [ready, setReady] = createSignal(false);
  const [error, setError] = createSignal("");
  let alive = true;
  let requestVersion = 0;

  async function load() {
    const version = ++requestVersion;
    setLoading(true);
    setError("");
    try {
      const [page, files] = await Promise.all([
        api.treePage(props.id, 50, 0, true),
        api.attachmentsAt(props.id),
      ]);
      if (!alive || version !== requestVersion) return;
      setAttachments(files);
      setItems(page.items);
      setTotal(page.total);
      setReady(true);
    } catch (e) {
      if (alive && version === requestVersion) setError(e instanceof Error ? e.message : "Falha ao carregar notas");
    } finally {
      if (alive && version === requestVersion) setLoading(false);
    }
  }

  onSettled(() => {
    void load();
    return () => { alive = false; requestVersion++; };
  });

  async function more() {
    if (loading()) return;
    const version = ++requestVersion;
    setLoading(true);
    setError("");
    try {
      const page = await api.treePage(props.id, 50, items().length, true);
      if (alive && version === requestVersion) {
        setItems(old => [...old, ...page.items]);
        setTotal(page.total);
      }
    } catch (e) {
      if (alive && version === requestVersion) setError(e instanceof Error ? e.message : "Falha ao carregar notas");
    } finally {
      if (alive && version === requestVersion) setLoading(false);
    }
  }

  return <>
    <Show when={error() && !ready()}>
      <p class="attributes-empty" role="alert">{error()} <button type="button" class="link-button" onClick={() => void load()}>Tentar novamente</button></p>
    </Show>
    <Show when={ready() && (items().length > 0 || attachments().length > 0)}>
      <section class="child-notes" aria-label="Notas filhas">
        <Show when={total() > 0}>
          <div class="child-notes-header">
            <span>Notas filhas <small>({total()})</small></span>
          </div>
        </Show>
        <Show when={error()}><p role="alert">{error()} <button type="button" class="link-button" onClick={() => void load()}>Tentar novamente</button></p></Show>
        <div class="child-notes-items child-view-list">
          <For each={items()}>{item =>
            <button type="button" class="child-note" onClick={() => props.onOpen(item.noteId)}>
              <span class="child-note-icon"><Icon name={noteIcon(item.type)} size={16} class={`note-type-${item.type}`} /></span>
              <strong class="child-note-title">{(props.titleOverrides?.()[item.noteId] ?? item.title) || "Sem título"}</strong>
            </button>
          }</For>
          <For each={attachments()}>{file =>
            <a class="child-note" href={api.attachmentDownloadUrl(file.id)} download={file.fileName}>
              <span class="child-note-icon"><Icon name="paperclip" size={16} /></span>
              <strong class="child-note-title">{file.fileName}</strong>
              <small class="child-note-meta">Anexo · {Math.ceil(file.size / 1024)} KB</small>
            </a>
          }</For>
        </div>
        <Show when={items().length < total()}><button type="button" class="button button-ghost" disabled={loading()} onClick={() => void more()}>{loading() ? "Carregando…" : "Carregar mais"}</button></Show>
      </section>
    </Show>
  </>;
}
