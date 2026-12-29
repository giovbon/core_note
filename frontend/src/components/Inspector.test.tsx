import { afterEach, describe, expect, it, vi } from "vitest";
import { createSignal } from "solid-js";
import { render } from "@solidjs/web";
import Inspector from "./Inspector";
import type { Attribute, Note, NoteRecommendations, SearchResult } from "../api";

const note: Note = {
  id: "note-1", title: "Nota de teste", type: "text", mime: "text/plain",
  content: "", documentVersion: 1, createdAt: "2026-12-29T00:00:00Z", updatedAt: "2026-12-29T00:00:00Z",
};
const attribute: Attribute = {
  id: "attribute-1", noteId: note.id, name: "Tags", value: "teste",
  isInheritable: true, position: 0, createdAt: note.createdAt, updatedAt: note.updatedAt,
};
const recommendation: NoteRecommendations = {
  status: "ready",
  relatedNotes: [{ noteId: "related-1", title: "Nota relacionada", type: "text" }],
  suggestedTags: [{ name: "área", value: "desenvolvimento", noteCount: 2 }],
  indexedNotes: 10,
};
const backlink: SearchResult = {
  noteId: "backlink-1", title: "Nota que aponta aqui", type: "text", updatedAt: note.updatedAt, snippet: "",
};

describe("Inspector", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  function renderInspector() {
    const [mainView] = createSignal<"note" | "search">("note");
    const [inspectorOpen] = createSignal(true);
    const [currentNote] = createSignal<Note | null>(note);
    const [title] = createSignal(note.title);
    const [attributes] = createSignal<Attribute[]>([attribute]);
    const [attributeName, setAttributeName] = createSignal("");
    const [attributeValue, setAttributeValue] = createSignal("");
    const [attributeInheritable, setAttributeInheritable] = createSignal(false);
    const [recommendations] = createSignal<NoteRecommendations | null>(recommendation);
    const [recommendationError] = createSignal("");
    const [inheritedAttributes] = createSignal([]);
    const [inheritedAttributeError] = createSignal("");
    const [backlinks] = createSignal<SearchResult[]>([backlink]);
    const [backlinkError] = createSignal("");
    const [outgoingLinks] = createSignal<SearchResult[]>([]);
    const [outgoingLinkError] = createSignal("");
    const onAddAttribute = vi.fn((event: SubmitEvent) => event.preventDefault());
    const onUpdateAttribute = vi.fn(async () => true);
    const onRemoveAttribute = vi.fn();
    const onOpenNote = vi.fn();
    const onAddSuggestedTag = vi.fn();
    const onRefreshBacklinks = vi.fn();
    const onRefreshLinks = vi.fn();
    const onClose = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    const props = {
      mainView, inspectorOpen, note: currentNote, title, attributes, attributeName, setAttributeName,
      attributeValue, setAttributeValue, attributeInheritable, setAttributeInheritable,
      onAddAttribute, onUpdateAttribute, onRemoveAttribute, recommendations, recommendationError, onOpenNote,
      onAddSuggestedTag, inheritedAttributes, inheritedAttributeError, backlinks, backlinkError,
      onRefreshBacklinks, outgoingLinks, outgoingLinkError, onRefreshLinks, onClose,
    };
    dispose = render(() => <Inspector {...props} />, container!);
    return { root: container, onOpenNote, onAddSuggestedTag, onUpdateAttribute, onRemoveAttribute, onClose };
  }

  it("renderiza atributos, relações, tags sugeridas e backlinks", () => {
    const { root } = renderInspector();
    expect(root.querySelector(".inspector")?.textContent).toContain("Nota de teste");
    expect(root.querySelector(".attribute-chip")?.textContent).toContain("teste");
    expect(root.querySelector(".attribute-chip")?.textContent).not.toContain("Tags");
    expect(root.querySelector<HTMLInputElement>(".attribute-form input")?.placeholder).toBe("Adicionar tag");
    expect(root.querySelector<HTMLInputElement>('input[placeholder="Valor (opcional)"]')).toBeNull();
    expect(root.querySelector(".semantic-note")?.textContent).toContain("Nota relacionada");
    expect(root.querySelector(".semantic-tag")?.textContent).toContain("área");
    expect(root.querySelector(".backlink-item")?.textContent).toContain("Nota que aponta aqui");
    expect(root.textContent).toContain("Links de saída");
  });

  it("encaminha ações de navegação, tags, edição, remoção e fechamento", async () => {
    const { root, onOpenNote, onAddSuggestedTag, onUpdateAttribute, onRemoveAttribute, onClose } = renderInspector();
    root.querySelector<HTMLButtonElement>(".semantic-note")!.click();
    root.querySelector<HTMLButtonElement>(".semantic-tag-add")!.click();
    root.querySelector<HTMLButtonElement>(".attribute-inheritable-toggle")!.click();
    root.querySelector<HTMLButtonElement>(".attribute-remove")!.click();
    root.querySelector<HTMLButtonElement>(".attribute-edit")!.click();
    await Promise.resolve();
    const editInput = root.querySelector<HTMLInputElement>('input[aria-label="Tag"]')!;
    expect(editInput.value).toBe("teste");
    editInput.value = "Core";
    editInput.dispatchEvent(new Event("input", { bubbles: true }));
    root.querySelector<HTMLFormElement>(".attribute-edit-form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await Promise.resolve();
    expect(onUpdateAttribute).toHaveBeenCalledWith("attribute-1", { name: "Core", value: "", isInheritable: true });
    root.querySelector<HTMLButtonElement>('button[aria-label="Fechar detalhes"]')!.click();
    expect(onOpenNote).toHaveBeenCalledWith("related-1");
    expect(onAddSuggestedTag).toHaveBeenCalledWith(recommendation.suggestedTags[0]);
    expect(onUpdateAttribute).toHaveBeenCalledWith("attribute-1", { isInheritable: false });
    expect(onRemoveAttribute).toHaveBeenCalledWith("attribute-1");
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
