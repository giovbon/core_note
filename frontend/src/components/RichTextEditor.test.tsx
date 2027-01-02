import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createSignal } from "solid-js";
import { render } from "@solidjs/web";
import { Slice } from "@tiptap/pm/model";
import RichTextEditor from "./RichTextEditor";
import { api, type ProseMirrorDocument } from "../api";

vi.mock("../api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api")>();
  return {
    ...actual,
    api: {
      ...actual.api,
      suggestNotes: vi.fn(),
      youtubeProgress: vi.fn().mockResolvedValue({
        videoId: "dQw4w9WgXcQ",
        positionSeconds: 0,
        durationSeconds: 0,
        updatedAt: "",
      }),
      updateYouTubeProgress: vi.fn().mockResolvedValue({
        videoId: "dQw4w9WgXcQ",
        positionSeconds: 0,
        durationSeconds: 0,
        updatedAt: "",
      }),
    },
  };
});

// jsdom does not implement layout APIs used by ProseMirror when it scrolls
// the selection into view. Zero-sized rectangles are enough for these tests.
const emptyRect = (): DOMRect => ({
  top: 0,
  left: 0,
  bottom: 0,
  right: 0,
  width: 0,
  height: 0,
  x: 0,
  y: 0,
  toJSON: () => ({}),
});
if (!Range.prototype.getClientRects) {
  Range.prototype.getClientRects = () =>
    ({ length: 0, item: () => null, [Symbol.iterator]: function* () {} }) as unknown as DOMRectList;
}
if (!Range.prototype.getBoundingClientRect) {
  Range.prototype.getBoundingClientRect = emptyRect;
}

const TARGET_ID = "0123456789abcdef0123456789abcdef";

const linkedDocument: ProseMirrorDocument = {
  type: "doc",
  content: [
    {
      type: "paragraph",
      content: [
        { type: "text", text: "Abrir " },
        {
          type: "text",
          text: "nota destino",
          marks: [{ type: "internalLink", attrs: { noteId: TARGET_ID } }],
        },
        { type: "text", text: " agora" },
      ],
    },
  ],
};

