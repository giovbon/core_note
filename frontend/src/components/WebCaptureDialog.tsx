import "./WebCaptureDialog.css";
import { createSignal, Show } from "solid-js";
import { api, type ProseMirrorDocument, type Note } from "../api";

function documentFromMarkdown(markdown: string, source: string): ProseMirrorDocument {
  const content: ProseMirrorDocument["content"] = [
    { type: "paragraph", content: [{ type: "text", text: "Fonte: " + source }] },
  ];
  for (const line of markdown.split(/\r?\n/)) {
    const heading = /^(#{1,6})\s+(.+)$/.exec(line);
    if (heading) content.push({ type: "heading", attrs: { level: Math.min(3, heading[1].length) }, content: [{ type: "text", text: heading[2] }] });
    else if (line.trim()) content.push({ type: "paragraph", content: [{ type: "text", text: line }] });
  }
  return { type: "doc", content };
}

export default function WebCaptureDialog(props: { onClose: () => void; onCaptured: (note: Note) => Promise<void> }) {
  const [url, setUrl] = createSignal("");
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");

  async function capture() {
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
      const note = await api.createNote({ title, type: "text", parentId, document: documentFromMarkdown(article.markdown, payload.url) });
      await props.onCaptured(note);
      props.onClose();
    } catch (e) { setError(e instanceof Error ? e.message : "Falha na captura"); }
    finally { setBusy(false); }
  }
  return <div class="web-capture-backdrop" onClick={() => { if (!busy()) props.onClose(); }}>
    <section class="web-capture-dialog" role="dialog" aria-modal="true" aria-label="Capturar página web" onClick={e => e.stopPropagation()}>
      <h2>Capturar página web</h2>
      <p>A página será salva em jornal/AAAA/MM/DD.</p>
      <form onSubmit={e => { e.preventDefault(); void capture(); }}>
        <input type="url" required placeholder="https://..." value={url()} onInput={e => setUrl(e.currentTarget.value)} disabled={busy()} autofocus />
        <Show when={error()}><p role="alert">{error()}</p></Show>
        <div class="dialog-actions"><button type="button" disabled={busy()} onClick={props.onClose}>Cancelar</button><button type="submit" disabled={busy()}>{busy() ? "Capturando..." : "Capturar"}</button></div>
      </form>
    </section>
  </div>;
}
