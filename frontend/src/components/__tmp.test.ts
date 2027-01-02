import { describe, it } from "vitest";
import { EditorView, keymap } from "@codemirror/view";
import { EditorState } from "@codemirror/state";
import { defaultKeymap, selectParentSyntax } from "@codemirror/commands";
import { javascript } from "@codemirror/lang-javascript";

describe("cm keymap", () => {
  it("selectParentSyntax", () => {
    for (const key of ["Ctrl->", "Ctrl-Shift-."]) {
      const view = new EditorView({
        parent: document.createElement("div"),
        state: EditorState.create({
          doc: "const foo = bar(baz);\nfunction x() {\n  return 1;\n}",
          selection: { anchor: 17 },
          extensions: [keymap.of([...defaultKeymap, { key, run: selectParentSyntax, preventDefault: true }]), javascript()],
        }),
      });
      const ev = new KeyboardEvent("keydown", { key: ">", code: "Period", keyCode: 190, ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true });
      view.contentDOM.dispatchEvent(ev);
      const s = view.state.selection.main;
      console.log("bound", key, "fired", s.from, s.to, JSON.stringify(view.state.sliceDoc(s.from, s.to)));
      view.destroy();
    }
    const view = new EditorView({
      parent: document.createElement("div"),
      state: EditorState.create({
        doc: "const foo = bar(baz);\nfunction x() {\n  return 1;\n}",
        selection: { anchor: 17 },
        extensions: [javascript()],
      }),
    });
    for (let i = 0; i < 6; i++) {
      const res = selectParentSyntax(view);
      const s = view.state.selection.main;
      console.log("ctrl i", i, res, s.from, s.to, JSON.stringify(view.state.sliceDoc(s.from, s.to)));
    }
    view.destroy();
  });
});
