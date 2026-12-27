import "./WebCaptureDialog.css";
import { createSignal, Show, onSettled } from "solid-js";
import { api, type ProseMirrorDocument, type Note } from "../api";

import { fromMarkdown } from "mdast-util-from-markdown";
import type { ProseMirrorNode, ProseMirrorMark } from "../api";

type Md = { type: string; value?: string; url?: string; alt?: string | null; depth?: number; ordered?: boolean; start?: number | null; lang?: string | null; children?: Md[] };

function documentFromMarkdown(markdown: string, source: string, title: string): ProseMirrorDocument {
  const safeUrl = (url: string | undefined) => {
    if (!url) return "";
    try { const u = new URL(url, source); return /^https?:$/.test(u.protocol) ? u.href : ""; } catch { return ""; }
  };
  function convert(n: Md, marks: ProseMirrorMark[] = []): ProseMirrorNode[] {
    const children = (m = marks): ProseMirrorNode[] => (n.children ?? []).flatMap(c => convert(c, m));
    const text = (value: string, m = marks): ProseMirrorNode[] => value ? [{ type: "text", text: value, ...(m.length ? { marks: m } : {}) }] : [];
    switch (n.type) {
      case "text": return text(n.value ?? "");
      case "strong": return children([...marks, { type: "bold" }]);
      case "emphasis": return children([...marks, { type: "italic" }]);
      case "inlineCode": return text(n.value ?? "", [...marks, { type: "code" }]);
      case "link": {
        const href = safeUrl(n.url);
        return children(href ? [...marks, { type: "link", attrs: { href } }] : marks);
      }
      case "image": {
        const href = safeUrl(n.url);
        return text(n.alt || "Imagem", href ? [...marks, { type: "link", attrs: { href } }] : marks);
      }
      case "break": return [{ type: "hardBreak" }];
      case "paragraph": return [{ type: "paragraph", content: children() }];
      case "heading": return [{ type: "heading", attrs: { level: Math.min(3, n.depth ?? 1) }, content: children() }];
      case "blockquote": return [{ type: "blockquote", content: children() }];
      case "list": return [{ type: n.ordered ? "orderedList" : "bulletList", ...(n.ordered ? { attrs: { start: n.start ?? 1 } } : {}), content: children() }];
      case "listItem": return [{ type: "listItem", content: children() }];
      case "code": return [{ type: "codeBlock", attrs: { language: n.lang ?? null }, content: text(n.value ?? "", []) }];
      case "thematicBreak": return [{ type: "horizontalRule" }];
      case "html": return text(n.value ?? "");
      default: return children();
    }
  }
  const root = fromMarkdown(markdown) as unknown as Md;
  const frontmatter = ["---", "title: " + JSON.stringify(title), "source: " + JSON.stringify(source), "captured_at: " + JSON.stringify(new Date().toISOString()), "---"].join("\\n");
  return { type: "doc", content: [
    { type: "codeBlock", attrs: { language: "yaml" }, content: [{ type: "text", text: frontmatter }] },
    ...convert(root),
  ] };
}

export default function WebCaptureDialog(props: { onClose: () => void; onCaptured: (note: Note) => Promise<void> }) {
  let dialog!: HTMLDialogElement;
  onSettled(() => dialog.showModal());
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
      const note = await api.createNote({ title, type: "text", parentId, document: documentFromMarkdown(article.markdown, payload.url, title) });
      await props.onCaptured(note);
      props.onClose();
    } catch (e) { setError(e instanceof Error ? e.message : "Falha na captura"); }
    finally { setBusy(false); }
  }
  return <dialog ref={dialog} class="web-capture-dialog" aria-labelledby="capture-title"
    onCancel={e => { e.preventDefault(); if (!busy()) props.onClose(); }}
    onClick={e => { if (e.target === dialog && !busy()) props.onClose(); }}>
    <div class="capture-panel">
      <header class="capture-header">
        <div class="capture-symbol" aria-hidden="true">↗</div>
        <div><h2 id="capture-title">Capturar página web</h2><p>Salve o conteúdo de uma página como nota.</p></div>
        <button class="capture-close" type="button" aria-label="Fechar" disabled={busy()} onClick={props.onClose}>×</button>
      </header>
      <form onSubmit={e => { e.preventDefault(); void capture(); }}>
        <label for="capture-url">Endereço da página</label>
        <input id="capture-url" type="url" required placeholder="https://exemplo.com/artigo" value={url()} onInput={e => setUrl(e.currentTarget.value)} disabled={busy()} autofocus />
        <div class="capture-destination"><span>Destino</span><code>jornal/AAAA/MM/DD</code></div>
        <Show when={error()}><p role="alert">{error()}</p></Show>
        <footer class="capture-actions">
          <button class="capture-cancel" type="button" disabled={busy()} onClick={props.onClose}>Cancelar</button>
          <button class="capture-submit" type="submit" disabled={busy()}>{busy() ? "Capturando..." : "Capturar página"}</button>
        </footer>
      </form>
    </div>
  </dialog>;
}
