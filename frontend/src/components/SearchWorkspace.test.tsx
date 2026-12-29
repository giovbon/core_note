import { afterEach, describe, expect, it, vi } from "vitest";
import { createSignal } from "solid-js";
import { render } from "@solidjs/web";
import SearchWorkspace, { type SearchSession } from "./SearchWorkspace";
import type { HybridSearchResult } from "../api";

const result: HybridSearchResult = {
  noteId: "note-1", title: "Nota encontrada", type: "text",
  updatedAt: "2026-12-29T00:00:00Z", snippet: "trecho encontrado",
  highlights: [{ start: 7, end: 16, kind: "text" }], matchType: "both", score: 0.92,
};

const session: SearchSession = {
  id: "search-1", query: "consulta", loading: false, error: "",
  response: { results: [result], total: 1, semanticStatus: "ready" },
};

describe("SearchWorkspace", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  function mount(value: SearchSession | null) {
    const [active] = createSignal(value);
    const onOpenNote = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => <SearchWorkspace
      session={active}
      getSnippetParts={(item) => [{ text: item.snippet.slice(0, 7) }, { text: item.snippet.slice(7), kind: "text" }]}
      onOpenNote={onOpenNote}
    />, container);
    return { root: container, onOpenNote };
  }

  it("exibe resultados, tipo de correspondência e destaque textual", () => {
    const { root } = mount(session);
    expect(root.querySelector(".search-workspace-header h1")?.textContent).toBe("consulta");
    expect(root.querySelector(".search-result-card strong")?.textContent).toBe("Nota encontrada");
    expect(root.querySelector(".search-match-badge")?.textContent).toBe("Termos + semântica");
    expect(root.querySelector("mark.search-highlight")?.textContent).toBe("encontrado");
  });

  it("encaminha a abertura da nota selecionada", () => {
    const { root, onOpenNote } = mount(session);
    root.querySelector<HTMLButtonElement>(".search-result-card")!.click();
    expect(onOpenNote).toHaveBeenCalledWith("note-1");
  });

  it("mostra orientação quando não há pesquisa ativa", () => {
    const { root } = mount(null);
    expect(root.querySelector(".search-workspace-empty")?.textContent).toContain("Nenhuma pesquisa selecionada");
  });
});
