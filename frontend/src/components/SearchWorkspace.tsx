import type { Accessor } from "solid-js";
import { For, Show } from "solid-js";
import type { HybridSearchResult, HybridSearchResponse } from "../api";
import { Icon } from "./Icons";

export interface SearchSession {
  id: string;
  query: string;
  response: HybridSearchResponse | null;
  loading: boolean;
  error: string;
}

interface SearchWorkspaceProps {
  session: Accessor<SearchSession | null>;
  getSnippetParts: (result: HybridSearchResult) => { text: string; kind?: string }[];
  onOpenNote: (noteId: string) => void;
}

export default function SearchWorkspace(props: SearchWorkspaceProps) {
  return (
    <Show when={props.session()} fallback={
      <div class="search-workspace-empty">
        <img class="search-empty-mark" src="/brand/core-mark.png" alt="" aria-hidden="true" />
        <h2>Nenhuma pesquisa selecionada</h2>
        <p>Digite uma consulta no campo superior para iniciar uma pesquisa.</p>
      </div>
    }>
      {(session) => (
        <section class="search-workspace">
          <header class="search-workspace-header">
            <div>
              <span class="section-caption">Pesquisa</span>
              <h1>{session().query}</h1>
            </div>
            <span class="search-result-count">{session().loading ? "Pesquisando…" : `${session().response?.total ?? 0} resultados`}</span>
          </header>
          <Show when={session().loading}>
            <div class="search-loading" role="status">
              <span class="search-loading-spinner" />
              <span>Pesquisando notas e preparando a busca semântica…</span>
            </div>
          </Show>
          <Show when={session().error}>
            <p class="search-error" role="alert">{session().error}</p>
          </Show>
          <Show when={session().response?.semanticStatus === "unavailable"}>
            <p class="search-semantic-warning" role="status">
              {session().response?.semanticMessage || "Busca semântica indisponível; mostrando correspondências textuais."}
            </p>
          </Show>
          <Show when={!session().loading && !session().error && (session().response?.results.length ?? 0) === 0}>
            <p class="search-no-results">Nenhuma nota correspondeu à pesquisa.</p>
          </Show>
          <div class="search-result-list">
            <For each={session().response?.results ?? []}>
              {(result) => (
                <button type="button" class="search-result-card" onClick={() => props.onOpenNote(result.noteId)}>
                  <div class="search-result-card-heading">
                    <Icon name={result.type === "code" ? "code" : result.type === "drawing" ? "drawing" : result.type === "spreadsheet" ? "table" : result.type === "mindmap" ? "mindmap" : "file-text"} size={16} />
                    <strong>{result.title}</strong>
                    <span class={`search-match-badge ${result.matchType}`}>
                      {result.matchType === "both" ? "Termos + semântica" : result.matchType === "semantic" ? "Semântica" : "Termos"}
                    </span>
                  </div>
                  <p class="search-result-snippet">
                    <For each={props.getSnippetParts(result)}>
                      {(part) => part.kind
                        ? <mark class={`search-highlight ${part.kind}`}>{part.text}</mark>
                        : <span>{part.text}</span>}
                    </For>
                  </p>
                  <span class="search-result-meta">{new Date(result.updatedAt).toLocaleDateString("pt-BR")}</span>
                </button>
              )}
            </For>
          </div>
        </section>
      )}
    </Show>
  );
}
