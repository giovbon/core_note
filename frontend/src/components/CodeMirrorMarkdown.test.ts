import { describe, expect, it } from "vitest";
import { javascript } from "@codemirror/lang-javascript";
import { markdown } from "@codemirror/lang-markdown";
import { syntaxTree } from "@codemirror/language";
import { EditorState } from "@codemirror/state";

describe("CodeMirror Markdown highlighting", () => {
  it("parses Markdown structure and inline formatting", () => {
    const doc = [
      "# Título principal",
      "",
      "Texto com **negrito**, *itálico*, ~~riscado~~ e `código inline`.",
      "",
      "[Link](https://example.com)",
      "",
      "```js",
      "const answer = 42;",
      "```",
    ].join("\n");

    const state = EditorState.create({
      doc,
      extensions: [
        markdown({
          codeLanguages: (info) => info.trim().toLowerCase() === "js"
            ? javascript().language
            : null,
        }),
      ],
    });

    const tree = syntaxTree(state).toString();
    expect(tree).toContain("ATXHeading1");
    expect(tree).toContain("StrongEmphasis");
    expect(tree).toContain("Emphasis");
    expect(tree).toContain("Strikethrough");
    expect(tree).toContain("InlineCode");
    expect(tree).toContain("Link");
    expect(tree).toContain("FencedCode");
  });
});
