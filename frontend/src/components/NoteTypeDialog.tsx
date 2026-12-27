import { onSettled } from "solid-js";
import { Icon, type IconName } from "./Icons";
import "./NoteTypeDialog.css";

export type NoteType = "text" | "code" | "drawing" | "spreadsheet" | "mindmap";
const types: { type: NoteType; title: string; description: string; icon: IconName }[] = [
  { type: "text", title: "Texto", description: "Texto formatado, listas e links.", icon: "file-text" },
  { type: "mindmap", title: "Mapa mental", description: "Mapa mental editável com Mind Elixir.", icon: "link" },
  { type: "drawing", title: "Desenho", description: "Desenho livre e diagramas com Excalidraw.", icon: "image" },
  { type: "spreadsheet", title: "Planilha", description: "Tabela editável com Tabulator.", icon: "table" },
  { type: "code", title: "Código", description: "Código-fonte com destaque de sintaxe.", icon: "code" },
];

export default function NoteTypeDialog(props: { onClose: () => void; onChoose: (type: NoteType) => void }) {
  let dialog!: HTMLDialogElement;
  onSettled(() => { dialog.showModal(); });
  return (
    <dialog ref={dialog} class="note-type-dialog" aria-labelledby="note-type-title"
      onCancel={(event) => { event.preventDefault(); props.onClose(); }}
      onClick={(event) => { if (event.target === dialog) props.onClose(); }}>
      <div class="note-type-panel">
        <header class="note-type-header">
          <div><h2 id="note-type-title">Nova nota</h2><p>Escolha o tipo para começar.</p></div>
          <button class="icon-button" type="button" aria-label="Fechar" onClick={props.onClose}><Icon name="x" size={18} /></button>
        </header>
        <div class="note-type-options">
          {types.map(item => (
            <button class="note-type-option" type="button" onClick={() => props.onChoose(item.type)}>
              <span class="note-type-icon"><Icon name={item.icon} size={22} /></span>
              <span class="note-type-copy"><strong>{item.title}</strong><small>{item.description}</small></span>
              <Icon name="chevron-right" size={18} />
            </button>
          ))}
        </div>
      </div>
    </dialog>
  );
}
