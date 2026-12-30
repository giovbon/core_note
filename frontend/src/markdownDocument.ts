import { fromMarkdown } from "mdast-util-from-markdown";
import type { ProseMirrorDocument, ProseMirrorNode, ProseMirrorMark } from "./api";

type Md = { type: string; value?: string; url?: string; alt?: string | null; depth?: number; ordered?: boolean; start?: number | null; lang?: string | null; children?: Md[] };

export function markdownDocument(markdown: string, source: string, title?: string): ProseMirrorDocument {
  const safeUrl = (url: string | undefined) => {
    if (!url) return "";
    try { const u = new URL(url, source); return /^https?:$/.test(u.protocol) ? u.href : ""; } catch { return ""; }
  };
  // ProseMirror permits only one mark of each type on a text node. If
  // extracted Markdown contains nested links, retain the innermost safe URL.
  const withLink = (marks: ProseMirrorMark[], href: string): ProseMirrorMark[] =>
    [...marks.filter(mark => mark.type !== "link"), { type: "link", attrs: { href } }];
  function convert(n: Md, marks: ProseMirrorMark[] = []): ProseMirrorNode[] {
    const children = (m = marks): ProseMirrorNode[] => (n.children ?? []).flatMap(c => convert(c, m));
    const text = (value: string, m = marks): ProseMirrorNode[] => value ? [{ type: "text", text: value, ...(m.length ? { marks: m } : {}) }] : [];
    switch (n.type) {
      case "text": return text(n.value ?? "");
      case "strong": return children([...marks, { type: "bold" }]);
      case "emphasis": return children([...marks, { type: "italic" }]);
      // The ProseMirror code mark excludes every other mark, so inline code
      // inside bold/italic/links must keep only the code mark.
      case "inlineCode": return text(n.value ?? "", [{ type: "code" }]);
      case "link": {
        const href = safeUrl(n.url);
        return children(href ? withLink(marks, href) : marks);
      }
      case "image": {
        const href = safeUrl(n.url);
        return text(n.alt || "Imagem", href ? withLink(marks, href) : marks);
      }
      case "break": return [{ type: "hardBreak" }];
      case "paragraph": return [{ type: "paragraph", content: children() }];
      case "heading": return [{ type: "heading", attrs: { level: Math.min(3, n.depth ?? 1) }, content: children() }];
      case "blockquote": return [{ type: "blockquote", content: children() }];
      case "list": return [{ type: n.ordered ? "orderedList" : "bulletList", ...(n.ordered ? { attrs: { start: n.start ?? 1 } } : {}), content: children() }];
      case "listItem": return [{ type: "listItem", content: children() }];
      case "code": return [{ type: "codeBlock", attrs: { language: n.lang ?? "" }, content: text(n.value ?? "", []) }];
      case "thematicBreak": return [{ type: "horizontalRule" }];
      case "html": return text(n.value ?? "");
      default: return children();
    }
  }

  const parse = (text: string): ProseMirrorNode[] => convert(fromMarkdown(text) as unknown as Md);
  const content: ProseMirrorNode[] = [];
  // Recognize GFM tables outside fenced code blocks. Inline cell content is
  // parsed with the same Markdown parser as the surrounding document.
  const lines = markdown.replace(/\r\n?/g, "\n").split("\n");
  let pending: string[] = [], fence = "";
  const flush = () => { if (pending.length) { content.push(...parse(pending.join("\n"))); pending = []; } };
  const cells = (line: string): string[] => {
    let value = line.trim();
    if (value.startsWith("|")) value = value.slice(1);
    if (value.endsWith("|") && !value.endsWith("\\|")) value = value.slice(0, -1);
    return value.split(/(?<!\\)\|/).map(v => v.trim().replace(/\\\|/g, "|"));
  };
  const separator = (line: string) => {
    const parts = cells(line);
    return parts.length > 0 && parts.every(v => /^:?-{3,}:?$/.test(v));
  };
  const row = (line: string, count: number, header: boolean): ProseMirrorNode => ({
    type: "tableRow", content: Array.from({ length: count }, (_, i) => {
      const value = cells(line)[i] ?? "";
      const parsed = value ? parse(value) : [];
      return { type: header ? "tableHeader" : "tableCell", content: parsed.length ? parsed : [{ type: "paragraph" }] };
    })
  });
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const marker = /^\s*(`{3,}|~{3,})/.exec(line);
    if (marker) {
      if (!fence) fence = marker[1];
      else if (marker[1][0] === fence[0] && marker[1].length >= fence.length) fence = "";
      pending.push(line); continue;
    }
    if (!fence && line.includes("|") && i + 1 < lines.length && separator(lines[i + 1]) && cells(line).length === cells(lines[i + 1]).length) {
      flush();
      const count = cells(line).length;
      const rows: ProseMirrorNode[] = [row(line, count, true)];
      i++;
      while (i + 1 < lines.length && lines[i + 1].trim() && lines[i + 1].includes("|")) rows.push(row(lines[++i], count, false));
      content.push({ type: "table", content: rows });
    } else pending.push(line);
  }
  flush();
  if (title !== undefined) {
    const frontmatter = ["---", "title: " + JSON.stringify(title), "source: " + JSON.stringify(source), "captured_at: " + JSON.stringify(new Date().toISOString()), "---"].join("\n");
    content.unshift({ type: "codeBlock", attrs: { language: "yaml" }, content: [{ type: "text", text: frontmatter }] });
  }
  return { type: "doc", content: content.length ? content : [{ type: "paragraph" }] };
}
