import { For, Show, createEffect, createMemo, createSignal, onCleanup, type Accessor } from "solid-js";
import type { PDFDocumentLoadingTask, PDFDocumentProxy, RenderTask } from "pdfjs-dist";
import { api, type Attachment } from "../api";
import pdfWorkerUrl from "pdfjs-dist/legacy/build/pdf.worker.min.mjs?url";
import pdfRendererUrl from "pdfjs-dist/legacy/build/pdf.renderer.min.mjs?url";

interface PageSize {
  number: number;
  width: number;
  height: number;
}

type PdfJsModule = typeof import("pdfjs-dist/legacy/build/pdf.mjs");

const MAX_RENDER_DPR = 2.5;
const MAX_CANVAS_PIXELS = 16_000_000;

export default function PdfPreview(props: { attachment: Accessor<Attachment> }) {
  const [status, setStatus] = createSignal<"loading" | "ready" | "error">("loading");
  const [pages, setPages] = createSignal<PageSize[]>([]);
  let containerRef: HTMLDivElement | undefined;
  let pdfjsPromise: Promise<PdfJsModule> | undefined;
  let activeRegisterPage: ((pageNumber: number, element: HTMLDivElement) => void) | undefined;

  const attachmentId = createMemo(() => props.attachment().id);

  createEffect(
    () => attachmentId(),
    (id) => {
      const url = api.attachmentPreviewUrl(id);
      let disposed = false;
      let loadingTask: PDFDocumentLoadingTask | undefined;
      let pdfDocument: PDFDocumentProxy | undefined;
      let observer: IntersectionObserver | undefined;
      let resizeObserver: ResizeObserver | undefined;

      const pageElements = new Map<number, HTMLDivElement>();
      const visiblePages = new Set<number>();
      const renderedWidths = new Map<number, number>();
      const renderTasks = new Map<number, RenderTask>();
      const renderingWidths = new Map<number, number>();
      const renderTokens = new Map<number, number>();
      let resizeFrame = 0;

      setStatus("loading");
      setPages([]);

      function cancelPageRender(pageNumber: number) {
        renderTokens.set(pageNumber, (renderTokens.get(pageNumber) ?? 0) + 1);
        renderingWidths.delete(pageNumber);
        const task = renderTasks.get(pageNumber);
        if (!task) return;
        renderTasks.delete(pageNumber);
        try {
          task.cancel();
        } catch {
          // The render task may have completed between the check and cancellation.
        }
      }

      async function renderPage(pageNumber: number) {
        if (disposed || !pdfDocument) return;
        const element = pageElements.get(pageNumber);
        const canvas = element?.querySelector<HTMLCanvasElement>("canvas");
        const cssWidth = Math.floor(element?.clientWidth ?? 0);
        if (!element || !canvas || cssWidth <= 0) return;
        if (renderedWidths.get(pageNumber) === cssWidth && !renderTasks.has(pageNumber)) return;
        if (renderingWidths.get(pageNumber) === cssWidth) return;

        cancelPageRender(pageNumber);
        const token = (renderTokens.get(pageNumber) ?? 0) + 1;
        renderTokens.set(pageNumber, token);
        renderingWidths.set(pageNumber, cssWidth);

        try {
          const page = await pdfDocument.getPage(pageNumber);
          if (disposed || renderTokens.get(pageNumber) !== token) return;

          const baseViewport = page.getViewport({ scale: 1 });
          const cssScale = cssWidth / baseViewport.width;
          let pixelRatio = Math.min(window.devicePixelRatio || 1, MAX_RENDER_DPR);
          const cssHeight = baseViewport.height * cssScale;
          const maxRatioForPixels = Math.sqrt(MAX_CANVAS_PIXELS / (cssWidth * cssHeight));
          if (Number.isFinite(maxRatioForPixels) && pixelRatio > maxRatioForPixels) {
            pixelRatio = Math.max(1, maxRatioForPixels);
          }
          const viewport = page.getViewport({ scale: cssScale * pixelRatio });
          canvas.width = Math.max(1, Math.floor(viewport.width));
          canvas.height = Math.max(1, Math.floor(viewport.height));
          const task = page.render({ canvas, viewport, background: "#ffffff" });
          renderTasks.set(pageNumber, task);
          try {
            await task.promise;
          } finally {
            if (renderTasks.get(pageNumber) === task) {
              renderTasks.delete(pageNumber);
              if (renderTokens.get(pageNumber) === token) renderingWidths.delete(pageNumber);
            }
          }
          if (disposed || renderTokens.get(pageNumber) !== token) return;
          renderedWidths.set(pageNumber, cssWidth);
        } catch (error) {
          if (renderTokens.get(pageNumber) === token) renderingWidths.delete(pageNumber);
          if (disposed) return;
          if (error instanceof Error && error.name === "RenderingCancelledException") return;
          if (error && typeof error === "object" && "name" in error && error.name === "RenderingCancelledException") return;
          // Keep the placeholder page visible; other pages can still render.
        }
      }

      function scheduleVisibleRenders() {
        if (resizeFrame) cancelAnimationFrame(resizeFrame);
        resizeFrame = requestAnimationFrame(() => {
          resizeFrame = 0;
          for (const pageNumber of visiblePages) {
            void renderPage(pageNumber);
          }
        });
      }

      function registerPage(pageNumber: number, element: HTMLDivElement) {
        pageElements.set(pageNumber, element);
        observer?.observe(element);
      }
      activeRegisterPage = registerPage;

      function cleanup() {
        disposed = true;
        if (activeRegisterPage === registerPage) activeRegisterPage = undefined;
        if (resizeFrame) cancelAnimationFrame(resizeFrame);
        observer?.disconnect();
        resizeObserver?.disconnect();
        for (const pageNumber of new Set([...renderTasks.keys(), ...renderingWidths.keys()])) {
          cancelPageRender(pageNumber);
        }
        pageElements.clear();
        visiblePages.clear();
        if (pdfDocument) {
          void pdfDocument.loadingTask.destroy();
          pdfDocument = undefined;
        }
        if (loadingTask) {
          void loadingTask.destroy();
          loadingTask = undefined;
        }
      }

      onCleanup(cleanup);

      void (async () => {
        try {
          const pdfjs = await (pdfjsPromise ??= import("pdfjs-dist/legacy/build/pdf.mjs"));
          if (disposed) return;
          pdfjs.GlobalWorkerOptions.workerSrc = pdfWorkerUrl;
          pdfjs.GlobalWorkerOptions.rendererSrc = pdfRendererUrl;

          loadingTask = pdfjs.getDocument({
            url,
            cMapUrl: "/pdfjs/cmaps/",
            cMapPacked: true,
            standardFontDataUrl: "/pdfjs/standard_fonts/",
            wasmUrl: "/pdfjs/wasm/",
            iccUrl: "/pdfjs/iccs/",
          });
          const document = await loadingTask.promise;
          if (disposed) {
            void document.loadingTask.destroy();
            return;
          }
          pdfDocument = document;
          loadingTask = undefined;

          const pageSizes: PageSize[] = [];
          for (let pageNumber = 1; pageNumber <= document.numPages; pageNumber += 1) {
            const page = await document.getPage(pageNumber);
            if (disposed) return;
            const viewport = page.getViewport({ scale: 1 });
            pageSizes.push({ number: pageNumber, width: viewport.width, height: viewport.height });
          }
          if (disposed) return;

          if (typeof IntersectionObserver !== "undefined") {
            observer = new IntersectionObserver((entries) => {
              for (const entry of entries) {
                const pageNumber = Number((entry.target as HTMLElement).dataset.page);
                if (!Number.isFinite(pageNumber)) continue;
                if (entry.isIntersecting) {
                  visiblePages.add(pageNumber);
                  void renderPage(pageNumber);
                } else {
                  visiblePages.delete(pageNumber);
                  cancelPageRender(pageNumber);
                }
              }
            }, { root: containerRef ?? null, rootMargin: "700px 0px", threshold: 0 });
            for (const element of pageElements.values()) observer.observe(element);
          } else {
            for (const pageSize of pageSizes) visiblePages.add(pageSize.number);
          }

          if (typeof ResizeObserver !== "undefined" && containerRef) {
            resizeObserver = new ResizeObserver(scheduleVisibleRenders);
            resizeObserver.observe(containerRef);
          }

          setPages(pageSizes);
          setStatus("ready");
          if (typeof IntersectionObserver === "undefined") scheduleVisibleRenders();
        } catch {
          if (disposed) return;
          setStatus("error");
        }
      })();
    },
  );

  return (
    <div class="pdf-preview pdf-preview-paged" id="pdf-preview-content" ref={containerRef} aria-busy={status() === "loading" ? "true" : "false"}>
      <Show when={status() === "loading"}>
        <div class="pdf-status">Carregando PDF…</div>
      </Show>
      <Show when={status() === "error"}>
        <div class="pdf-status pdf-status-error" role="alert">
          <span>Não foi possível exibir este PDF.</span>
          <a href={api.attachmentDownloadUrl(props.attachment().id)} download={props.attachment().fileName}>Baixar PDF</a>
        </div>
      </Show>
      <Show when={status() === "ready"}>
        <div class="pdf-pages">
          <For each={pages()}>
            {(page) => (
              <div
                class="pdf-page"
                data-page={page.number}
                style={{ "aspect-ratio": `${page.width} / ${page.height}` }}
                ref={(element) => { if (element) activeRegisterPage?.(page.number, element); }}
              >
                <canvas
                  width={0}
                  height={0}
                  role="img"
                  aria-label={`Página ${page.number} de ${pages().length}`}
                >
                  Página {page.number} de {pages().length}
                </canvas>
              </div>
            )}
          </For>
        </div>
      </Show>
    </div>
  );
}
