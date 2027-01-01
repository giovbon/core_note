import { For, Show, createEffect, createMemo, createSignal, onCleanup, onSettled, type Accessor } from "solid-js";
import { api, type Attachment } from "../api";
import { secureEpubBook, type EpubTransformBook } from "../epubSecurity";
import "./EpubPreview.css";

interface TocItem {
  label?: unknown;
  href?: string;
  subitems?: TocItem[];
}

interface FoliateBook extends EpubTransformBook {
  metadata?: Record<string, unknown>;
  toc?: TocItem[];
  destroy?: () => void;
}

interface FoliateLocation {
  cfi?: string;
  fraction?: number;
}

interface FoliateRendererElement extends HTMLElement {
  setStyles?: (styles: string) => void;
}

interface FoliateViewElement extends HTMLElement {
  renderer?: FoliateRendererElement;
  open(book: FoliateBook): Promise<void>;
  init(options: { lastLocation?: string; showTextStart?: boolean }): Promise<void>;
  prev(): Promise<void>;
  next(): Promise<void>;
  goTo(target: string): Promise<void>;
  close(): void;
}

interface ReaderChapter {
  href: string;
  label: string;
  depth: number;
}

export function metadataText(value: unknown): string {
  if (typeof value === "string") return value.trim();
  if (Array.isArray(value)) return value.map(metadataText).filter(Boolean).join(", ");
  if (value && typeof value === "object") {
    const record = value as Record<string, unknown>;
    if ("name" in record) return metadataText(record.name);
    return Object.values(record).map(metadataText).filter(Boolean).join(", ");
  }
  return "";
}

export function flattenToc(items: TocItem[], depth = 0): ReaderChapter[] {
  const result: ReaderChapter[] = [];
  for (const item of items) {
    const label = metadataText(item.label);
    if (item.href) result.push({ href: item.href, label: label || "Capítulo", depth });
    if (Array.isArray(item.subitems)) result.push(...flattenToc(item.subitems, depth + 1));
  }
  return result;
}

function readSavedLocation(key: string): string {
  try { return localStorage.getItem(key) ?? ""; }
  catch { return ""; }
}

function saveLocation(key: string, cfi: string): void {
  try { localStorage.setItem(key, cfi); }
  catch { /* Mantém a leitura mesmo sem armazenamento local. */ }
}

function clearSavedLocation(key: string): void {
  try { localStorage.removeItem(key); }
  catch { /* Mantém a leitura mesmo sem armazenamento local. */ }
}

const DARK_READER_STYLES = `
  :root, html, body {
    color-scheme: dark !important;
    background: #10151b !important;
    color: #dce4ed !important;
  }
  html, body {
    margin: 0 !important;
    padding: 0 !important;
    min-height: 100% !important;
  }
  body * {
    color: #dce4ed !important;
    background-color: transparent !important;
    border-color: #39434f !important;
  }
  body a, body a * {
    color: #9fc8ff !important;
  }
  body pre, body code, body blockquote, body th, body td {
    border-color: #39434f !important;
  }
  ::selection {
    color: #ffffff !important;
    background: #34567a !important;
  }
`;

