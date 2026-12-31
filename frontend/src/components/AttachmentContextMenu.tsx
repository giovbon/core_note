import type { Accessor } from "solid-js";
import { Show } from "solid-js";
import { api, type Attachment } from "../api";
import { Icon } from "./Icons";
import type { AttachmentMenuAnchor } from "./TreeItem";

interface AttachmentContextMenuProps {
  menu: Accessor<AttachmentMenuAnchor | null>;
  attachmentBusy: Accessor<boolean>;
  isPdf: (attachment: Attachment) => boolean;
  isEpub: (attachment: Attachment) => boolean;
  onOpenAttachment: (attachment: Attachment) => void;
  onClose: () => void;
  onRename: (attachment: Attachment) => void;
  onDelete: (attachment: Attachment) => void;
}

export default function AttachmentContextMenu(props: AttachmentContextMenuProps) {
  return (
    <Show when={props.menu()}>
      {(menu) => (
        <div class="menu-layer" onPointerDown={props.onClose}>
          <div class="context-menu" role="menu" aria-label={`Ações de ${menu().attachment.fileName}`}
            style={{
              left: `${Math.max(8, Math.min(menu().x - 212, window.innerWidth - 224))}px`,
              top: `${Math.max(8, Math.min(menu().y, window.innerHeight - 220))}px`,
            }}
            onPointerDown={(event) => event.stopPropagation()}>
            <div class="context-menu-title">{menu().attachment.fileName}</div>
            <button class="context-menu-item" type="button" role="menuitem" onClick={() => props.onRename(menu().attachment)}>
              <Icon name="edit" size={14} /><span>Renomear</span>
            </button>
            <Show when={props.isEpub(menu().attachment)} fallback={
              <a
                class="context-menu-item"
                role="menuitem"
                href={props.isPdf(menu().attachment)
                  ? api.attachmentPreviewUrl(menu().attachment.id)
                  : api.attachmentDownloadUrl(menu().attachment.id)}
                target="_blank"
                rel="noreferrer"
                onClick={props.onClose}
              >
                <Icon name="external" size={14} /><span>Abrir</span>
              </a>
            }>
              <button
                class="context-menu-item"
                type="button"
                role="menuitem"
                onClick={() => props.onOpenAttachment(menu().attachment)}
              >
                <Icon name="external" size={14} /><span>Abrir</span>
              </button>
            </Show>
            <a
              class="context-menu-item"
              role="menuitem"
              href={api.attachmentDownloadUrl(menu().attachment.id)}
              download={menu().attachment.fileName}
              onClick={props.onClose}
            >
              <Icon name="download" size={14} /><span>Baixar</span>
            </a>
            <div class="context-menu-divider" />
            <button
              class="context-menu-item danger"
              type="button"
              role="menuitem"
              disabled={props.attachmentBusy()}
              onClick={() => props.onDelete(menu().attachment)}
            >
              <Icon name="trash" size={14} /><span>Excluir anexo</span>
            </button>
          </div>
        </div>
      )}
    </Show>
  );
}
