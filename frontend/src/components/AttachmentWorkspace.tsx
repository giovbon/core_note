import type { Accessor, Setter } from "solid-js";
import { Show } from "solid-js";
import { api, type Attachment } from "../api";
import { Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";
import "./AttachmentWorkspace.css";

interface AttachmentWorkspaceProps {
  attachment: Accessor<Attachment>;
  message: Accessor<string>;
  renaming: Accessor<boolean>;
  nameDraft: Accessor<string>;
  setNameDraft: Setter<string>;
  renameBusy: Accessor<boolean>;
  pdfHeaderCollapsed: Accessor<boolean>;
  isPdf: (attachment: Attachment) => boolean;
  kindLabel: (attachment: Attachment) => string;
  formatSize: (size: number) => string;
  attachmentIcon: (attachment: Attachment) => "image" | "paperclip";
  noteTitleById: (id: string) => string;
  onStartRename: (attachment: Attachment) => void;
  onSaveRename: () => void;
  onCancelRename: () => void;
  onDelete: (attachment: Attachment) => void;
  onOpenImage: () => void;
  onOpenNote: (id: string) => void;
  onTogglePdfHeader: () => void;
  onClose: () => void;
}

export default function AttachmentWorkspace(props: AttachmentWorkspaceProps) {
  const attachment = props.attachment;
  const isImage = () => attachment().mediaType.startsWith("image/");
  const pdf = () => props.isPdf(attachment());
  return (
    <Dialog
      class="attachment-workspace-dialog"
      placement="right"
      labelledBy="attachment-workspace-title"
      onClose={props.onClose}
      render={(dialog) => (
        <div class="attachment-workspace-panel">
          <header class="attachment-workspace-header">
            <div class="attachment-workspace-heading">
              <Show when={!pdf() || !props.pdfHeaderCollapsed()}>
                <Show when={props.renaming()} fallback={
                  <h2 id="attachment-workspace-title" class="ds-dialog-title attachment-workspace-title">{attachment().fileName}</h2>
                }>
                  <input
                    ref={(element) => queueMicrotask(() => {
                      if (document.activeElement !== element) { element.focus(); element.select(); }
                    })}
                    class="ds-input attachment-workspace-rename"
                    id="attachment-workspace-title"
                    aria-label="Nome do anexo"
                    value={props.nameDraft()}
                    disabled={props.renameBusy()}
                    autofocus
                    onInput={(event) => props.setNameDraft(event.currentTarget.value)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter") { event.preventDefault(); props.onSaveRename(); }
                      else if (event.key === "Escape") { event.preventDefault(); props.onCancelRename(); }
                    }}
                  />
                </Show>
                <p class="ds-dialog-subtitle attachment-workspace-meta">
                  {props.kindLabel(attachment())} · {props.formatSize(attachment().size)} · {new Date(attachment().createdAt).toLocaleString("pt-BR")}
                </p>
                <p class="attachment-workspace-origin">
                  <Show when={attachment().parentId} fallback={<>Na raiz · origem{" "}
                    <button class="link-button" type="button" onClick={() => props.onOpenNote(attachment().noteId)}>{props.noteTitleById(attachment().noteId)}</button>
                  </>}>
                    {(parentId) => <>Anexo da nota{" "}
                      <button class="link-button" type="button" onClick={() => props.onOpenNote(parentId())}>{props.noteTitleById(parentId())}</button>
                    </>}
                  </Show>
                </p>
              </Show>
            </div>
            <div class="attachment-workspace-header-actions">
              <Show when={pdf()}>
                <IconButton
                  label={props.pdfHeaderCollapsed() ? "Mostrar informações do PDF" : "Recolher informações do PDF"}
                  onClick={props.onTogglePdfHeader}
                >
                  <Icon name={props.pdfHeaderCollapsed() ? "chevron-down" : "chevron-up"} size={17} />
                </IconButton>
              </Show>
              <IconButton label="Fechar arquivo" onClick={() => dialog.close()}>
                <Icon name="x" size={18} />
              </IconButton>
            </div>
          </header>

          <div class={`attachment-workspace-preview${pdf() ? " is-pdf" : ""}`}>
            <Show when={isImage()}>
              <div class="attachment-image-preview">
                <img src={api.attachmentDownloadUrl(attachment().id)} alt={attachment().fileName} title="Clique para ampliar" onClick={props.onOpenImage} />
              </div>
            </Show>
            <Show when={pdf()}>
              <iframe src={api.attachmentPreviewUrl(attachment().id)} title={attachment().fileName} />
            </Show>
            <Show when={!isImage() && !pdf()}>
              <div class="attachment-generic-preview">
                <span class="attachment-generic-icon"><Icon name={props.attachmentIcon(attachment())} size={28} /></span>
                <p>Pré-visualização não disponível para este tipo de arquivo.</p>
              </div>
            </Show>
          </div>

          <footer class="attachment-workspace-footer">
            <div class="attachment-workspace-status" role="status">{props.message()}</div>
            <div class="attachment-workspace-actions">
              <Show when={props.renaming()} fallback={
                <button class="button button-ghost" type="button" disabled={props.renameBusy()} onClick={() => props.onStartRename(attachment())}>
                  <Icon name="edit" size={14} /><span>Renomear</span>
                </button>
              }>
                <button class="button button-ghost" type="button" disabled={props.renameBusy()} onClick={props.onCancelRename}>Cancelar</button>
                <button class="button button-primary" type="button" disabled={props.renameBusy()} onClick={props.onSaveRename}>
                  <Icon name="check" size={14} /><span>Salvar nome</span>
                </button>
              </Show>
              <Show when={isImage()}>
                <button class="button button-ghost" type="button" title="Ampliar imagem" onClick={props.onOpenImage}>
                  <Icon name="maximize" size={14} /><span>Ampliar</span>
                </button>
              </Show>
              <button class="button button-ghost danger" type="button" disabled={props.renameBusy()} onClick={() => props.onDelete(attachment())}>
                <Icon name="trash" size={14} /><span>Excluir</span>
              </button>
              <a class="button button-ghost" href={pdf() ? api.attachmentPreviewUrl(attachment().id) : api.attachmentDownloadUrl(attachment().id)} target="_blank" rel="noreferrer">
                <Icon name="external" size={14} /><span>Abrir</span>
              </a>
              <a class="button button-primary" href={api.attachmentDownloadUrl(attachment().id)} download={attachment().fileName}>
                <Icon name="download" size={14} /><span>Baixar</span>
              </a>
            </div>
          </footer>
        </div>
      )}
    />
  );
}
