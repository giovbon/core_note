import { afterEach, describe, expect, it } from "vitest";
import { Editor } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import CodeBlockLowlight from "@tiptap/extension-code-block-lowlight";
import { common, createLowlight } from "lowlight";

describe("rich-text code block highlighting", () => {
  let editor: Editor | undefined;

  afterEach(() => {
    editor?.destroy();
    editor = undefined;
  });

  it("highlights JavaScript tokens in an editable Tiptap code block", () => {
    const element = document.createElement("div");
    document.body.appendChild(element);
    editor = new Editor({
      element,
      extensions: [
        StarterKit.configure({ codeBlock: false }),
        CodeBlockLowlight.configure({ lowlight: createLowlight(common) }),
      ],
      content: {
        type: "doc",
        content: [{
          type: "codeBlock",
          attrs: { language: "javascript" },
          content: [{ type: "text", text: "const answer = 42" }],
        }],
      },
    });

    expect(element.querySelector("pre code")).not.toBeNull();
    expect(element.querySelector("pre code .hljs-keyword")?.textContent).toBe("const");
    expect(element.querySelector("pre code .hljs-number")?.textContent).toBe("42");
    element.remove();
  });
});
