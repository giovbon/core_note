import { Icon, type IconName } from "./Icons";
import { Dialog, IconButton } from "../ui";
import "./NoteTypeDialog.css";

export type NoteType = "text" | "code" | "drawing" | "spreadsheet" | "mindmap";
const types: { type: NoteType; title: string; description: string; icon: IconName }[] = [
  { type: "text", title: "Texto", description: "Texto formatado, listas e links.", icon: "file-text" },
  { type: "mindmap", title: "Mapa mental", description: "Mapa mental editável com Mind Elixir.", icon: "mindmap" },
  { type: "drawing", title: "Desenho", description: "Desenho livre e diagramas com Excalidraw.", icon: "drawing" },
  { type: "spreadsheet", title: "Planilha", description: "Tabela editável com Tabulator.", icon: "table" },
  { type: "code", title: "Código", description: "Código-fonte com destaque de sintaxe.", icon: "code" },
];

export default function NoteTypeDialog(props: { onClose: () => void; onChoose: (type: NoteType) => void }) {
  return (
    <Dialog
      class="note-type-dialog"
      placement="right"
      labelledBy="note-type-title"
      onClose={props.onClose}
      render={(dialog) => (
        <div class="note-type-panel">
          <header class="note-type-header">
            <div>
              <h2 id="note-type-title" class="ds-dialog-title">Nova nota</h2>
              <p class="ds-dialog-subtitle">Escolha o tipo para começar.</p>
            </div>
            <IconButton label="Fechar" onClick={() => dialog.close()}>
              <Icon name="x" size={18} />
            </IconButton>
          </header>
          <div class="note-type-options">
            {types.map(item => (
              <button class="note-type-option" type="button" onClick={() => dialog.close(() => props.onChoose(item.type))}>
                <span class="note-type-icon"><Icon name={item.icon} size={22} /></span>
                <span class="note-type-copy"><strong>{item.title}</strong><small>{item.description}</small></span>
                <Icon name="chevron-right" size={18} />
              </button>
            ))}
          </div>
        </div>
      )}
    />
  );
}