describe("RichTextEditor internal links", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.suggestNotes).mockResolvedValue([]);
    if (typeof HTMLDialogElement !== "undefined") HTMLDialogElement.prototype.showModal = vi.fn();
  });

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renders a saved internalLink mark as a clickable link and opens its target", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onOpenNote = vi.fn();
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={linkedDocument}
          text="Abrir nota destino agora"
          onChange={() => {}}
          onOpenNote={onOpenNote}
        />
      ),
      container,
    );

    let link: HTMLElement | null = null;
    await vi.waitFor(() => {
      link = container!.querySelector<HTMLElement>(".internal-note-link");
      expect(link).not.toBeNull();
    });
    expect(link!.textContent).toBe("nota destino");
    expect(link!.dataset.noteId).toBe(TARGET_ID);

    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & {
      editor?: { view: { posAtCoords: (coords: { left: number; top: number }) => { pos: number; inside: number; affinity: number } } };
    };
    editorDom.editor!.view.posAtCoords = () => ({ pos: 8, inside: -1, affinity: 0 });

    link!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true, button: 0, detail: 1 }));
    link!.dispatchEvent(new MouseEvent("mouseup", { bubbles: true, cancelable: true, button: 0, detail: 1 }));
    expect(onOpenNote).toHaveBeenCalledTimes(1);
    expect(onOpenNote).toHaveBeenCalledWith(TARGET_ID);
  });

  it("does not open a note when clicking ordinary text", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onOpenNote = vi.fn();
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={linkedDocument}
          text="Abrir nota destino agora"
          onChange={() => {}}
          onOpenNote={onOpenNote}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const paragraph = container.querySelector(".tiptap-content p");
    expect(paragraph).not.toBeNull();
    paragraph!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 }));
    expect(onOpenNote).not.toHaveBeenCalled();
  });

  it("seleciona a ocorrência da marcação de tarefa ao abrir a nota", async () => {
    const documentWithTasks: ProseMirrorDocument = {
      type: "doc",
      content: [
        { type: "paragraph", content: [{ type: "text", text: "Primeiro TODO: uma tarefa" }] },
        { type: "paragraph", content: [{ type: "text", text: "Segundo TODO: outra tarefa" }] },
      ],
    };
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <RichTextEditor
          noteId="task-note"
          document={documentWithTasks}
          text="Primeiro TODO: uma tarefa\nSegundo TODO: outra tarefa"
          onChange={() => {}}
          onOpenNote={() => {}}
          revealTarget={{ key: "task-1", marker: "TODO", occurrence: 1 }}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      const editorDom = container!.querySelector(".tiptap-content") as HTMLElement & {
        editor?: {
          state: {
            doc: { textBetween: (from: number, to: number) => string };
            selection: { from: number; to: number };
          };
        };
      };
      expect(editorDom.editor).toBeTruthy();
      const { state } = editorDom.editor!;
      expect(state.doc.textBetween(state.selection.from, state.selection.to)).toBe("TODO:");
      expect(state.selection.from).toBeGreaterThan("Primeiro TODO: uma tarefa".length);
    });
  });

  it("foca o início do primeiro parágrafo quando solicitado", async () => {
    const [focusRequest, setFocusRequest] = createSignal(0);
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <RichTextEditor
          noteId="focus-note"
          document={{ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Primeiro parágrafo" }] }] }}
          text="Primeiro parágrafo"
          onChange={() => {}}
          onOpenNote={() => {}}
          focusRequest={focusRequest()}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & {
      editor: any;
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.setTextSelection(8);
    setFocusRequest(1);

    await vi.waitFor(() => {
      const { selection } = editorDom.editor.state;
      expect(selection.from).toBe(1);
      expect(selection.to).toBe(1);
      expect(document.activeElement).toBe(editorDom);
    });
  });

  it("oferece criar nota quando o link [[...]] não existe e insere o vínculo", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onCreateNote = vi.fn(async (title: string) => ({ noteId: TARGET_ID, title, type: "text" }));
    const onChange = vi.fn();
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={{ type: "doc", content: [{ type: "paragraph" }] }}
          text=""
          onChange={onChange}
          onOpenNote={() => {}}
          onCreateNote={onCreateNote}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & { editor: { commands: { focus: () => void; insertContent: (content: string) => void } } };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("[[Nova nota");

    let createButton: HTMLButtonElement | undefined;
    await vi.waitFor(() => {
      createButton = Array.from(container!.querySelectorAll<HTMLButtonElement>(".suggestion-item"))
        .find((button) => button.textContent?.includes("Criar nota “Nova nota”"));
      expect(createButton).toBeTruthy();
    }, { timeout: 2000 });
    createButton!.click();

    await vi.waitFor(() => expect(onCreateNote).toHaveBeenCalledWith("Nova nota"));
    await vi.waitFor(() => {
      const link = container!.querySelector<HTMLElement>(".internal-note-link");
      expect(link?.textContent).toBe("Nova nota");
      expect(link?.dataset.noteId).toBe(TARGET_ID);
    });
    expect(container.textContent).not.toContain("[[");
    expect(onChange).toHaveBeenCalled();
  });

  it("não oferece criar nota quando já existe uma nota com o título digitado", async () => {
    vi.mocked(api.suggestNotes).mockResolvedValue([{ noteId: TARGET_ID, title: "Nova nota", type: "text" }]);
    container = document.createElement("div");
    document.body.appendChild(container);
    const onCreateNote = vi.fn(async (title: string) => ({ noteId: TARGET_ID, title, type: "text" }));
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={{ type: "doc", content: [{ type: "paragraph" }] }}
          text=""
          onChange={() => {}}
          onOpenNote={() => {}}
          onCreateNote={onCreateNote}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & { editor: { commands: { focus: () => void; insertContent: (content: string) => void } } };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("[[Nova nota");

    await vi.waitFor(() => {
      expect(container!.querySelector(".suggestion-item .suggestion-title")?.textContent).toBe("Nova nota");
    }, { timeout: 2000 });
    expect(container.querySelector(".suggestion-popup")?.textContent).not.toContain("Criar nota");
  });

  it("cola texto de uma linha inline no parágrafo atual", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={{ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "abc" }] }] }}
          text="abc"
          onChange={() => {}}
          onOpenNote={() => {}}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & {
      editor: {
        commands: { focus: () => void; setTextSelection: (position: number) => void };
        view: { someProp: (name: string, fn: (prop: (view: unknown, event: ClipboardEvent, slice: Slice) => boolean) => boolean) => boolean };
      };
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.setTextSelection(2);
    const event = {
      clipboardData: { files: [], getData: (type: string) => (type === "text/plain" ? "X" : "") },
      preventDefault: vi.fn(),
    } as unknown as ClipboardEvent;
    editorDom.editor.view.someProp("handlePaste", (handler) => handler(editorDom.editor.view, event, Slice.empty));

    await vi.waitFor(() => {
      const paragraphs = container!.querySelectorAll(".tiptap-content p");
      expect(paragraphs).toHaveLength(1);
      expect(paragraphs[0].textContent).toBe("aXbc");
    });
  });

  it("persiste listas ordenadas sem atributos de apresentação do editor", async () => {
    const onChange = vi.fn();
    const documentWithList: ProseMirrorDocument = {
      type: "doc",
      content: [{
        type: "orderedList",
        attrs: { start: 1 },
        content: [{
          type: "listItem",
          content: [{ type: "paragraph", content: [{ type: "text", text: "Item" }] }],
        }],
      }],
    };
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={documentWithList}
          text="Item"
          onChange={onChange}
          onOpenNote={() => {}}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & {
      editor: {
        commands: { focus: () => void; insertContent: (content: string) => void };
        state: { doc: { toJSON: () => ProseMirrorDocument } };
      };
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("x");

    await vi.waitFor(() => expect(onChange).toHaveBeenCalled());
    const saved = onChange.mock.calls.at(-1)![0] as ProseMirrorDocument;
    const list = saved.content.find((node) => node.type === "orderedList");
    expect(list).toBeTruthy();
    expect(list!.attrs).toEqual({ start: 1 });
  });

  it("não consome Enter quando a sugestão de barra não tem item selecionável", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={{ type: "doc", content: [{ type: "paragraph" }] }}
          text=""
          onChange={() => {}}
          onOpenNote={() => {}}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & {
      editor: {
        commands: { focus: () => void; insertContent: (content: string) => void };
        state: { doc: { childCount: number } };
        view: {
          someProp: (
            name: string,
            fn: (prop: (view: unknown, event: KeyboardEvent) => boolean) => boolean,
          ) => boolean | undefined;
        };
      };
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("/zzz");

    await vi.waitFor(() => {
      expect(container!.querySelector(".suggestion-popup")).not.toBeNull();
    }, { timeout: 2000 });

    const event = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
    editorDom.editor.view.someProp("handleKeyDown", (handler) => handler(editorDom.editor.view, event));
    expect(editorDom.editor.state.doc.childCount).toBe(2);
    await vi.waitFor(() => {
      expect(container!.querySelector(".suggestion-popup")).toBeNull();
    });
  });

  it("renders saved inline and block math nodes with KaTeX", async () => {
    const mathDocument: ProseMirrorDocument = {
      type: "doc",
      content: [
        { type: "paragraph", content: [
          { type: "text", text: "Energia: " },
          { type: "inlineMath", attrs: { latex: "E=mc^2" } },
        ] },
        { type: "blockMath", attrs: { latex: "\\int_0^1 x^2 \\, dx = \\frac{1}{3}" } },
      ],
    };
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="math-note"
        document={mathDocument}
        text="Energia: E=mc^2"
        onChange={() => {}}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => {
      expect(container!.querySelector('[data-type="inline-math"] .katex')).not.toBeNull();
      expect(container!.querySelector('[data-type="block-math"] .katex')).not.toBeNull();
    });
    expect(container!.querySelector('[data-type="inline-math"]')?.getAttribute("data-latex")).toBe("E=mc^2");
    expect(container!.querySelector('[data-type="block-math"]')?.getAttribute("data-latex")).toContain("\\int");
  });

  it("edits an existing formula and persists the new LaTeX", async () => {
    const onChange = vi.fn();
    const mathDocument: ProseMirrorDocument = {
      type: "doc",
      content: [{
        type: "paragraph",
        content: [{ type: "inlineMath", attrs: { latex: "x^2" } }],
      }],
    };
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="math-edit-note"
        document={mathDocument}
        text="x^2"
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    let editorDom: (HTMLElement & {
      editor: { state: { doc: { toJSON: () => ProseMirrorDocument } } };
    }) | null = null;
    let formula: HTMLElement | null = null;
    await vi.waitFor(() => {
      editorDom = container!.querySelector(".tiptap-content") as HTMLElement & {
        editor: { state: { doc: { toJSON: () => ProseMirrorDocument } } };
      };
      formula = container!.querySelector<HTMLElement>('[data-type="inline-math"]');
      expect(editorDom).not.toBeNull();
      expect(formula).not.toBeNull();
    });
    formula!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    let editorInput: HTMLTextAreaElement | null = null;
    await vi.waitFor(() => {
      editorInput = container!.querySelector<HTMLTextAreaElement>("#math-formula-source");
      expect(editorInput?.value).toBe("x^2");
    });
    editorInput!.value = "\\sqrt{x}";
    editorInput!.dispatchEvent(new Event("input", { bubbles: true }));
    [...container!.querySelectorAll<HTMLButtonElement>("button")]
      .find(button => button.textContent?.includes("Inserir fórmula"))?.click();
    console.log("MATH_EDIT_STATE", JSON.stringify(editorDom!.editor.state.doc.toJSON()));

    await vi.waitFor(() => {
      const saved = editorDom!.editor.state.doc.toJSON();
      expect(saved.content[0].content?.[0]).toMatchObject({
        type: "inlineMath",
        attrs: { latex: "\\sqrt{x}" },
      });
    });
  });

  it("inserts a block equation through the slash command", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="math-insert-note"
        document={{ type: "doc", content: [{ type: "paragraph" }] }}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".tiptap-content")).not.toBeNull());
    const editorDom = container!.querySelector(".tiptap-content") as HTMLElement & {
      editor: {
        commands: { focus: () => void; insertContent: (content: string) => void };
        state: { doc: { toJSON: () => ProseMirrorDocument } };
      };
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("/equation");

    await vi.waitFor(() => {
      expect([...container!.querySelectorAll(".suggestion-item")].some(button => button.textContent?.includes("Equação em bloco"))).toBe(true);
    });
    [...container!.querySelectorAll<HTMLButtonElement>(".suggestion-item")]
      .find(button => button.textContent?.includes("Equação em bloco"))?.click();

    await vi.waitFor(() => expect(container!.querySelector("#math-formula-source")).not.toBeNull());
    const input = container!.querySelector<HTMLTextAreaElement>("#math-formula-source")!;
    input.value = "\\sum_{i=1}^{n} i";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    [...container!.querySelectorAll<HTMLButtonElement>("button")]
      .find(button => button.textContent?.includes("Inserir fórmula"))?.click();

    await vi.waitFor(() => {
      const saved = editorDom.editor.state.doc.toJSON();
      expect(saved.content.some(node => node.type === "blockMath" && node.attrs?.latex === "\\sum_{i=1}^{n} i")).toBe(true);
    });
  });

});


