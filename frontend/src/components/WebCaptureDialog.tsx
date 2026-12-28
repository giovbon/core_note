import "./WebCaptureDialog.css";
import { createSignal, flush, Show } from "solid-js";
import { api, type Note } from "../api";
import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";

import { markdownDocument } from "../markdownDocument";

export default function WebCaptureDialog(props: { onClose: () => void; onCaptured: (note: Note) => Promise<void> }) {
  const [url, setUrl] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");

  async function capture(close: () => void) {
    if (busy()) return;
    setBusy(true); setError("");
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
      const now = new Date();
      const parts = ["jornal", String(now.getFullYear()), String(now.getMonth()+1).padStart(2,"0"), String(now.getDate()).padStart(2,"0")];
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
      const title = article.title?.trim() || new URL(payload.url).hostname;
      const note = await api.createNote({ title, type: "text", parentId, document: markdownDocument(article.markdown, payload.url, title) });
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

  return (
    <Dialog
      class="web-capture-dialog"
      labelledBy="capture-title"
      canClose={() => !busy()}
      onClose={props.onClose}
      render={(dialog) => (
        <div class="capture-panel">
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
          <form onSubmit={e => { e.preventDefault(); void capture(dialog.close); }}>
            <label for="capture-url">Endereço da página</label>
            <input id="capture-url" class="ds-input" type="url" required placeholder="https://exemplo.com/artigo" value={url()} onInput={e => setUrl(e.currentTarget.value)} disabled={busy()} autofocus />
            <div class="capture-destination"><span>Destino</span><code>jornal/AAAA/MM/DD</code></div>
            <Show when={error()}><p role="alert">{error()}</p></Show>
            <footer class="capture-actions">
              <Button variant="ghost" disabled={busy()} onClick={() => dialog.close()}>Cancelar</Button>
              <Button variant="primary" type="submit" disabled={busy()}>{busy() ? "Capturando..." : "Capturar página"}</Button>
            </footer>
          </form>
        </div>
      )}
    />
  );
}