export default function EpubPreview(props: { attachment: Accessor<Attachment> }) {
  const attachmentId = createMemo(() => props.attachment().id);
  const [status, setStatus] = createSignal<"loading" | "ready" | "error">("loading");
  const [error, setError] = createSignal("");
  const [chapters, setChapters] = createSignal<ReaderChapter[]>([]);
  const [progress, setProgress] = createSignal(0);
  let mount: HTMLDivElement | undefined;
  let activeView: FoliateViewElement | undefined;

  onSettled(() => {
    const handleReaderKeydown = (event: KeyboardEvent) => {
      if (status() !== "ready" || !activeView || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;

      const target = event.target;
      if (target instanceof HTMLElement && target.closest("input, textarea, select, button, a, [contenteditable='true']")) return;

      event.preventDefault();
      if (event.key === "ArrowLeft") void activeView.prev();
      else void activeView.next();
    };

    window.addEventListener("keydown", handleReaderKeydown);
    onCleanup(() => window.removeEventListener("keydown", handleReaderKeydown));
  });

  createEffect(
    () => attachmentId(),
    (id) => {
      let disposed = false;
      let reader: FoliateViewElement | undefined;
      let book: FoliateBook | undefined;
      const locationKey = `core.epub.location.${id}`;

      setStatus("loading");
      setError("");
      setChapters([]);
      setProgress(0);
      activeView = undefined;

      onCleanup(() => {
        disposed = true;
        reader?.close();
        reader?.remove();
        book?.destroy?.();
        if (activeView === reader) activeView = undefined;
      });

      void (async () => {
        try {
          const response = await fetch(api.attachmentDownloadUrl(id), { credentials: "same-origin" });
          if (!response.ok) throw new Error(`Não foi possível baixar o EPUB (HTTP ${response.status}).`);
          const blob = await response.blob();
          if (disposed) return;

          const attachment = props.attachment();
          const file = new File([blob], attachment.fileName, { type: "application/epub+zip" });
          const signature = new Uint8Array(await file.slice(0, 4).arrayBuffer());
          if (signature[0] !== 0x50 || signature[1] !== 0x4b) {
            throw new Error("O arquivo não possui uma estrutura EPUB/ZIP válida.");
          }

          // @ts-expect-error Foliate JS is vendored as JavaScript without TypeScript declarations.
          const foliate = await import("../vendor/foliate-js/view.js");
          if (disposed) return;

          book = await foliate.makeBook(file) as FoliateBook;
          if (disposed) {
            book.destroy?.();
            return;
          }
          secureEpubBook(book);

          setChapters(flattenToc(book.toc ?? []));

          reader = document.createElement("foliate-view") as FoliateViewElement;
          activeView = reader;
          reader.addEventListener("relocate", (event) => {
            const location = (event as CustomEvent<FoliateLocation>).detail;
            if (typeof location?.fraction === "number" && Number.isFinite(location.fraction)) {
              setProgress(Math.max(0, Math.min(100, Math.round(location.fraction * 100))));
            }
            if (typeof location?.cfi === "string" && location.cfi) {
              saveLocation(locationKey, location.cfi);
            }
          });
          reader.addEventListener("external-link", (event) => event.preventDefault());
          mount?.replaceChildren(reader);

          await reader.open(book);
          if (disposed) return;
          const renderer = reader.renderer;
          renderer?.setAttribute("flow", "paginated");
          renderer?.setAttribute("margin", "36px");
          renderer?.setAttribute("gap", "7%");
          renderer?.setAttribute("max-inline-size", "720px");
          renderer?.setAttribute("max-block-size", "100vh");
          if (renderer) renderer.style.backgroundColor = "#10151b";
          reader.style.backgroundColor = "#10151b";
          renderer?.setAttribute("max-column-count", "1");

          const savedLocation = readSavedLocation(locationKey);
          if (savedLocation) {
            try {
              await reader.init({ lastLocation: savedLocation });
            } catch {
              clearSavedLocation(locationKey);
              await reader.init({ showTextStart: true });
            }
          } else {
            await reader.init({ showTextStart: true });
          }
          if (disposed) return;
          renderer?.setStyles?.(DARK_READER_STYLES);
          setStatus("ready");
        } catch (cause) {
          if (disposed) return;
          setError(cause instanceof Error ? cause.message : "Não foi possível abrir este EPUB.");
          setStatus("error");
        }
      })();
    },
  );

  return (
    <section class="epub-preview" aria-label="Leitor de EPUB" aria-busy={status() === "loading" ? "true" : "false"}>
      <div class="epub-reader-stage">
        <div class={`epub-reader-mount${status() !== "ready" ? " epub-reader-mount-hidden" : ""}`} ref={mount} />
        <Show when={status() === "loading"}>
          <div class="epub-state">Abrindo livro…</div>
        </Show>
        <Show when={status() === "error"}>
          <div class="epub-state epub-state-error" role="alert">
            <span>{error()}</span>
            <a href={api.attachmentDownloadUrl(props.attachment().id)} download={props.attachment().fileName}>Baixar EPUB</a>
          </div>
        </Show>
        <div class="epub-reader-overlay">
          <div class="epub-reader-actions" aria-label="Controles de leitura">
            <Show when={chapters().length > 0}>
              <details class="epub-toc">
                <summary aria-label="Abrir sumário">Sumário</summary>
                <nav aria-label="Sumário do livro">
                  <For each={chapters()}>
                    {(chapter) => (
                      <button
                        type="button"
                        class="epub-toc-item"
                        style={{ "padding-left": `${12 + chapter.depth * 14}px` }}
                        onClick={(event) => {
                          void activeView?.goTo(chapter.href);
                          const details = event.currentTarget.closest("details");
                          if (details) details.open = false;
                        }}
                      >
                        {chapter.label}
                      </button>
                    )}
                  </For>
                </nav>
              </details>
            </Show>
            <button
              class="epub-control-button"
              type="button"
              title="Página anterior"
              aria-label="Página anterior"
              disabled={status() !== "ready"}
              onClick={() => void activeView?.prev()}
            >
              ‹
            </button>
            <button
              class="epub-control-button"
              type="button"
              title="Próxima página"
              aria-label="Próxima página"
              disabled={status() !== "ready"}
              onClick={() => void activeView?.next()}
            >
              ›
            </button>
            <span class="epub-progress" aria-label={`Progresso da leitura: ${progress()}%`}>{progress()}%</span>
          </div>
        </div>
      </div>
    </section>
  );
}