describe("RichTextEditor task lists", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renders legacy Markdown task lists and saves checkbox changes", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="task-markdown-note"
        document={null}
        text={["- [ ] Revisar rascunho", "- [x] Enviar versao final"].join("\n")}
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelectorAll(".task-item")).toHaveLength(2));
    const checkboxes = Array.from(container.querySelectorAll<HTMLInputElement>(".task-item input[type=checkbox]"));
    expect(checkboxes.map((checkbox) => checkbox.checked)).toEqual([false, true]);
    checkboxes[0].click();

    await vi.waitFor(() => {
      const saved = onChange.mock.calls.at(-1)?.[0] as ProseMirrorDocument | undefined;
      const list = saved?.content.find((node) => node.type === "taskList");
      expect(list?.content?.[0].attrs?.checked).toBe(true);
    });
  });

  it("inserts a task list from the slash command menu", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="task-slash-note"
        document={{ type: "doc", content: [{ type: "paragraph" }] }}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".tiptap-content")).not.toBeNull());
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & {
      editor: any;
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("/li");
    await vi.waitFor(() => expect(container!.querySelector(".suggestion-popup")).not.toBeNull());
    const command = Array.from(container.querySelectorAll<HTMLButtonElement>(".suggestion-item"))
      .find((button) => button.textContent?.includes("Lista de tarefas"));
    expect(command).toBeTruthy();
    command!.click();

    await vi.waitFor(() => expect(container!.querySelector(".task-list .task-item input[type=checkbox]")).not.toBeNull());
    const selection = editorDom.editor.state.selection.$from;
    expect(selection.parent.type.name).toBe("paragraph");
    expect(selection.node(selection.depth - 1).type.name).toBe("taskItem");

    editorDom.editor.commands.insertContent("Escrever ao lado da caixa");
    await vi.waitFor(() => {
      expect(container!.querySelector(".task-item-content")?.textContent).toBe("Escrever ao lado da caixa");
    });
    const item = container!.querySelector(".task-item")!;
    expect(item.children[0].classList.contains("task-checkbox")).toBe(true);
    expect(item.children[1].classList.contains("task-item-content")).toBe(true);
    const saved = onChange.mock.calls.at(-1)?.[0] as ProseMirrorDocument;
    expect(saved.content.some((node) => node.type === "taskList")).toBe(true);
  });
});


