import { Node, mergeAttributes } from "@tiptap/core";

export const NoteTable = Node.create({
  name: "table", group: "block", content: "tableRow+", isolating: true,
  parseHTML: () => [{ tag: "table" }],
  renderHTML: ({ HTMLAttributes }) => ["table", mergeAttributes(HTMLAttributes, { class: "note-table" }), ["tbody", 0]],
});
export const NoteTableRow = Node.create({
  name: "tableRow", content: "(tableHeader | tableCell)+",
  parseHTML: () => [{ tag: "tr" }],
  renderHTML: ({ HTMLAttributes }) => ["tr", HTMLAttributes, 0],
});
export const NoteTableHeader = Node.create({
  name: "tableHeader", content: "block+", isolating: true,
  parseHTML: () => [{ tag: "th" }],
  renderHTML: ({ HTMLAttributes }) => ["th", HTMLAttributes, 0],
});
export const NoteTableCell = Node.create({
  name: "tableCell", content: "block+", isolating: true,
  parseHTML: () => [{ tag: "td" }],
  renderHTML: ({ HTMLAttributes }) => ["td", HTMLAttributes, 0],
});
