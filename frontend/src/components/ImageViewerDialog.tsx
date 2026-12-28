import { api, type Attachment } from "../api";
import { Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";
import "./ImageViewerDialog.css";

export default function ImageViewerDialog(props: { attachment: Attachment; onClose: () => void }) {
  return (
    <Dialog
      class="image-viewer-dialog"
      labelledBy="image-viewer-title"
      onClose={props.onClose}
      render={(dialog) => (
        <div class="image-viewer-panel">
          <header class="image-viewer-header">
            <div class="image-viewer-heading">
              <span class="section-caption">Imagem ampliada</span>
              <h2 id="image-viewer-title" class="ds-dialog-title">{props.attachment.fileName}</h2>
            </div>
            <IconButton label="Fechar imagem ampliada" onClick={() => dialog.close()}>
              <Icon name="x" size={20} />
            </IconButton>
          </header>
          <div
            class="image-viewer-canvas"
            onClick={(event) => {
              if (event.target === event.currentTarget) dialog.close();
            }}
          >
            <img
              src={api.attachmentDownloadUrl(props.attachment.id)}
              alt={props.attachment.fileName}
            />
          </div>
        </div>
      )}
    />
  );
}
