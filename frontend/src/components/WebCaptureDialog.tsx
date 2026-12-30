import "./WebCaptureDialog.css";
import { createSignal, flush, For, Show } from "solid-js";
import { api, type CaptureSuggestions, type Note, type SuggestedTag } from "../api";
import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";

import { markdownDocument } from "../markdownDocument";
import { tagText } from "../tagText";

interface CaptureDraft {
  url: string;
  title: string;
  markdown: string;
  defaultPath: string[];
}

const unavailableSuggestions = (): CaptureSuggestions => ({
  status: "unavailable",
  destinations: [],
  suggestedTags: [],
});

function journalPath(now = new Date()): string[] {
  return ["jornal", String(now.getFullYear()), String(now.getMonth() + 1).padStart(2, "0"), String(now.getDate()).padStart(2, "0")];
}

function tagKey(tag: SuggestedTag): string {
  return `${tag.name}\u0000${tag.value}`;
}

export default function WebCaptureDialog(props: { onClose: () => void; onCaptured: (note: Note) => Promise<void> }) {
  const [url, setUrl] = createSignal("");
  const [step, setStep] = createSignal<"input" | "review">("input");
  const [busy, setBusy] = createSignal(false);
  const [busyLabel, setBusyLabel] = createSignal("Capturando...");
  const [error, setError] = createSignal("");
  const [draft, setDraft] = createSignal<CaptureDraft | null>(null);
  const [suggestions, setSuggestions] = createSignal<CaptureSuggestions>(unavailableSuggestions());
  const [selectedDestination, setSelectedDestination] = createSignal<string | null>(null);
  const [selectedTags, setSelectedTags] = createSignal<Set<string>>(new Set());

  async function capture() {
    if (busy()) return;
    setBusy(true);
    setBusyLabel("Capturando...");
    setError("");
    try {
      const source = url().trim();
      const response = await fetch("/api/web/capture", {
        method: "POST", credentials: "same-origin",
        headers: { "Content-Type": "application/json" }, body: JSON.stringify({ url: source }),
      });
      const payload = await response.json();
      if (!response.ok) throw new Error(payload.error?.message || "Não foi possível acessar a página");
      const { extract } = await import("webxtract");
      const article = await extract(payload.html, { url: payload.url, formats: ["markdown"] });
      if (!article.markdown?.trim()) throw new Error("Nenhum conteúdo foi extraído desta página");
      const title = article.title?.trim() || new URL(payload.url).hostname;

      setBusyLabel("Analisando página...");
      let nextSuggestions = unavailableSuggestions();
      try {
        nextSuggestions = await api.captureSuggestions({ title, content: article.markdown });
      } catch (e) {
        console.error("Falha ao buscar sugestões para a captura", e);
      }
      setDraft({
        url: payload.url,
        title,
        markdown: article.markdown,
        defaultPath: journalPath(),
      });
      setSuggestions(nextSuggestions);
      setSelectedDestination(null);
      setSelectedTags(new Set<string>());
      setStep("review");
      setBusy(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Falha na captura");
      setBusy(false);
    }
  }

  async function ensureJournalParent(parts: string[]): Promise<string | null> {
    let parentId: string | null = null;
    for (const title of parts) {
      const children = await api.tree(parentId ?? undefined);
      const existing = children.find(n => n.title === title && n.type === "text");
      if (existing) parentId = existing.noteId;
      else {
        const created = await api.createNote({ title, type: "text", parentId, document: { type: "doc", content: [{ type: "paragraph" }] } });
        parentId = created.id;
      }
    }
    return parentId;
  }

  async function save(close: () => void) {
    const current = draft();
    if (!current || busy()) return;
    setBusy(true);
    setBusyLabel("Salvando...");
    setError("");
    try {
      const parentId = selectedDestination() ?? await ensureJournalParent(current.defaultPath);
      const note = await api.createNote({
        title: current.title,
        type: "text",
        parentId,
        document: markdownDocument(current.markdown, current.url, current.title),
      });
      const chosen = suggestions().suggestedTags.filter((tag) => selectedTags().has(tagKey(tag)));
      for (const tag of chosen) {
        try {
          await api.createAttribute(note.id, { name: tag.name, value: tag.value, isInheritable: false });
        } catch (e) {
          console.error("Falha ao aplicar tag sugerida na captura", e);
        }
      }
      setBusy(false);
      flush();
      close();
      void props.onCaptured(note).catch((e) => {
        console.error("Falha ao atualizar a árvore após a captura", e);
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Falha na captura");
      setBusy(false);
    }
  }

  function toggleTag(tag: SuggestedTag) {
    const key = tagKey(tag);
    setSelectedTags((current) => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

  return (
    <Dialog
      class="web-capture-dialog"
      labelledBy="capture-title"
      canClose={() => !busy()}
      onClose={props.onClose}
      render={(dialog) => (
        <div class={`capture-panel${step() === "review" ? " capture-panel-review" : ""}`}>
          <header class="capture-header">
            <div class="capture-symbol" aria-hidden="true">↗</div>
            <div>
              <h2 id="capture-title" class="ds-dialog-title">Capturar página web</h2>
              <p class="ds-dialog-subtitle">Salve o conteúdo de uma página como nota.</p>
            </div>
            <IconButton label="Fechar" disabled={busy()} onClick={() => dialog.close()}>
              <Icon name="x" size={18} />
            </IconButton>
          </header>

          <Show
            when={step() === "review" && draft()}
            fallback={(
              <form onSubmit={e => { e.preventDefault(); void capture(); }}>
                <label for="capture-url">Endereço da página</label>
                <input id="capture-url" class="capture-url ds-input" type="url" required placeholder="https://exemplo.com/artigo" value={url()} onInput={e => setUrl(e.currentTarget.value)} disabled={busy()} autofocus />
                <div class="capture-destination"><span>Destino</span><code>jornal/AAAA/MM/DD</code></div>
                <Show when={error()}><p role="alert">{error()}</p></Show>
                <footer class="capture-actions">
                  <Button variant="ghost" disabled={busy()} onClick={() => dialog.close()}>Cancelar</Button>
                  <Button variant="primary" type="submit" disabled={busy()}>{busy() ? busyLabel() : "Capturar página"}</Button>
                </footer>
              </form>
            )}
          >
            {(current) => (
              <form class="capture-review" onSubmit={e => { e.preventDefault(); void save(dialog.close); }}>
                <div class="capture-summary">
                  <strong title={current().title}>{current().title}</strong>
                  <small title={current().url}>{current().url}</small>
                </div>

                <fieldset class="capture-destinations">
                  <legend>Destino</legend>
                  <label class="capture-option">
                    <input
                      type="radio"
                      name="capture-destination"
                      checked={selectedDestination() === null}
                      onChange={() => setSelectedDestination(null)}
                      disabled={busy()}
                    />
                    <span class="capture-option-body">
                      <span class="capture-option-heading">
                        <strong>Jornal</strong>
                        <code>{current().defaultPath.join("/")}</code>
                      </span>
                    </span>
                  </label>
                  <For each={suggestions().destinations}>
                    {(destination) => (
                      <label class="capture-option">
                        <input
                          type="radio"
                          name="capture-destination"
                          checked={selectedDestination() === destination.noteId}
                          onChange={() => setSelectedDestination(destination.noteId)}
                          disabled={busy()}
                        />
                        <span class="capture-option-body">
                          <span class="capture-option-heading">
                            <strong>{destination.title}</strong>
                            <small>{destination.noteCount === 1 ? "1 nota parecida" : `${destination.noteCount} notas parecidas`}</small>
                          </span>
                          <Show when={destination.path.length > 1}>
                            <code>{destination.path.slice(0, -1).join(" / ")}</code>
                          </Show>
                        </span>
                      </label>
                    )}
                  </For>
                  <Show when={suggestions().status === "unavailable"}>
                    <p class="capture-hint">Sugestões semânticas indisponíveis; o destino padrão será usado.</p>
                  </Show>
                </fieldset>

                <Show when={suggestions().suggestedTags.length > 0}>
                  <fieldset class="capture-tags">
                    <legend>Tags sugeridas</legend>
                    <div class="capture-tag-list">
                      <For each={suggestions().suggestedTags}>
                        {(tag) => (
                          <button
                            type="button"
                            class="capture-tag"
                            aria-pressed={selectedTags().has(tagKey(tag)) ? "true" : "false"}
                            onClick={() => toggleTag(tag)}
                            disabled={busy()}
                          >
                            {tagText(tag.name, tag.value)}
                          </button>
                        )}
                      </For>
                    </div>
                  </fieldset>
                </Show>

                <Show when={error()}><p role="alert">{error()}</p></Show>
                <footer class="capture-actions">
                  <Button variant="ghost" disabled={busy()} onClick={() => { setStep("input"); setError(""); }}>Voltar</Button>
                  <Button variant="primary" type="submit" disabled={busy()}>{busy() ? busyLabel() : "Salvar captura"}</Button>
                </footer>
              </form>
            )}
          </Show>
        </div>
      )}
    />
  );
}
