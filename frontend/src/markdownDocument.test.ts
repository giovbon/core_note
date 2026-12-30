import { describe, expect, it } from "vitest";
import { markdownDocument } from "./markdownDocument";

describe("markdownDocument", () => {
  it("keeps only the code mark for inline code nested in other marks", () => {
    const document = markdownDocument(
      "**`mteb 2.27`** e *`PR #5936`* e [`int8`](https://exemplo.com/int8)",
      "https://exemplo.com/artigo",
    );
    const paragraph = document.content[0];
    const codeNodes = paragraph.content?.filter((node) => node.marks?.some((mark) => mark.type === "code")) ?? [];

    expect(codeNodes.map((node) => node.text)).toEqual(["mteb 2.27", "PR #5936", "int8"]);
    for (const node of codeNodes) {
      expect(node.marks).toEqual([{ type: "code" }]);
    }
  });

  it("retains nested links and emphasis outside inline code", () => {
    const document = markdownDocument(
      "**negrito [link](https://exemplo.com)**",
      "https://exemplo.com/artigo",
    );
    const paragraph = document.content[0];

    expect(paragraph.content).toEqual([
      {
        type: "text",
        text: "negrito ",
        marks: [{ type: "bold" }],
      },
      {
        type: "text",
        text: "link",
        marks: [
          { type: "bold" },
          { type: "link", attrs: { href: "https://exemplo.com/" } },
        ],
      },
    ]);
  });

  it("includes the capture source URL without YAML frontmatter", () => {
    const document = markdownDocument("# Título\n\nConteúdo", "https://exemplo.com/artigo", { sourceLine: true });
    expect(document.content?.[0]).toEqual({
      type: "paragraph",
      content: [
        { type: "text", text: "Fonte: " },
        {
          type: "text",
          text: "https://exemplo.com/artigo",
          marks: [{ type: "link", attrs: { href: "https://exemplo.com/artigo" } }],
        },
      ],
    });
    expect(document.content?.[1]?.type).toBe("heading");
    expect(JSON.stringify(document)).not.toContain("---");
    expect(JSON.stringify(document)).not.toContain("captured_at");
  });
});