describe("RichTextEditor code blocks", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("inserts a code block from the slash command and keeps the caret inside it", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="code-slash-note"
        document={{ type: "doc", content: [{ type: "paragraph" }] }}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".tiptap-content")).not.toBeNull());
    const editorDom = container!.querySelector(".tiptap-content") as HTMLElement & {
      editor: any;
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("/code");

    await vi.waitFor(() => {
      expect([...container!.querySelectorAll(".suggestion-item")]
        .some(button => button.textContent?.includes("Bloco de código"))).toBe(true);
    });
    [...container!.querySelectorAll<HTMLButtonElement>(".suggestion-item")]
      .find(button => button.textContent?.includes("Bloco de código"))?.click();

    await vi.waitFor(() => {
      expect(editorDom.editor.state.selection.$from.parent.type.name).toBe("codeBlock");
    });
    editorDom.editor.commands.insertContent("const answer = 42;");

    await vi.waitFor(() => {
      const code = container!.querySelector(".tiptap-content pre code");
      expect(code?.textContent).toBe("const answer = 42;");
    });

    const languageSelector = container!.querySelector<HTMLSelectElement>(".rich-code-block-language");
    expect(languageSelector?.getAttribute("aria-label")).toBe("Sintaxe do bloco de código");
    expect(languageSelector).not.toBeNull();
    languageSelector!.value = "python";
    languageSelector!.dispatchEvent(new Event("change", { bubbles: true }));

    await vi.waitFor(() => {
      const codeBlock = editorDom.editor.getJSON().content.find((node: any) => node.type === "codeBlock");
      expect(codeBlock?.attrs?.language).toBe("python");
      expect(codeBlock?.content?.[0]?.text).toBe("const answer = 42;");
      expect(languageSelector!.value).toBe("python");
    });

    const saved = onChange.mock.calls.at(-1)?.[0] as ProseMirrorDocument;
    expect(saved.content.some(node =>
      node.type === "codeBlock"
        && node.attrs?.language === "python"
        && node.content?.[0]?.text === "const answer = 42;"
    )).toBe(true);
  });
});



