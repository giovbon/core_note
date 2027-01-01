import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import NoteEditorHeader from "./NoteEditorHeader";

describe("NoteEditorHeader", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  function mount(noteType: string) {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onToggleDrawingTitle = vi.fn();
    const onToggleTextTitle = vi.fn();
    const onToggleCodeTitle = vi.fn();
    dispose = render(() => (
      <NoteEditorHeader
        noteType={noteType}
        title="Nota de teste"
        updatedAt="2026-12-29T00:00:00Z"
        drawingTitleCollapsed={false}
        mapTitleCollapsed={false}
        sheetTitleCollapsed={false}
        textTitleCollapsed={false}
        codeTitleCollapsed={false}
        expanded={false}
        actions={<button type="button">Ação</button>}
        onTitleInput={vi.fn()}
        onToggleDrawingTitle={onToggleDrawingTitle}
        onToggleMapTitle={vi.fn()}
        onToggleSheetTitle={vi.fn()}
        onToggleTextTitle={onToggleTextTitle}
        onToggleCodeTitle={onToggleCodeTitle}
        onToggleExpanded={vi.fn()}
      />
    ), container);
    return { root: container, onToggleDrawingTitle, onToggleTextTitle, onToggleCodeTitle };
  }

  it("usa a barra compartilhada e a ação de expansão para desenhos", () => {
    const { root, onToggleDrawingTitle } = mount("drawing");
    expect(root.querySelector(".note-title-bar")).not.toBeNull();
    expect(root.querySelector(".drawing-title-bar")).not.toBeNull();
    expect(root.querySelector(".drawing-expand-button")).not.toBeNull();
    root.querySelector<HTMLButtonElement>('[aria-label="Recolher título"]')!.click();
    expect(onToggleDrawingTitle).toHaveBeenCalledOnce();
  });

  it("usa a barra compartilhada sem expansão para planilhas", () => {
    const { root } = mount("spreadsheet");
    expect(root.querySelector(".note-title-bar")).not.toBeNull();
    expect(root.querySelector(".drawing-expand-button")).toBeNull();
  });

  it("usa a mesma barra para notas de texto e código", () => {
    for (const noteType of ["text", "code"]) {
      const { root, onToggleTextTitle, onToggleCodeTitle } = mount(noteType);
      expect(root.querySelector(".note-title-bar")).not.toBeNull();
      expect(root.querySelector(".note-header")).not.toBeNull();
      expect(root.querySelector(".title-input")).not.toBeNull();
      root.querySelector<HTMLButtonElement>('[aria-label="Recolher título"]')!.click();
      if (noteType === "text") expect(onToggleTextTitle).toHaveBeenCalledOnce();
      else expect(onToggleCodeTitle).toHaveBeenCalledOnce();
      dispose?.();
      dispose = undefined;
      container?.remove();
      container = undefined;
    }
  });
});
