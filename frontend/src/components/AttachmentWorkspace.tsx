import type { Accessor, Setter } from "solid-js";
import { Show, createSignal, createEffect, onCleanup } from "solid-js";
import { api, type Attachment } from "../api";
import { Icon, type IconName } from "./Icons";
import NoteTitleBar from "./NoteTitleBar";
import PdfPreview from "./PdfPreview";
import EpubPreview from "./EpubPreview";
import { createKeyedTitleCollapse } from "../hooks/useTitleCollapse";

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
  nameDraft: Accessor<string>;
  setNameDraft: Setter<string>;
  isPdf: (attachment: Attachment) => boolean;
  isEpub: (attachment: Attachment) => boolean;
  kindLabel: (attachment: Attachment) => string;
  formatSize: (size: number) => string;
  attachmentIcon: (attachment: Attachment) => IconName;
  noteTitleById: (id: string) => string;
  onTitleInput: (attachment: Attachment, value: string) => void;
  onTitleCommit: () => void;
  onOpenImage: () => void;
  onOpenNote: (id: string) => void;
}

export default function AttachmentWorkspace(props: AttachmentWorkspaceProps) {
  const attachment = props.attachment;
  const mobilePdf = createMobilePdfViewport();
  const { collapsed: titleCollapsed, toggle: toggleTitle } = createKeyedTitleCollapse(
    () => "notes-core.attachment-title-collapsed." + attachment().id,
  );
  let draftAttachmentId = "";
  createEffect(
    () => attachment().id,
    (id) => {
      const current = attachment();
      if (id !== draftAttachmentId) {
        if (draftAttachmentId) props.onTitleCommit();
        draftAttachmentId = id;
        props.setNameDraft(current.fileName);
      }
    },
  );
  onCleanup(() => props.onTitleCommit());
  return (
    <article class={
      attachment().mediaType.startsWith("image/") ? "note-editor file-note image-note"
        : props.isPdf(attachment()) ? "note-editor file-note pdf-note"
          : props.isEpub(attachment()) ? "note-editor file-note epub-note"
            : "note-editor file-note"
    }>
      <NoteTitleBar
        className="file-note-header"
        title={props.nameDraft()}
        titleFieldClass="file-note-title"
        titleLabel="Título do anexo"
        titlePlaceholder="Nome do arquivo"
        collapsed={titleCollapsed()}
        onToggleCollapsed={toggleTitle}
        onTitleInput={(value) => props.onTitleInput(attachment(), value)}
        onTitleBlur={props.onTitleCommit}
        meta={<>
          <span>{props.kindLabel(attachment())} · {props.formatSize(attachment().size)} · {new Date(attachment().createdAt).toLocaleString("pt-BR")}</span>
          <span class="file-note-origin">
            <Show when={attachment().parentId} fallback={<>Na raiz · origem{" "}
              <button class="link-button" type="button" onClick={() => props.onOpenNote(attachment().noteId)}>{props.noteTitleById(attachment().noteId)}</button>
            </>}>
              {(parentId) => <>Anexo da nota{" "}
                <button class="link-button" type="button" onClick={() => props.onOpenNote(parentId())}>{props.noteTitleById(parentId())}</button>
              </>}
            </Show>
          </span>
        </>}
        actions={
          <div class="note-actions file-note-actions">
            <Show when={attachment().mediaType.startsWith("image/")}>
              <button class="button button-ghost" type="button" title="Ver imagem ampliada em tela cheia" onClick={props.onOpenImage}><Icon name="maximize" size={14} /><span>Ampliar</span></button>
            </Show>
          </div>
        }
      />
      <div class="note-editor-body">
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
      </div>
    </article>
  );
}
