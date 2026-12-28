import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";
import "./ConfirmDialog.css";

interface Props {
  title: string;
  description: string;
  confirmLabel?: string;
  cancelLabel?: string;
  onConfirm: () => void;
  onClose: () => void;
}

/** Confirmação destrutiva com o mesmo padrão visual do diálogo de captura web. */
export default function ConfirmDialog(props: Props) {
  return (
    <Dialog
      class="confirm-dialog"
      labelledBy="confirm-dialog-title"
      onClose={props.onClose}
      render={(dialog) => (
        <div class="confirm-panel">
          <header class="confirm-header">
            <div class="confirm-symbol" aria-hidden="true"><Icon name="trash" size={20} /></div>
            <div class="confirm-heading">
              <h2 id="confirm-dialog-title" class="ds-dialog-title">{props.title}</h2>
              <p class="ds-dialog-subtitle">{props.description}</p>
            </div>
            <IconButton label="Fechar" onClick={() => dialog.close()}>
              <Icon name="x" size={18} />
            </IconButton>
          </header>
          <footer class="confirm-actions">
            <Button variant="ghost" onClick={() => dialog.close()}>{props.cancelLabel ?? "Cancelar"}</Button>
            <Button variant="danger" onClick={() => dialog.close(() => props.onConfirm())}>
              {props.confirmLabel ?? "Confirmar"}
            </Button>
          </footer>
        </div>
      )}
    />
  );
}
