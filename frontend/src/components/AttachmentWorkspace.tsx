import type { Accessor, Setter } from "solid-js";
import { Show, createSignal, onCleanup } from "solid-js";
import { api, type Attachment } from "../api";
import { Icon, type IconName } from "./Icons";
import PdfPreview from "./PdfPreview";
import EpubPreview from "./EpubPreview";

const MOBILE_PDF_QUERY = "(max-width: 760px)";

function createMobilePdfViewport(): Accessor<boolean> {
  const query = typeof window !== "undefined" && typeof window.matchMedia === "function"
    ? window.matchMedia(MOBILE_PDF_QUERY)
    : null;
  const initial = query ? query.matches : typeof window !== "undefined" && window.innerWidth <= 760;
  const [isMobile, setIsMobile] = createSignal(initial);
  if (query) {
    const onChange = (event: MediaQueryListEvent) => setIsMobile(event.matches);
    query.addEventListener("change", onChange);
    onCleanup(() => query.removeEventListener("change", onChange));
  }
  return isMobile;
}

interface AttachmentWorkspaceProps {
  attachment: Accessor<Attachment>;
  message: Accessor<string>;
  renaming: Accessor<boolean>;
  nameDraft: Accessor<string>;
  setNameDraft: Setter<string>;
  renameBusy: Accessor<boolean>;
  isPdf: (attachment: Attachment) => boolean;
  isEpub: (attachment: Attachment) => boolean;
  kindLabel: (attachment: Attachment) => string;
  formatSize: (size: number) => string;
  attachmentIcon: (attachment: Attachment) => IconName;
  noteTitleById: (id: string) => string;
  onStartRename: (attachment: Attachment) => void;
  onSaveRename: () => void;
  onCancelRename: () => void;
  onOpenImage: () => void;
  onOpenNote: (id: string) => void;
}

export default function AttachmentWorkspace(props: AttachmentWorkspaceProps) {
  const attachment = props.attachment;
  const mobilePdf = createMobilePdfViewport();
  return (
    <article class={
      props.isPdf(attachment()) ? "note-editor file-note pdf-note"
        : props.isEpub(attachment()) ? "note-editor file-note epub-note"
          : "note-editor file-note"
    }>
      <Show when={!props.isPdf(attachment())}>
        <header class="file-note-header">
          <div class="file-note-header-info">
            <Show when={props.renaming()} fallback={
              <h1 class="file-note-title">
                <button class="file-note-title-button" type="button" title="Clique para renomear" onClick={() => props.onStartRename(attachment())}>{attachment().fileName}</button>
              </h1>
            }>
              <input
                ref={(element) => queueMicrotask(() => {
                  if (document.activeElement !== element) { element.focus(); element.select(); }
                })}
                class="ds-input file-note-rename-input" aria-label="Nome do anexo"
                value={props.nameDraft()} disabled={props.renameBusy()} autofocus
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
            <Show when={props.renaming()}>
              <button class="button button-primary" type="button" disabled={props.renameBusy()} onClick={props.onSaveRename}><Icon name="check" size={14} /><span>Salvar nome</span></button>
              <button class="button button-ghost" type="button" disabled={props.renameBusy()} onClick={props.onCancelRename}>Cancelar</button>
            </Show>
            <Show when={attachment().mediaType.startsWith("image/")}>
              <button class="button button-ghost" type="button" title="Ver imagem ampliada em tela cheia" onClick={props.onOpenImage}><Icon name="maximize" size={14} /><span>Ampliar</span></button>
            </Show>
          </div>
        </header>
      </Show>
      <Show when={attachment().mediaType.startsWith("image/")}>
        <div class="file-preview"><img src={api.attachmentDownloadUrl(attachment().id)} alt={attachment().fileName} title="Clique para ampliar" onClick={props.onOpenImage} /></div>
      </Show>
      <Show when={props.isPdf(attachment())}>
        <Show when={mobilePdf()} fallback={
          <div class="pdf-preview" id="pdf-preview-content">
            <iframe src={api.attachmentPreviewUrl(attachment().id)} title={attachment().fileName} />
          </div>
        }>
          <PdfPreview attachment={attachment} />
        </Show>
      </Show>
      <Show when={props.isEpub(attachment())}>
        <EpubPreview attachment={attachment} />
      </Show>
      <Show when={!attachment().mediaType.startsWith("image/") && !props.isPdf(attachment()) && !props.isEpub(attachment())}>
        <div class="file-preview file-generic-preview">
          <div class="file-note-icon"><Icon name={props.attachmentIcon(attachment())} size={24} /></div>
          <p>Pré-visualização não disponível para este tipo de arquivo.</p>
        </div>
      </Show>
    </article>
  );
}
