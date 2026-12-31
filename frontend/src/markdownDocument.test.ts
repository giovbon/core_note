import { describe, expect, it } from "vitest";
import { markdownDocument } from "./markdownDocument";

describe("markdownDocument task lists", () => {
  it("converts Markdown checkboxes into interactive task items", () => {
    const document = markdownDocument("- [ ] Revisar rascunho\n- [x] Enviar versao final", "https://example.com");
    const list = document.content.find((node) => node.type === "taskList");
    expect(list).toBeTruthy();
    expect(list!.content?.map((item) => item.attrs?.checked)).toEqual([false, true]);
    expect(list!.content?.map((item) => item.content?.[0].content?.[0].text)).toEqual([
      "Revisar rascunho",
      "Enviar versao final",
    ]);
  });

  it("keeps ordinary bullet lists as bullet lists", () => {
    const document = markdownDocument("- Primeiro\n- Segundo", "https://example.com");
    expect(document.content[0].type).toBe("bulletList");
  });
});
