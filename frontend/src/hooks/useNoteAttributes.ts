import { createSignal, type Accessor, type Setter } from "solid-js";
import { api, type Attribute, type AttributeUpdate, type InheritedAttribute, type Note, type SuggestedTag } from "../api";

interface NoteAttributesDependencies {
  note: Accessor<Note | null>;
  selectedId: Accessor<string | null>;
  setMessage: Setter<string>;
  loadNoteRecommendations: (id: string) => void;
}

export function createNoteAttributes(deps: NoteAttributesDependencies) {
  const { note, selectedId, setMessage, loadNoteRecommendations } = deps;
  const [attributes, setAttributes] = createSignal<Attribute[]>([]);
  const [inheritedAttributes, setInheritedAttributes] = createSignal<InheritedAttribute[]>([]);
  const [inheritedAttributeError, setInheritedAttributeError] = createSignal("");
  const [attributeName, setAttributeName] = createSignal("");
  const [attributeValue, setAttributeValue] = createSignal("");
  const [attributeInheritable, setAttributeInheritable] = createSignal(false);

  async function addAttribute(event: SubmitEvent) {
    event.preventDefault();
    const current = note();
    const name = attributeName().trim();
    const value = attributeValue().trim();
    if (!current || !name) return;

    try {
      const created = await api.createAttribute(current.id, {
        name,
        value,
        isInheritable: attributeInheritable(),
      });
      if (selectedId() === current.id) {
        setAttributes((items) => [...items, created]);
        loadNoteRecommendations(current.id);
      }
      setAttributeName("");
      setAttributeValue("");
      setAttributeInheritable(false);
      setMessage("Tag adicionada");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar a tag");
    }
  }

  async function updateAttribute(attributeId: string, input: AttributeUpdate): Promise<boolean> {
    try {
      const updated = await api.updateAttribute(attributeId, input);
      if (selectedId() === updated.noteId) {
        setAttributes((items) => items.map((item) => item.id === attributeId ? updated : item));
        if (input.name !== undefined || input.value !== undefined) {
          loadNoteRecommendations(updated.noteId);
        }
      }
      setMessage("Tag atualizada");
      return true;
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível atualizar a tag");
      return false;
    }
  }

  async function removeAttribute(attributeId: string) {
    try {
      await api.deleteAttribute(attributeId);
      setAttributes((items) => items.filter((item) => item.id !== attributeId));
      const currentId = selectedId();
      if (currentId) loadNoteRecommendations(currentId);
      setMessage("Tag removida");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível remover a tag");
    }
  }

  async function addSuggestedTag(tag: SuggestedTag) {
    const current = note();
    if (!current) return;
    const alreadyExists = attributes().some((item) =>
      item.name.trim().toLocaleLowerCase() === tag.name.trim().toLocaleLowerCase() &&
      item.value.trim().toLocaleLowerCase() === tag.value.trim().toLocaleLowerCase(),
    );
    if (alreadyExists) return;
    try {
      const created = await api.createAttribute(current.id, { name: tag.name, value: tag.value, isInheritable: false });
      if (selectedId() !== current.id) return;
      setAttributes((items) => [...items, created]);
      loadNoteRecommendations(current.id);
      setMessage("Tag adicionada");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar a tag sugerida");
    }
  }

  return {
    attributes,
    setAttributes,
    inheritedAttributes,
    setInheritedAttributes,
    inheritedAttributeError,
    setInheritedAttributeError,
    attributeName,
    setAttributeName,
    attributeValue,
    setAttributeValue,
    attributeInheritable,
    setAttributeInheritable,
    addAttribute,
    updateAttribute,
    removeAttribute,
    addSuggestedTag,
  };
}
