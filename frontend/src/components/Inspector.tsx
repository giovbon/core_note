import type { Accessor } from "solid-js";
import { createSignal, For, Show } from "solid-js";
import type { Attribute, AttributeUpdate, InheritedAttribute, Note, NoteRecommendations, SearchResult, SuggestedTag } from "../api";
import { Icon } from "./Icons";

interface InspectorProps {
  mainView: Accessor<"note" | "search">;
  inspectorOpen: Accessor<boolean>;
  note: Accessor<Note | null>;
  title: Accessor<string>;
  attributes: Accessor<Attribute[]>;
  attributeName: Accessor<string>;
  setAttributeName: (value: string) => void;
  attributeValue: Accessor<string>;
  setAttributeValue: (value: string) => void;
  attributeInheritable: Accessor<boolean>;
  setAttributeInheritable: (value: boolean) => void;
  onAddAttribute: (event: SubmitEvent) => void;
  onUpdateAttribute: (id: string, input: AttributeUpdate) => Promise<boolean>;
  onRemoveAttribute: (id: string) => void;
  recommendations: Accessor<NoteRecommendations | null>;
  recommendationError: Accessor<string>;
  onOpenNote: (id: string) => void;
  onAddSuggestedTag: (tag: SuggestedTag) => void;
  inheritedAttributes: Accessor<InheritedAttribute[]>;
  inheritedAttributeError: Accessor<string>;
  backlinks: Accessor<SearchResult[]>;
  backlinkError: Accessor<string>;
  onRefreshBacklinks: () => void;
  outgoingLinks: Accessor<SearchResult[]>;
  outgoingLinkError: Accessor<string>;
  onRefreshLinks: () => void;
  onClose: () => void;
}

