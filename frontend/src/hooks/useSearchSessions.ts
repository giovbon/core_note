import { createMemo, createSignal, type Setter } from "solid-js";
import { api, type HybridSearchResult } from "../api";
import type { SearchSession } from "../components/SearchWorkspace";
import type { TreeMenuAnchor } from "../components/TreeItem";
import type { SidebarMode } from "./useSidebarLayout";

interface SearchSessionDependencies {
  focusSearchInput: () => void;
  setSidebarMode: Setter<SidebarMode>;
  setMainView: Setter<"note" | "search">;
  closeMobileSidebar: () => void;
  setTreeMenu: Setter<TreeMenuAnchor | null>;
}

export function createSearchSessions(deps: SearchSessionDependencies) {
  const { focusSearchInput, setSidebarMode, setMainView, closeMobileSidebar, setTreeMenu } = deps;
  const [searchQuery, setSearchQuery] = createSignal("");
  const [searchSessions, setSearchSessions] = createSignal<SearchSession[]>([]);
  const [activeSearchId, setActiveSearchId] = createSignal<string | null>(null);
  const activeSearchSession = createMemo(() => searchSessions().find(item => item.id === activeSearchId()) ?? null);
  let searchSessionSerial = 0;

  async function loadSearchSession(id: string, query: string) {
    setSearchSessions(current => current.map(item => item.id === id
      ? { ...item, loading: true, error: "" }
      : item));
    try {
      const response = await api.hybridSearch(query);
      setSearchSessions(current => current.map(item => item.id === id
        ? { ...item, response, loading: false, error: "" }
        : item));
    } catch (error) {
      setSearchSessions(current => current.map(item => item.id === id
        ? { ...item, loading: false, error: error instanceof Error ? error.message : "Falha na pesquisa" }
        : item));
    }
  }

  function search(event: SubmitEvent) {
    event.preventDefault();
    const query = searchQuery().trim();
    setTreeMenu(null);
    if (!query) return;
    const id = `search-${Date.now()}-${++searchSessionSerial}`;
    setSearchSessions(current => [...current, { id, query, response: null, loading: true, error: "" }]);
    setActiveSearchId(id);
    setSidebarMode("search");
    setMainView("search");
    void loadSearchSession(id, query);
  }

  function selectSearchSession(id: string) {
    setActiveSearchId(id);
    setSidebarMode("search");
    setMainView("search");
    closeMobileSidebar();
    const session = searchSessions().find(item => item.id === id);
    if (session && !session.response && !session.loading) void loadSearchSession(id, session.query);
  }

  function closeSearchSession(id: string) {
    const remaining = searchSessions().filter(item => item.id !== id);
    setSearchSessions(remaining);
    if (activeSearchId() === id) {
      const next = remaining[remaining.length - 1];
      setActiveSearchId(next?.id ?? null);
      if (next) {
        setSidebarMode("search");
        setMainView("search");
      } else {
        setMainView("note");
      }
    }
  }

  function searchSnippetParts(result: HybridSearchResult): { text: string; kind?: string }[] {
    const chars = Array.from(result.snippet);
    const ranges = [...(result.highlights ?? [])]
      .filter(item => item.start >= 0 && item.end > item.start && item.start < chars.length)
      .sort((a, b) => a.start - b.start);
    const parts: { text: string; kind?: string }[] = [];
    let cursor = 0;
    for (const range of ranges) {
      const start = Math.min(range.start, chars.length);
      const end = Math.min(range.end, chars.length);
      if (start < cursor || end <= start) continue;
      if (start > cursor) parts.push({ text: chars.slice(cursor, start).join("") });
      parts.push({ text: chars.slice(start, end).join(""), kind: range.kind });
      cursor = end;
    }
    if (cursor < chars.length) parts.push({ text: chars.slice(cursor).join("") });
    return parts.length > 0 ? parts : [{ text: result.snippet }];
  }

  function clearSearch() {
    setSearchQuery("");
    focusSearchInput();
  }

  return {
    searchQuery,
    setSearchQuery,
    searchSessions,
    activeSearchId,
    activeSearchSession,
    search,
    selectSearchSession,
    closeSearchSession,
    searchSnippetParts,
    clearSearch,
  };
}
