import { describe, expect, it } from "vitest";
import { javascript } from "@codemirror/lang-javascript";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { selectionKeymap } from "./CodeMirrorSelection";

describe("CodeMirror selection shortcut", () => {
  it("expands the syntax selection progressively with Ctrl+Shift+>", () => {
    const code = [
      "function calcular() {",
      "  if (true) {",
      "    const resultado = 10;",
      "    return resultado;",
      "  }",
      "}",
    ].join("\n");
    const view = new EditorView({
      parent: document.body,
      state: EditorState.create({
        doc: code,
        selection: { anchor: code.indexOf("10") + 1 },
        extensions: [javascript(), selectionKeymap],
      }),
    });

    const selections: string[] = [];
    try {
      for (let index = 0; index < 8; index += 1) {
        const event = new KeyboardEvent("keydown", {
          key: ">",
          code: "Period",
          keyCode: 190,
          ctrlKey: true,
          shiftKey: true,
          bubbles: true,
          cancelable: true,
        });
        view.contentDOM.dispatchEvent(event);
        expect(event.defaultPrevented).toBe(true);

        const { from, to } = view.state.selection.main;
        selections.push(view.state.sliceDoc(from, to));
      }

      expect(selections[0]).toContain("10");
      expect(selections[1].length).toBeGreaterThan(selections[0].length);
      expect(selections[2].length).toBeGreaterThan(selections[1].length);
      expect(selections.some((selection) => selection.includes("function calcular()"))).toBe(true);
    } finally {
      view.destroy();
    }
  });
});