export default function Inspector(props: InspectorProps) {
  const [editingId, setEditingId] = createSignal<string | null>(null);
  const [editName, setEditName] = createSignal("");
  const [editValue, setEditValue] = createSignal("");
  const [editInheritable, setEditInheritable] = createSignal(false);
  const [savingEdit, setSavingEdit] = createSignal(false);

  function startEdit(attribute: Attribute) {
    setEditingId(attribute.id);
    setEditName(attribute.name);
    setEditValue(attribute.value);
    setEditInheritable(attribute.isInheritable);
  }

  function cancelEdit() {
    setEditingId(null);
    setSavingEdit(false);
  }

  async function saveEdit(event: SubmitEvent, attributeID: string) {
    event.preventDefault();
    const name = editName().trim();
    if (!name) return;
    setSavingEdit(true);
    const saved = await props.onUpdateAttribute(attributeID, {
      name,
      value: editValue().trim(),
      isInheritable: editInheritable(),
    });
    setSavingEdit(false);
    if (saved) setEditingId(null);
  }

  return (
    <Show when={props.mainView() === "note" && props.inspectorOpen() && props.note()}>
      <aside class="inspector" aria-label="Detalhes da nota">
        <div class="inspector-head">
          <div class="inspector-title">
            <span class="inspector-eyebrow">Detalhes</span>
            <h2>{props.title() || "Sem título"}</h2>
          </div>
          <button class="icon-button" type="button" title="Fechar detalhes" aria-label="Fechar detalhes" onClick={props.onClose}>
            <Icon name="x" size={15} />
          </button>
        </div>
        <div class="inspector-scroll">
          <section class="inspector-section attributes-panel">
            <div class="attributes-heading">
              <span>Tags</span>
              <span class="attribute-count">{props.attributes().length}</span>
            </div>
            <Show when={props.attributes().length > 0} fallback={<p class="attributes-empty">Nenhuma tag nesta nota.</p>}>
              <div class="attribute-list">
                <For each={props.attributes()}>
                  {(attribute) => (
                    <Show
                      when={editingId() === attribute.id}
                      fallback={(
                        <div class="attribute-chip">
                          <strong>{attribute.name}</strong>
                          <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                          <button
                            type="button"
                            class={attribute.isInheritable ? "attribute-inheritable-toggle active" : "attribute-inheritable-toggle"}
                            title={attribute.isInheritable ? "Não herdar para descendentes" : "Herdar para descendentes"}
                            aria-label={attribute.isInheritable ? `Desativar herança de ${attribute.name}` : `Herdar ${attribute.name} para descendentes`}
                            aria-pressed={attribute.isInheritable ? "true" : "false"}
                            onClick={() => void props.onUpdateAttribute(attribute.id, { isInheritable: !attribute.isInheritable })}
                          >
                            ↳
                          </button>
                          <button type="button" class="attribute-edit" title="Editar tag" aria-label="Editar tag" onClick={() => startEdit(attribute)}>
                            <Icon name="edit" size={12} />
                          </button>
                          <button type="button" class="attribute-remove" title="Remover tag" aria-label="Remover tag" onClick={() => props.onRemoveAttribute(attribute.id)}>
                            <Icon name="x" size={12} />
                          </button>
                        </div>
                      )}
                    >
                      <form class="attribute-edit-form" onSubmit={(event) => void saveEdit(event, attribute.id)}>
                        <div class="attribute-form-row">
                          <input class="ds-input" aria-label="Nome da tag" placeholder="Nome" value={editName()} onInput={(event) => setEditName(event.currentTarget.value)} />
                          <input class="ds-input" aria-label="Valor da tag" placeholder="Valor (opcional)" value={editValue()} onInput={(event) => setEditValue(event.currentTarget.value)} />
                        </div>
                        <div class="attribute-form-row">
                          <label class="attribute-inherit-option">
                            <input type="checkbox" checked={editInheritable()} onChange={(event) => setEditInheritable(event.currentTarget.checked)} />
                            Herdar para descendentes
                          </label>
                          <button class="button button-ghost" type="submit" disabled={savingEdit() || !editName().trim()}>Salvar</button>
                          <button class="button button-ghost" type="button" onClick={cancelEdit}>Cancelar</button>
                        </div>
                      </form>
                    </Show>
                  )}
                </For>
              </div>
            </Show>
            <form class="attribute-form" onSubmit={props.onAddAttribute}>
              <div class="attribute-form-row">
                <input class="ds-input" aria-label="Nome da tag" placeholder="Nome" value={props.attributeName()} onInput={(event) => props.setAttributeName(event.currentTarget.value)} />
              </div>
              <div class="attribute-form-row">
                <input class="ds-input" aria-label="Valor da tag" placeholder="Valor (opcional)" value={props.attributeValue()} onInput={(event) => props.setAttributeValue(event.currentTarget.value)} />
                <button class="button button-ghost" type="submit" disabled={!props.attributeName().trim()}>Adicionar</button>
              </div>
              <label class="attribute-inherit-option">
                <input type="checkbox" checked={props.attributeInheritable()} onChange={(event) => props.setAttributeInheritable(event.currentTarget.checked)} />
                Herdar para descendentes
              </label>
            </form>
          </section>

          <section class="inspector-section semantic-section">
            <div class="attributes-heading">
              <span>Notas relacionadas</span>
              <span class="attribute-count">{props.recommendations()?.relatedNotes.length ?? 0}</span>
            </div>
            <Show when={props.recommendationError()}>
              <p class="attributes-empty">{props.recommendationError()}</p>
            </Show>
            <Show when={props.recommendations()?.status === "indexing"}>
              <p class="attributes-empty">Preparando relações entre notas…</p>
            </Show>
            <Show when={props.recommendations()?.status === "unavailable"}>
              <p class="attributes-empty">Indexação semântica indisponível. Verifique se o worker está instalado.</p>
            </Show>
            <Show when={props.recommendations()?.status === "error"}>
              <p class="attributes-empty">Não foi possível indexar as notas. Consulte o log do servidor.</p>
            </Show>
            <Show when={props.recommendations()?.status === "ready"}>
              <Show when={(props.recommendations()?.relatedNotes.length ?? 0) > 0} fallback={<p class="attributes-empty">Ainda não há notas semelhantes.</p>}>
                <div class="semantic-note-list">
                  <For each={props.recommendations()?.relatedNotes ?? []}>
                    {(item) => (
                      <button type="button" class="semantic-note" onClick={() => props.onOpenNote(item.noteId)}>
                        <Icon name={item.type === "code" ? "code" : item.type === "drawing" ? "image" : item.type === "spreadsheet" ? "table" : "file-text"} size={13} />
                        <span>{item.title}</span>
                      </button>
                    )}
                  </For>
                </div>
              </Show>
            </Show>
            <div class="semantic-tags-heading">
              <span>Tags sugeridas</span>
              <span class="attribute-count">{props.recommendations()?.suggestedTags.length ?? 0}</span>
            </div>
            <Show when={props.recommendations()?.status === "ready" && (props.recommendations()?.suggestedTags.length ?? 0) > 0}>
              <div class="semantic-tag-list">
                <For each={props.recommendations()?.suggestedTags ?? []}>
                  {(tag) => (
                    <div class="semantic-tag">
                      <span class="semantic-tag-name">{tag.name}{tag.value ? `: ${tag.value}` : ""}</span>
                      <span class="semantic-tag-count" title={`Usada em ${tag.noteCount} notas semelhantes`}>{tag.noteCount}</span>
                      <button type="button" class="semantic-tag-add" title="Adicionar esta tag" aria-label={`Adicionar tag ${tag.name}`} onClick={() => props.onAddSuggestedTag(tag)}>
                        <Icon name="plus" size={12} />
                      </button>
                    </div>
                  )}
                </For>
              </div>
            </Show>
            <Show when={props.recommendations()?.status === "ready" && (props.recommendations()?.suggestedTags.length ?? 0) === 0}>
              <p class="attributes-empty">Nenhuma tag para sugerir.</p>
            </Show>
          </section>

          <section class="inspector-section">
            <div class="attributes-heading">
              <span>Tags herdadas</span>
              <span class="attribute-count">{props.inheritedAttributes().length}</span>
            </div>
            <Show when={props.inheritedAttributeError()}>
              <p class="attributes-empty">{props.inheritedAttributeError()}</p>
            </Show>
            <Show when={props.inheritedAttributes().length > 0} fallback={<p class="attributes-empty">Nenhuma tag herdável nos ancestrais.</p>}>
              <div class="attribute-list">
                <For each={props.inheritedAttributes()}>
                  {(attribute) => (
                    <div class="attribute-chip inherited" title={`Herdado de ${attribute.sourceNoteTitle}`}>
                      <strong>{attribute.name}</strong>
                      <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                      <span class="attribute-source">de {attribute.sourceNoteTitle}</span>
                    </div>
                  )}
                </For>
              </div>
            </Show>
          </section>

          <section class="inspector-section backlinks-panel">
            <div class="attributes-heading">
              <span>Backlinks</span>
              <span class="attribute-count">{props.backlinks().length}</span>
              <button type="button" class="icon-button small" title="Atualizar backlinks" aria-label="Atualizar backlinks" onClick={props.onRefreshBacklinks}>
                <Icon name="restore" size={13} />
              </button>
            </div>
            <Show when={props.backlinkError()}><p class="attributes-empty">{props.backlinkError()}</p></Show>
            <Show when={props.backlinks().length > 0} fallback={<p class="attributes-empty">Nenhuma nota aponta para esta nota.</p>}>
              <div class="backlink-list">
                <For each={props.backlinks()}>
                  {(item) => (
                    <button type="button" class="backlink-item" onClick={() => props.onOpenNote(item.noteId)}>
                      <Icon name={item.type === "code" ? "code" : item.type === "drawing" ? "image" : item.type === "spreadsheet" ? "table" : item.type === "mindmap" ? "link" : "file-text"} size={13} />
                      <span>{item.title}</span>
                    </button>
                  )}
                </For>
              </div>
            </Show>
          </section>

          <section class="inspector-section backlinks-panel links-panel">
            <div class="attributes-heading">
              <span>Links de saída</span>
              <span class="attribute-count">{props.outgoingLinks().length}</span>
              <button type="button" class="icon-button small" title="Atualizar links de saída" aria-label="Atualizar links de saída" onClick={props.onRefreshLinks}>
                <Icon name="restore" size={13} />
              </button>
            </div>
            <Show when={props.outgoingLinkError()}><p class="attributes-empty">{props.outgoingLinkError()}</p></Show>
            <Show when={props.outgoingLinks().length > 0} fallback={<p class="attributes-empty">Nenhum link de saída nesta nota.</p>}>
              <div class="backlink-list">
                <For each={props.outgoingLinks()}>
                  {(item) => (
                    <button type="button" class="backlink-item" onClick={() => props.onOpenNote(item.noteId)}>
                      <Icon name={item.type === "code" ? "code" : item.type === "drawing" ? "image" : "file-text"} size={13} />
                      <span>{item.title}</span>
                    </button>
                  )}
                </For>
              </div>
            </Show>
          </section>
        </div>
      </aside>
    </Show>
  );
}
