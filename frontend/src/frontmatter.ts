import { parse, stringify } from "yaml";
import type { ProseMirrorDocument, ProseMirrorNode } from "./api";

function nodeText(node: ProseMirrorNode): string {
  if (node.type === "text") return node.text ?? "";
  return (node.content ?? []).map(nodeText).join("");
}
function isFrontmatterBlock(node?: ProseMirrorNode): boolean {
  if (!node || node.type !== "codeBlock" || node.attrs?.language !== "yaml") return false;
  const text = nodeText(node).trim();
  return text.startsWith("---") && text.endsWith("---") && text.length > 6;
}
export function extractFrontmatter(document: ProseMirrorDocument | null) {
  if (!document || !isFrontmatterBlock(document.content[0])) return { metadata: {} as Record<string, unknown>, document };
  const source = nodeText(document.content[0]).trim().replace(/^---\s*\n?/, "").replace(/\n?---$/, "");
  try {
    const value: unknown = parse(source);
    const metadata = value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : {};
    return { metadata, document: { ...document, content: document.content.slice(1) } };
  } catch {
    return { metadata: {} as Record<string, unknown>, document };
  }
}
export function withFrontmatter(document: ProseMirrorDocument, metadata: Record<string, unknown>): ProseMirrorDocument {
  const content = document.content.filter((node, index) => !(index === 0 && isFrontmatterBlock(node)));
  if (!Object.keys(metadata).length) return { ...document, content };
  const source = "---\n" + stringify(metadata, { lineWidth: 0 }).trimEnd() + "\n---";
  const block: ProseMirrorNode = { type: "codeBlock", attrs: { language: "yaml" }, content: [{ type: "text", text: source }] };
  return { ...document, content: [block, ...content] };
}
