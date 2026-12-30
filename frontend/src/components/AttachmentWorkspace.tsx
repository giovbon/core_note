import type { Accessor, Setter } from "solid-js";
import { Show } from "solid-js";
import { api, type Attachment } from "../api";
import { Dialog } from "../ui";
import { Icon } from "./Icons";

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
  return (
    <Dialog
      class="attachment-workspace-dialog"
      labelledBy="attachment-workspace-title"
      onClose={props.onClose}
      render={(dialog) => (
        <div class="attachment-workspace-panel">
          <article class={props.isPdf(attachment()) ? "note-editor file-note pdf-note" : "note-editor file-note"}>
            <header class={props.isPdf(attachment()) ? (props.pdfHeaderCollapsed() ? "file-note-header pdf-header collapsed" : "file-note-header pdf-header") : "file-note-header"}>
              <div class="file-note-header-info">
                <Show when={props.renaming()} fallback={
                  <h2 id="attachment-workspace-title" class="file-note-title">{attachment().fileName}</h2>
                }>
                  <input
                    ref={(element) => queueMicrotask(() => {
                      if (document.activeElement !== element) { element.focus(); element.select(); }
                    })}
                    class="ds-input file-note-rename-input"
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
                <p class="note-meta">{props.kindLabel(attachment())} · {props.formatSize(attachment().size)} · {new Date(attachment().createdAt).toLocaleString("pt-BR")}</p>
                <p class="file-note-origin">
                  <Show when={attachment().parentId} fallback={<>Na raiz · origem{" "}
                    <button class="link-button" type="button" onClick={() => props.onOpenNote(attachment().noteId)}>{props.noteTitleById(attachment().noteId)}</button>
                  </>}>
                    {(parentId) => <>Anexo da nota{" "}
                      <button class="link-button" type="button" onClick={() => props.onOpenNote(parentId())}>{props.noteTitleById(parentId())}</button>
                    </>}
                  </Show>
                </p>
              </div>
              <div class="file-note-actions">
                <Show when={props.message()}><span class="save-message">{props.message()}</span></Show>
                <Show when={props.renaming()} fallback={
                  <button class="button button-ghost" type="button" title="Renomear arquivo" onClick={() => props.onStartRename(attachment())}>
                    <Icon name="edit" size={14} /><span>Renomear</span>
                  </button>
                }>
                  <button class="button button-primary" type="button" disabled={props.renameBusy()} onClick={props.onSaveRename}>
                    <Icon name="check" size={14} /><span>Salvar nome</span>
                  </button>
                  <button class="button button-ghost" type="button" disabled={props.renameBusy()} onClick={props.onCancelRename}>Cancelar</button>
                </Show>
                <Show when={attachment().mediaType.startsWith("image/")}>
                  <button class="button button-ghost" type="button" title="Ver imagem ampliada em tela cheia" onClick={props.onOpenImage}>
                    <Icon name="maximize" size={14} /><span>Ampliar</span>
                  </button>
                </Show>
                <button class="button button-ghost danger" type="button" disabled={props.renameBusy()} onClick={() => props.onDelete(attachment())}>
                  <Icon name="trash" size={14} /><span>Excluir</span>
                </button>
                <a class="button button-ghost" href={props.isPdf(attachment()) ? api.attachmentPreviewUrl(attachment().id) : api.attachmentDownloadUrl(attachment().id)} target="_blank" rel="noreferrer">
                  <Icon name="external" size={14} /><span>Abrir</span>
                </a>
                <a class="button button-primary" href={api.attachmentDownloadUrl(attachment().id)} download={attachment().fileName}>
                  <Icon name="download" size={14} /><span>Baixar</span>
                </a>
                <button class="icon-button" type="button" title="Fechar arquivo" aria-label="Fechar arquivo" onClick={() => dialog.close()}>
                  <Icon name="x" size={16} />
                </button>
                <Show when={props.isPdf(attachment())}>
                  <button class="pdf-header-toggle" type="button"
                    title={props.pdfHeaderCollapsed() ? "Mostrar informações do PDF" : "Recolher informações do PDF"}
                    aria-label={props.pdfHeaderCollapsed() ? "Mostrar informações do PDF" : "Recolher informações do PDF"}
                    aria-expanded={props.pdfHeaderCollapsed() ? "false" : "true"} aria-controls="pdf-preview-content"
                    onClick={props.onTogglePdfHeader}>
                    <Icon name={props.pdfHeaderCollapsed() ? "chevron-down" : "chevron-up"} size={14} />
                  </button>
                </Show>
              </div>
            </header>
            <Show when={attachment().mediaType.startsWith("image/")}>
              <div class="file-preview"><img src={api.attachmentDownloadUrl(attachment().id)} alt={attachment().fileName} title="Clique para ampliar" onClick={props.onOpenImage} /></div>
            </Show>
            <Show when={props.isPdf(attachment())}>
              <div class="pdf-preview" id="pdf-preview-content"><iframe src={api.attachmentPreviewUrl(attachment().id)} title={attachment().fileName} /></div>
            </Show>
            <Show when={!attachment().mediaType.startsWith("image/") && !props.isPdf(attachment())}>
              <div class="file-preview file-generic-preview">
                <div class="file-note-icon"><Icon name={props.attachmentIcon(attachment())} size={24} /></div>
                <p>Pré-visualização não disponível para este tipo de arquivo.</p>
              </div>
            </Show>
          </article>
        </div>
      )}
    />
  );
}
