import { describe, expect, it } from "vitest";
import { sanitizeEpubMarkup, secureEpubBook } from "./epubSecurity";

describe("segurança do leitor EPUB", () => {
  it("remove scripts, elementos ativos, handlers de eventos e injeta CSP em XHTML", async () => {
    const input = `<?xml version="1.0"?>
      <?xml-stylesheet type="text/css" href="https://example.com/book.css"?>
      <html xmlns="http://www.w3.org/1999/xhtml">
        <head><title>Livro</title><link rel="stylesheet" href="blob:foliate-book-style" /></head>
        <body onload="alert(1)">
          <script>alert(1)</script>
          <iframe src="https://example.com"></iframe>
          <form action="https://example.com"><input /></form>
          <a href="javascript:alert(1)">link</a>
          <a onclick="alert(2)" href="https://example.com">externo</a>
          <a href="chapter-2.xhtml#section">capítulo interno</a>
          <a href="blob:foliate-book-chapter">link com blob</a>
          <p onclick="alert(3)">texto</p>
          <img src="https://example.com/image.png" />
        </body>
      </html>`;
    const result = await sanitizeEpubMarkup(input, "application/xhtml+xml");
    const parsed = new DOMParser().parseFromString(result, "application/xhtml+xml");

    expect(parsed.querySelector("script, iframe, form, input, base")).toBeNull();
    expect(result).not.toContain("xml-stylesheet");
    expect(parsed.querySelector("[onload], [onclick]")).toBeNull();
    expect(parsed.querySelectorAll("a[href]")).toHaveLength(1);
    expect(parsed.querySelector("a[href]")?.getAttribute("href")).toBe("chapter-2.xhtml#section");
    expect(parsed.querySelector('link[rel="stylesheet"]')?.getAttribute("href")).toBe("blob:foliate-book-style");
    expect(parsed.querySelector('img')?.getAttribute("src")).toBe("https://example.com/image.png");
    expect(parsed.querySelector('meta[http-equiv="Content-Security-Policy"]')?.getAttribute("content"))
      .toContain("script-src 'none'");
  });

  it("remove referências externas e estilos ativos de SVG", async () => {
    const result = await sanitizeEpubMarkup(
      '<svg xmlns="http://www.w3.org/2000/svg"><style>@import url(https://example.com/a.css)</style><image href="blob:foliate-book-image"/><image href="https://example.com/a.png" style="filter:url(https://example.com/x)"/><script>x()</script></svg>',
      "image/svg+xml",
    );
    expect(result).not.toContain("<style");
    expect(result).not.toContain("<script");
    expect(result).not.toContain("https://");
    expect(result).toContain('href="blob:foliate-book-image"');
    expect(result).not.toContain("style=");
  });

  it("bloqueia scripts do manifesto e transforma conteúdo XHTML antes da renderização", async () => {
    const target = new EventTarget();
    secureEpubBook({ transformTarget: target });

    const scriptEvent = new CustomEvent("load", { detail: { isScript: true, allow: true } });
    target.dispatchEvent(scriptEvent);
    expect(scriptEvent.detail.allow).toBe(false);

    const dataEvent = new CustomEvent("data", {
      detail: {
        type: "application/xhtml+xml",
        data: '<html xmlns="http://www.w3.org/1999/xhtml"><head/><body><script>x()</script><p>ok</p></body></html>',
      },
    });
    target.dispatchEvent(dataEvent);
    const transformed = await dataEvent.detail.data;
    expect(transformed).not.toContain("<script");
    expect(transformed).toContain("script-src 'none'");
  });
});
