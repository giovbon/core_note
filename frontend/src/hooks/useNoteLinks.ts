import { createSignal, type Accessor } from "solid-js";
import { api, type SearchResult } from "../api";

export function createNoteLinks(selectedId: Accessor<string | null>) {
  const [backlinks, setBacklinks] = createSignal<SearchResult[]>([]);
  const [backlinkError, setBacklinkError] = createSignal("");
  const [outgoingLinks, setOutgoingLinks] = createSignal<SearchResult[]>([]);
  const [outgoingLinkError, setOutgoingLinkError] = createSignal("");
  let noteLinksRequest = 0;

  function refreshNoteLinks(id: string) {
    const request = ++noteLinksRequest;
    void Promise.allSettled([api.backlinks(id), api.links(id)]).then(([backlinksResult, linksResult]) => {
      if (request !== noteLinksRequest || selectedId() !== id) return;
      if (backlinksResult.status === "fulfilled") {
        setBacklinks(backlinksResult.value);
        setBacklinkError("");
      } else {
        setBacklinkError(backlinksResult.reason instanceof Error ? backlinksResult.reason.message : "Falha ao carregar backlinks");
      }
      if (linksResult.status === "fulfilled") {
        setOutgoingLinks(linksResult.value);
        setOutgoingLinkError("");
      } else {
        setOutgoingLinkError(linksResult.reason instanceof Error ? linksResult.reason.message : "Falha ao carregar links de saída");
      }
    });
  }

  return {
    backlinks, setBacklinks, backlinkError, setBacklinkError,
    outgoingLinks, setOutgoingLinks, outgoingLinkError, setOutgoingLinkError,
    refreshNoteLinks,
  };
}
