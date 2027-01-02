import { selectParentSyntax } from "@codemirror/commands";
import { EditorView, keymap, type Command } from "@codemirror/view";

// Expande a seleção para o bloco sintático pai. Em linguagens sem árvore
// sintática (texto simples), cresce por palavra, linha, parágrafo e documento.
export const expandSelectionBlock: Command = (view) => {
  if (selectParentSyntax(view)) return true;

  const { state } = view;
  const range = state.selection.main;

  if (range.empty) {
    const word = state.wordAt(range.head);
    if (word) {
      view.dispatch({ selection: { anchor: word.from, head: word.to }, userEvent: "select" });
      return true;
    }
  }

  const line = state.doc.lineAt(range.from);
  const lineFrom = line.from + line.text.length - line.text.trimStart().length;
  const lineTo = line.to - (line.text.length - line.text.trimEnd().length);
  if (lineFrom < lineTo && (range.empty || range.from > lineFrom || range.to < lineTo)) {
    view.dispatch({ selection: { anchor: lineFrom, head: lineTo }, userEvent: "select" });
    return true;
  }

  if (line.text.trim() !== "") {
    let fromLine = line;
    let toLine = state.doc.lineAt(range.to);
    while (fromLine.number > 1 && state.doc.line(fromLine.number - 1).text.trim() !== "") {
      fromLine = state.doc.line(fromLine.number - 1);
    }
    while (toLine.number < state.doc.lines && state.doc.line(toLine.number + 1).text.trim() !== "") {
      toLine = state.doc.line(toLine.number + 1);
    }
    if (range.from > fromLine.from || range.to < toLine.to) {
      view.dispatch({ selection: { anchor: fromLine.from, head: toLine.to }, userEvent: "select" });
      return true;
    }
  }

  if (state.doc.length > 0 && (range.from > 0 || range.to < state.doc.length)) {
    view.dispatch({ selection: { anchor: 0, head: state.doc.length }, userEvent: "select" });
    return true;
  }
  return false;
};

export const selectionKeymap = keymap.of([
  { key: "Ctrl->", run: expandSelectionBlock, preventDefault: true },
  // Em teclados ABNT2/US, ">" pode chegar pelo evento como Shift+".".
  { key: "Ctrl-Shift-.", run: expandSelectionBlock, preventDefault: true },
]);