describe("RichTextEditor task progress", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("adds a note-wide progress bar and updates it when tasks are checked", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    const documentContent: ProseMirrorDocument = {
      type: "doc",
      content: [
        { type: "paragraph" },
        {
          type: "taskList",
          content: [
            { type: "taskItem", attrs: { checked: true }, content: [{ type: "paragraph", content: [{ type: "text", text: "One done" }] }] },
            { type: "taskItem", attrs: { checked: false }, content: [{ type: "paragraph", content: [{ type: "text", text: "Two pending" }] }] },
          ],
        },
        {
          type: "taskList",
          content: [
            { type: "taskItem", attrs: { checked: false }, content: [{ type: "paragraph", content: [{ type: "text", text: "Three pending" }] }] },
          ],
        },
      ],
    };
    dispose = render(() => (
      <RichTextEditor
        noteId="task-progress-note"
        document={documentContent}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelectorAll(".task-item")).toHaveLength(3));
    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & { editor: any };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.setTextSelection(1);
    editorDom.editor.commands.insertContent(" /progress");
    await vi.waitFor(() => expect(container!.querySelector(".suggestion-popup")).not.toBeNull());
    const command = Array.from(container.querySelectorAll<HTMLButtonElement>(".suggestion-item"))
      .find((button) => button.textContent?.includes("Progresso das tarefas"));
    expect(command).toBeTruthy();
    expect(command!.querySelector(".suggestion-icon svg")).not.toBeNull();
    expect(command!.querySelector(".suggestion-icon")?.textContent).toBe("");
    expect(command!.querySelector(".suggestion-kind")?.textContent).toBe("progresso");
    command!.click();

    const progress = container.querySelector<HTMLElement>(".task-progress");
    await vi.waitFor(() => expect(progress?.dataset.percent).toBe("33"));
    expect(progress?.dataset.total).toBe("3");
    expect(progress?.dataset.completed).toBe("1");
    expect(progress?.querySelector(".task-progress-count")?.textContent).toBe("1/3 concluídas");

    const checkboxes = container.querySelectorAll<HTMLInputElement>(".task-item input[type=checkbox]");
    checkboxes[1].click();
    await vi.waitFor(() => expect(progress?.dataset.percent).toBe("67"));
    expect(progress?.dataset.completed).toBe("2");
    expect(progress?.querySelector(".task-progress-percent")?.textContent).toBe("67%");

    const saved = onChange.mock.calls.at(-1)?.[0] as ProseMirrorDocument;
    expect(saved.content.some((node) => node.type === "taskProgress")).toBe(true);
  });

  it("shows zero progress when the note has no tasks", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="task-progress-empty-note"
        document={{ type: "doc", content: [{ type: "taskProgress" }] }}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".task-progress")).not.toBeNull());
    const progress = container.querySelector<HTMLElement>(".task-progress")!;
    expect(progress.dataset.percent).toBe("0");
    expect(progress.dataset.total).toBe("0");
    expect(progress.querySelector(".task-progress-count")?.textContent).toBe("Nenhuma tarefa nesta nota");
  });

  it("removes the progress block when its close button is clicked", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="task-progress-remove-note"
        document={{
          type: "doc",
          content: [
            { type: "taskProgress" },
            { type: "paragraph", content: [{ type: "text", text: "Nota" }] },
          ],
        }}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".task-progress-remove")).not.toBeNull());
    const remove = container!.querySelector<HTMLButtonElement>(".task-progress-remove")!;
    expect(remove.getAttribute("aria-label")).toBe("Remover progresso das tarefas");
    remove.click();

    await vi.waitFor(() => expect(container!.querySelector(".task-progress")).toBeNull());
    await vi.waitFor(() => {
      const saved = onChange.mock.calls.at(-1)?.[0] as ProseMirrorDocument | undefined;
      expect(saved?.content.some((node) => node.type === "taskProgress")).toBe(false);
      expect(saved?.content[0]?.type).toBe("paragraph");
    });
  });

  it("keeps a valid paragraph when the only progress block is removed", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="task-progress-only-note"
        document={{ type: "doc", content: [{ type: "taskProgress" }] }}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".task-progress-remove")).not.toBeNull());
    container!.querySelector<HTMLButtonElement>(".task-progress-remove")!.click();

    await vi.waitFor(() => expect(container!.querySelector(".task-progress")).toBeNull());
    await vi.waitFor(() => {
      const saved = onChange.mock.calls.at(-1)?.[0] as ProseMirrorDocument | undefined;
      expect(saved?.content).toEqual([{ type: "paragraph" }]);
    });
  });
});


