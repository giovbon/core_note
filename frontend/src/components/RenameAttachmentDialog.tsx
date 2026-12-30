import { Show } from "solid-js";
import type { Attachment } from "../api";
import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";
import "./RenameAttachmentDialog.css";

interface RenameAttachmentDialogProps {
  attachment: Attachment;
  draft: string;
  error: string;
  busy: boolean;
  onDraftChange: (value: string) => void;
  onSave: () => void;
  onClose: () => void;
}

export default function RenameAttachmentDialog(props: RenameAttachmentDialogProps) {
  return (
    <Dialog
      class="rename-attachment-dialog"
      labelledBy="rename-attachment-title"
      canClose={() => !props.busy}
      onClose={props.onClose}
      render={(dialog) => (
        <form
          class="rename-panel"
          onSubmit={(event) => {
            event.preventDefault();
            props.onSave();
          }}
        >
          <header class="rename-header">
            <div class="rename-symbol" aria-hidden="true"><Icon name="edit" size={18} /></div>
            <div class="rename-heading">
              <h2 id="rename-attachment-title" class="ds-dialog-title">Renomear anexo</h2>
              <p class="ds-dialog-subtitle">{props.attachment.fileName}</p>
            </div>
            <IconButton label="Fechar" disabled={props.busy} onClick={() => dialog.close()}>
              <Icon name="x" size={18} />
            </IconButton>
          </header>
          <label class="rename-label" for="rename-attachment-input">Nome do anexo</label>
          <input
            id="rename-attachment-input"
            class="ds-input rename-input"
            value={props.draft}
            disabled={props.busy}
            autofocus
            onInput={(event) => props.onDraftChange(event.currentTarget.value)}
          />
          <Show when={props.error}>
            <p class="rename-error" role="alert">{props.error}</p>
          </Show>
          <footer class="rename-actions">
            <Button variant="ghost" type="button" disabled={props.busy} onClick={() => dialog.close()}>Cancelar</Button>
            <Button variant="primary" type="submit" disabled={props.busy}>{props.busy ? "Salvando…" : "Salvar nome"}</Button>
          </footer>
        </form>
      )}
    />
  );
}
