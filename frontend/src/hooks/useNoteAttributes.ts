import { createSignal, type Accessor, type Setter } from "solid-js";
import { api, type Attribute, type InheritedAttribute, type Note, type SuggestedTag } from "../api";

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
    const rawValue = attributeValue().trim();
    if (!current || !name) return;

    const isTagsAttribute = name.toLocaleLowerCase() === "tags";
    const values = isTagsAttribute
      ? rawValue.split(",").map((value) => value.trim()).filter((value, index, items) =>
          value !== "" && items.findIndex((item) => item.toLocaleLowerCase() === value.toLocaleLowerCase()) === index,
        )
      : [rawValue];

    if (isTagsAttribute && values.length === 0) return;

    const created: Attribute[] = [];
    try {
      for (const value of values) {
        const duplicate = isTagsAttribute && attributes().some((item) =>
          item.name.trim().toLocaleLowerCase() === name.toLocaleLowerCase() &&
          item.value.trim().toLocaleLowerCase() === value.toLocaleLowerCase(),
        );
        if (duplicate) continue;
        created.push(await api.createAttribute(current.id, {
          name,
          value,
          isInheritable: attributeInheritable(),
        }));
      }

      if (selectedId() === current.id && created.length > 0) {
        setAttributes((items) => [...items, ...created]);
        loadNoteRecommendations(current.id);
      }
      if (created.length === 0 && isTagsAttribute) {
        setMessage("Todas as tags informadas já existem");
      } else {
        setAttributeName("");
        setAttributeValue("");
        setAttributeInheritable(false);
        setMessage(isTagsAttribute
          ? `${created.length} tag(s) adicionada(s)`
          : "Atributo adicionado");
      }
    } catch (error) {
      if (selectedId() === current.id) {
        if (created.length > 0) setAttributes((items) => [...items, ...created]);
        loadNoteRecommendations(current.id);
      }
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar o atributo");
    }
  }

  async function removeAttribute(attributeId: string) {
    try {
      await api.deleteAttribute(attributeId);
      setAttributes((items) => items.filter((item) => item.id !== attributeId));
      const currentId = selectedId();
      if (currentId) loadNoteRecommendations(currentId);
      setMessage("Atributo removido");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível remover o atributo");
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
    removeAttribute,
    addSuggestedTag,
  };
}