describe("YouTube blocks and timestamp markers", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("inserts a YouTube video through the slash command", async () => {
    const onChange = vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="youtube-insert-note"
        document={{ type: "doc", content: [{ type: "paragraph" }] }}
        text=""
        onChange={onChange}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".tiptap-content")).not.toBeNull());
    const editorDom = container!.querySelector(".tiptap-content") as HTMLElement & {
      editor: {
        commands: { focus: () => void; insertContent: (content: string) => void };
        state: { doc: { toJSON: () => ProseMirrorDocument } };
      };
    };
    editorDom.editor.commands.focus();
    editorDom.editor.commands.insertContent("/youtube");

    await vi.waitFor(() => {
      expect([...container!.querySelectorAll(".suggestion-item")].some(button => button.textContent?.includes("Vídeo do YouTube"))).toBe(true);
    });
    [...container!.querySelectorAll<HTMLButtonElement>(".suggestion-item")]
      .find(button => button.textContent?.includes("Vídeo do YouTube"))?.click();

    await vi.waitFor(() => expect(container!.querySelector("#youtube-video-url")).not.toBeNull());
    const input = container!.querySelector<HTMLInputElement>("#youtube-video-url")!;
    input.value = "https://youtu.be/dQw4w9WgXcQ?t=186";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    [...container!.querySelectorAll<HTMLButtonElement>("button")]
      .find(button => button.textContent?.includes("Inserir vídeo"))?.click();

    await vi.waitFor(() => expect(container!.querySelector("#youtube-video-url")).toBeNull());
    await vi.waitFor(() => {
      const saved = editorDom.editor.state.doc.toJSON();
      expect(
        saved.content.some(node => node.type === "youtubeVideo" && node.attrs?.videoId === "dQw4w9WgXcQ"),
        JSON.stringify(saved),
      ).toBe(true);
    });
  });

  it("turns timestamps after a video into links targeting that block", async () => {
    const blockId = "0123456789abcdef0123456789abcdef";
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(() => (
      <RichTextEditor
        noteId="youtube-timestamp-note"
        document={{
          type: "doc",
          content: [
            { type: "youtubeVideo", attrs: { blockId, videoId: "dQw4w9WgXcQ" } },
            { type: "paragraph", content: [{ type: "text", text: "Goroutines começam aqui [3:06]." }] },
          ],
        }}
        text=""
        onChange={() => {}}
        onOpenNote={() => {}}
      />
    ), container);

    await vi.waitFor(() => expect(container!.querySelector(".video-timestamp-link")).not.toBeNull());
    const timestamp = container!.querySelector<HTMLButtonElement>(".video-timestamp-link")!;
    expect(timestamp.tagName).toBe("BUTTON");
    expect(timestamp.type).toBe("button");
    expect(timestamp.hasAttribute("href")).toBe(false);
    expect(timestamp.textContent).toBe("[3:06]");
    expect(timestamp.getAttribute("aria-label")).toBe("Reproduzir a partir de 3:06");
    expect(timestamp.dataset.videoBlockId).toBe(blockId);
    expect(timestamp.dataset.videoSeconds).toBe("186");

    const seek = vi.fn();
    container!.addEventListener("core:youtube-seek", seek);
    timestamp.click();
    expect(seek).toHaveBeenCalledOnce();
    expect((seek.mock.calls[0][0] as CustomEvent).detail.seconds).toBe(186);
    container!.removeEventListener("core:youtube-seek", seek);
  });
});
