export interface EpubTransformBook {
  transformTarget?: EventTarget;
}

const MARKUP_TYPES = new Set([
  "application/xhtml+xml",
  "text/html",
  "image/svg+xml",
]);

const CONTENT_POLICY = [
  "default-src 'none'",
  "script-src 'none'",
  "style-src 'unsafe-inline' blob:",
  "img-src blob: data:",
  "font-src blob: data:",
  "media-src blob: data:",
  "connect-src 'none'",
  "object-src 'none'",
  "frame-src 'none'",
  "form-action 'none'",
  "base-uri 'none'",
].join("; ");

export async function sanitizeEpubMarkup(source: string | Blob, mimeType: string): Promise<string> {
  const raw = typeof source === "string" ? source : await source.text();
  const isSvg = mimeType.toLowerCase() === "image/svg+xml";
  const document = new DOMParser().parseFromString(raw, mimeType as DOMParserSupportedType);
  if (document.querySelector("parsererror")) {
    throw new Error("O EPUB contém um capítulo XML inválido.");
  }

  for (const child of Array.from(document.childNodes)) {
    if (child.nodeType === 7) child.remove();
  }
  document.querySelectorAll("script, iframe, frame, object, embed, portal, form, foreignObject, base")
    .forEach((element) => element.remove());
  document.querySelectorAll('meta[http-equiv="refresh" i]').forEach((element) => element.remove());

  for (const element of Array.from(document.querySelectorAll("*"))) {
    for (const attribute of Array.from(element.attributes)) {
      const name = attribute.name.toLowerCase();
      const value = attribute.value.trim();
      if (
        name.startsWith("on") || name === "srcdoc" ||
        name === "formaction" || name === "action"
      ) {
        element.removeAttribute(attribute.name);
        continue;
      }
      if (/^\s*(javascript|vbscript):/i.test(value)) {
        element.removeAttribute(attribute.name);
        continue;
      }
      if (isSvg && name === "style") {
        element.removeAttribute(attribute.name);
        continue;
      }
      if (name === "href" || name.endsWith(":href")) {
        const tag = element.localName.toLowerCase();
        const isBlobResource = /^blob:/i.test(value) && (
          (!isSvg && tag === "link" && /\bstylesheet\b/i.test(element.getAttribute("rel") ?? "")) ||
          (isSvg && (tag === "image" || tag === "feimage"))
        );
        const hasScheme = /^(?:[a-z][a-z0-9+.-]*:|\/\/)/i.test(value);
        if (value && !value.startsWith("#") && !isBlobResource && (isSvg || hasScheme)) {
          element.removeAttribute(attribute.name);
        }
      }
      if (isSvg && ["src", "srcset", "poster", "data"].includes(name) && value && !/^blob:/i.test(value)) {
        element.removeAttribute(attribute.name);
      }
    }
  }

  if (isSvg) {
    document.querySelectorAll("style, link, use").forEach((element) => element.remove());
  } else {
    const namespace = document.documentElement.namespaceURI || "http://www.w3.org/1999/xhtml";
    let head = document.querySelector("head");
    if (!head) {
      const newHead = document.createElementNS(namespace, "head") as HTMLHeadElement;
      const body = document.querySelector("body");
      if (body) document.documentElement.insertBefore(newHead, body);
      else document.documentElement.append(newHead);
      head = newHead;
    }
    const policy = document.createElementNS(namespace, "meta");
    policy.setAttribute("http-equiv", "Content-Security-Policy");
    policy.setAttribute("content", CONTENT_POLICY);
    head.insertBefore(policy, head.firstChild);
  }

  return new XMLSerializer().serializeToString(document);
}

export function secureEpubBook(book: EpubTransformBook): void {
  const target = book.transformTarget;
  if (!target) throw new Error("O leitor EPUB não disponibilizou os filtros de segurança.");

  target.addEventListener("load", (event) => {
    const detail = (event as CustomEvent<{ isScript?: boolean; allow?: boolean }>).detail;
    if (detail?.isScript) detail.allow = false;
  });

  target.addEventListener("data", (event) => {
    const detail = (event as CustomEvent<{
      data: string | Blob | Promise<string | Blob>;
      type: string;
    }>).detail;
    if (!detail || !MARKUP_TYPES.has(detail.type.toLowerCase())) return;
    detail.data = Promise.resolve(detail.data).then((data) => sanitizeEpubMarkup(data, detail.type));
  });
}
