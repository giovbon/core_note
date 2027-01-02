import { createEffect, createMemo, createSignal, For, onCleanup, onSettled, Show } from "solid-js";
import { Editor, Mark, Node, mergeAttributes } from "@tiptap/core";
import { Plugin, TextSelection } from "@tiptap/pm/state";
import { Slice, type Node as ProseMirrorNode } from "@tiptap/pm/model";
import StarterKit from "@tiptap/starter-kit";
import CodeBlockLowlight from "@tiptap/extension-code-block-lowlight";
import { common, createLowlight } from "lowlight";
import { Mathematics } from "@tiptap/extension-mathematics";
import "katex/dist/katex.min.css";
import { NoteTable, NoteTableRow, NoteTableHeader, NoteTableCell } from "./NoteTable";
import { markdownDocument } from "../markdownDocument";
import "./NoteTable.css";
import "./RichTextCodeBlock.css";
import { api, type NoteSuggestion, type ProseMirrorDocument } from "../api";
import { findMarkerOccurrence, type TaskRevealTarget } from "../taskMarkers";
import { Icon, type IconName } from "./Icons";
import MathFormulaDialog, { type MathFormulaMode } from "./MathFormulaDialog";
import YouTubeVideoDialog from "./YouTubeVideoDialog";
import { createYouTubeVideoExtensions } from "../youtubeVideo";

interface Props {
  noteId: string;
  document?: ProseMirrorDocument | null;
  text: string;
  onChange: (document: ProseMirrorDocument) => void;
  onOpenNote: (id: string) => void;
  onCreateNote?: (title: string) => Promise<NoteSuggestion | null>;
  onError?: (message: string) => void;
  revealTarget?: TaskRevealTarget | null;
  focusRequest?: number;
}

function locateMarkerInDocument(doc: ProseMirrorNode, marker: string, occurrence: number): { from: number; to: number } | null {
  let text = "";
  const positions: number[] = [];
  const appendBoundary = (pos: number) => {
    text += "\n";
    positions.push(pos);
  };
  doc.descendants((node, pos) => {
    if (node.isText && node.text) {
      for (let index = 0; index < node.text.length; index += 1) {
        text += node.text[index];
        positions.push(pos + index);
      }
      return true;
    }
    if (node.type.name === "hardBreak") {
      appendBoundary(pos);
      return false;
    }
    if (!node.isInline && node.type.name !== "doc") {
      appendBoundary(pos);
    }
    return true;
  });
  const match = findMarkerOccurrence(text, marker, occurrence);
  if (!match) return null;
  const from = positions[match.start];
  const last = positions[match.end - 1];
  if (from === undefined || last === undefined) return null;
  return { from, to: last + 1 };
}

const InternalLink = Mark.create({
  name: "internalLink",
  inclusive: false,
  addAttributes() {
    return { noteId: { default: null, parseHTML: (element) => element.getAttribute("data-note-id"),
      renderHTML: (attrs) => ({ "data-note-id": attrs.noteId }) } };
  },
  parseHTML() { return [{ tag: "span[data-note-id]" }]; },
  renderHTML({ HTMLAttributes }) {
    return ["span", mergeAttributes(HTMLAttributes, { class: "internal-note-link", title: "Clique para abrir a nota" }), 0];
  },
});


const InlineImage = Node.create({
  name: "image", inline: true, group: "inline", atom: true, draggable: true,
  addAttributes() {
    return {
      attachmentId: { default: null, parseHTML: (element) => element.getAttribute("data-attachment-id") },
      alt: { default: null }, title: { default: null },
    };
  },
  parseHTML() { return [{ tag: "img[data-attachment-id]" }]; },
  renderHTML({ HTMLAttributes }) {
    const attachmentId = String(HTMLAttributes.attachmentId ?? "");
    return ["img", mergeAttributes(HTMLAttributes, {
      src: api.attachmentPreviewUrl(attachmentId), "data-attachment-id": attachmentId,
      class: "note-inline-image", loading: "lazy",
    })];
  },
});

const TaskList = Node.create({
  name: "taskList",
  group: "block",
  content: "taskItem+",
  parseHTML() { return [{ tag: 'ul[data-type="taskList"]' }]; },
  renderHTML({ HTMLAttributes }) {
    return ["ul", mergeAttributes(HTMLAttributes, { "data-type": "taskList", class: "task-list" }), 0];
  },
  addProseMirrorPlugins() {
    return [new Plugin({
      props: {
        handleTextInput: (view, from, to, text) => {
          if (from !== to || text !== " ") return false;
          const $from = view.state.doc.resolve(from);
          if ($from.parent.type.name !== "paragraph") return false;
          const before = $from.parent.textBetween(0, $from.parentOffset);
          const checked = /^[-*+]\s+\[([ xX])\]\s$/.exec(before + text);
          let listDepth = -1;
          for (let depth = $from.depth; depth >= 1; depth -= 1) {
            if ($from.node(depth).type.name === "bulletList") {
              listDepth = depth;
              break;
            }
          }
          const inList = listDepth >= 1;
          const typedMarker = inList
            ? /^\[([ xX])\]\s$/.exec(before + text)
            : checked;
          if (!typedMarker) return false;

          const schema = view.state.schema;
          const isChecked = typedMarker[1].toLowerCase() === "x";
          if (inList) {
            const list = $from.node(listDepth);
            const currentItem = $from.node(listDepth + 1);
            if (currentItem.firstChild !== $from.parent) return false;
            const converted: ProseMirrorNode[] = [];
            let targetIndex = -1;
            list.forEach((item) => {
              let itemChecked = false;
              const blocks = item.content.content.map((block) => {
                if (block.type.name !== "paragraph" || !block.firstChild?.isText) return block;
                const first = block.firstChild;
                const marker = /^\[([ xX])\]\s?/.exec(first.text ?? "");
                if (!marker) return block;
                itemChecked = marker[1].toLowerCase() === "x";
                const remaining = (first.text ?? "").slice(marker[0].length);
                const content = block.content.content.slice();
                if (remaining) content[0] = schema.text(remaining, first.marks);
                else content.shift();
                return block.type.create(block.attrs, content, block.marks);
              });
              if (item === currentItem) {
                itemChecked = isChecked;
                targetIndex = converted.length;
              }
              converted.push(schema.nodes.taskItem.create({ checked: itemChecked }, blocks));
            });
            if (targetIndex < 0) return false;
            const taskList = schema.nodes.taskList.create(null, converted);
            const listPos = $from.before(listDepth);
            const tr = view.state.tr.replaceWith(listPos, listPos + list.nodeSize, taskList);
            let cursor = listPos + 1;
            for (let index = 0; index < targetIndex; index += 1) cursor += converted[index].nodeSize;
            tr.setSelection(TextSelection.near(tr.doc.resolve(cursor + 2)));
            view.dispatch(tr.scrollIntoView());
            return true;
          }

          const paragraph = $from.parent;
          const paragraphPos = $from.before($from.depth);
          const item = schema.nodes.taskItem.create({ checked: isChecked }, [schema.nodes.paragraph.create()]);
          const taskList = schema.nodes.taskList.create(null, [item]);
          const tr = view.state.tr.replaceWith(paragraphPos, paragraphPos + paragraph.nodeSize, taskList);
          tr.setSelection(TextSelection.near(tr.doc.resolve(paragraphPos + 3)));
          view.dispatch(tr.scrollIntoView());
          return true;
        },
      },
    })];
  },
});

const TaskItem = Node.create({
  name: "taskItem",
  content: "paragraph block*",
  defining: true,
  addAttributes() {
    return {
      checked: {
        default: false,
        parseHTML: (element) => element.getAttribute("data-checked") === "true"
          || element.querySelector('input[type="checkbox"]')?.hasAttribute("checked") === true,
        renderHTML: (attributes) => ({ "data-checked": String(Boolean(attributes.checked)) }),
      },
    };
  },
  parseHTML() {
    return [{
      tag: 'li[data-type="taskItem"]',
      contentElement: (element) => element.querySelector(".task-item-content") ?? element,
    }];
  },
  renderHTML({ node, HTMLAttributes }) {
    const checked = Boolean(node.attrs.checked);
    return ["li", mergeAttributes(HTMLAttributes, {
      "data-type": "taskItem",
      "data-checked": String(checked),
      class: "task-item",
    }), [
      "label", { class: "task-checkbox", contenteditable: "false" },
      ["input", { type: "checkbox", ...(checked ? { checked: "checked" } : {}), disabled: "disabled" }],
      ["span", { class: "task-checkbox-mark" }],
    ], ["div", { class: "task-item-content" }, 0]];
  },
  addNodeView() {
    return ({ node, view, getPos }) => {
      let currentNode = node;
      const dom = document.createElement("li");
      dom.className = "task-item";
      dom.dataset.type = "taskItem";
      const label = document.createElement("label");
      label.className = "task-checkbox";
      const checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      const mark = document.createElement("span");
      mark.className = "task-checkbox-mark";
      label.append(checkbox, mark);
      const contentDOM = document.createElement("div");
      contentDOM.className = "task-item-content";
      dom.append(label, contentDOM);

      const syncCheckbox = () => {
        const checked = Boolean(currentNode.attrs.checked);
        checkbox.checked = checked;
        checkbox.setAttribute("aria-label", checked ? "Marcar tarefa como pendente" : "Marcar tarefa como concluída");
        dom.dataset.checked = String(checked);
      };
      const handleChange = () => {
        if (typeof getPos !== "function") return;
        const position = getPos();
        if (typeof position !== "number") return;
        const current = view.state.doc.nodeAt(position);
        if (!current || current.type.name !== "taskItem") return;
        view.dispatch(view.state.tr.setNodeMarkup(position, undefined, {
          ...current.attrs,
          checked: checkbox.checked,
        }));
      };
      checkbox.addEventListener("change", handleChange);
      syncCheckbox();

      return {
        dom,
        contentDOM,
        update(updatedNode) {
          if (updatedNode.type.name !== "taskItem") return false;
          currentNode = updatedNode;
          syncCheckbox();
          return true;
        },
        stopEvent(event) { return event.target === checkbox; },
        ignoreMutation(mutation) { return mutation.type === "attributes" && mutation.target === checkbox; },
        destroy() { checkbox.removeEventListener("change", handleChange); },
      };
    };
  },
});


function getTaskProgress(doc: ProseMirrorNode): { total: number; completed: number; percent: number } {
  let total = 0;
  let completed = 0;
  doc.descendants((node) => {
    if (node.type.name === "taskItem") {
      total += 1;
      if (Boolean(node.attrs.checked)) completed += 1;
    }
    return true;
  });
  return { total, completed, percent: total ? Math.round(completed / total * 100) : 0 };
}

function renderTaskProgress(element: HTMLElement, doc: ProseMirrorNode) {
  const progress = getTaskProgress(doc);
  const count = element.querySelector<HTMLElement>(".task-progress-count");
  const percent = element.querySelector<HTMLElement>(".task-progress-percent");
  const fill = element.querySelector<HTMLElement>(".task-progress-fill");
  const track = element.querySelector<HTMLElement>(".task-progress-track");
  const label = element.querySelector<HTMLElement>(".task-progress-label");

  element.dataset.total = String(progress.total);
  element.dataset.completed = String(progress.completed);
  element.dataset.percent = String(progress.percent);
  if (count) {
    count.textContent = progress.total
      ? `${progress.completed}/${progress.total} concluídas`
      : "Nenhuma tarefa nesta nota";
  }
  if (percent) percent.textContent = `${progress.percent}%`;
  if (fill) fill.style.width = `${progress.percent}%`;
  if (track) {
    track.setAttribute("aria-valuenow", String(progress.percent));
    track.setAttribute("aria-valuetext", progress.total
      ? `${progress.completed} de ${progress.total} tarefas concluídas`
      : "Nenhuma tarefa nesta nota");
  }
  if (label) label.textContent = "Progresso das tarefas";
}

function createCloseIcon(): SVGSVGElement {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon");
  svg.setAttribute("width", "15");
  svg.setAttribute("height", "15");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.8");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.setAttribute("aria-hidden", "true");
  for (const d of ["m6 6 12 12", "m18 6-12 12"]) {
    const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("d", d);
    svg.append(path);
  }
  return svg;
}

const TaskProgress = Node.create({
  name: "taskProgress",
  group: "block",
  atom: true,
  selectable: false,
  parseHTML() { return [{ tag: 'section[data-type="taskProgress"]' }]; },
  renderHTML() {
    return ["section", {
      "data-type": "taskProgress",
      class: "task-progress",
      contenteditable: "false",
    }, [
      "div", { class: "task-progress-header" },
      ["span", { class: "task-progress-label" }, "Progresso das tarefas"],
      ["span", { class: "task-progress-count" }, "0/0 concluídas"],
      ["span", { class: "task-progress-percent" }, "0%"],
      ["button", {
        type: "button",
        class: "task-progress-remove",
        "aria-label": "Remover progresso das tarefas",
        title: "Remover progresso das tarefas",
      }, ["svg", {
        class: "icon",
        width: "15",
        height: "15",
        viewBox: "0 0 24 24",
        fill: "none",
        stroke: "currentColor",
        "stroke-width": "1.8",
        "stroke-linecap": "round",
        "stroke-linejoin": "round",
        "aria-hidden": "true",
      }, ["path", { d: "m6 6 12 12" }], ["path", { d: "m18 6-12 12" }]]],
    ], [
      "div", { class: "task-progress-track", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": "0" },
      ["div", { class: "task-progress-fill" }],
    ]];
  },
  addNodeView() {
    return ({ view, getPos }) => {
      const dom = document.createElement("section");
      dom.className = "task-progress";
      dom.dataset.type = "taskProgress";
      dom.contentEditable = "false";
      dom.setAttribute("role", "group");
      dom.setAttribute("aria-label", "Progresso das tarefas");

      const header = document.createElement("div");
      header.className = "task-progress-header";
      const label = document.createElement("span");
      label.className = "task-progress-label";
      label.textContent = "Progresso das tarefas";
      const count = document.createElement("span");
      count.className = "task-progress-count";
      const percent = document.createElement("span");
      percent.className = "task-progress-percent";
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "task-progress-remove";
      remove.setAttribute("aria-label", "Remover progresso das tarefas");
      remove.title = "Remover progresso das tarefas";
      remove.append(createCloseIcon());
      const handleRemove = () => {
        if (typeof getPos !== "function") return;
        const position = getPos();
        if (typeof position !== "number") return;
        const current = view.state.doc.nodeAt(position);
        if (!current || current.type.name !== "taskProgress") return;
        const { state } = view;
        const $position = state.doc.resolve(position);
        const transaction = $position.parent.childCount === 1
          ? state.tr.replaceWith(position, position + current.nodeSize, state.schema.nodes.paragraph.create())
          : state.tr.delete(position, position + current.nodeSize);
        view.dispatch(transaction);
        view.focus();
      };
      remove.addEventListener("click", handleRemove);
      header.append(label, count, percent, remove);

      const track = document.createElement("div");
      track.className = "task-progress-track";
      track.setAttribute("role", "progressbar");
      track.setAttribute("aria-label", "Percentual de tarefas concluídas");
      track.setAttribute("aria-valuemin", "0");
      track.setAttribute("aria-valuemax", "100");
      const fill = document.createElement("div");
      fill.className = "task-progress-fill";
      track.append(fill);
      dom.append(header, track);

      renderTaskProgress(dom, view.state.doc);
      return {
        dom,
        update(updatedNode) {
          return updatedNode.type.name === "taskProgress";
        },
        stopEvent() { return true; },
        ignoreMutation() { return true; },
        destroy() { remove.removeEventListener("click", handleRemove); },
      };
    };
  },
  addProseMirrorPlugins() {
    return [new Plugin({
      view: (view) => {
        const refresh = () => {
          view.dom.querySelectorAll<HTMLElement>('[data-type="taskProgress"]').forEach((element) => {
            renderTaskProgress(element, view.state.doc);
          });
        };
        refresh();
        return { update: refresh };
      },
    })];
  },
});

function toDocument(document: ProseMirrorDocument | null | undefined, text: string): ProseMirrorDocument {
  if (document) return document;
  if (/(?:^|\n)\s*[-*+]\s+\[[ xX]\](?:\s|$)/m.test(text)) {
    return markdownDocument(text, typeof window !== "undefined" ? window.location.href : "http://localhost/");
  }
  return {
    type: "doc",
    content: [{
      type: "paragraph",
      content: text ? [{ type: "text", text }] : [],
    }],
  };
}

// Tiptap adds default presentation attributes (notably link.class and
// orderedList.type) to JSON. Persist only attributes supported by the note
// document schema.
const persistedNodeAttrs: Record<string, readonly string[]> = {
  heading: ["level"],
  orderedList: ["start"],
  codeBlock: ["language"],
  image: ["attachmentId", "alt", "title"],
  inlineMath: ["latex"],
  blockMath: ["latex"],
  taskItem: ["checked"],
  youtubeVideo: ["blockId", "videoId"],
};

const richTextLowlight = createLowlight(common);

const codeLanguageLabels: Record<string, string> = {
  bash: "Bash",
  c: "C",
  cpp: "C++",
  csharp: "C#",
  css: "CSS",
  diff: "Diff",
  go: "Go",
  graphql: "GraphQL",
  ini: "INI / TOML",
  java: "Java",
  javascript: "JavaScript",
  json: "JSON",
  kotlin: "Kotlin",
  less: "Less",
  lua: "Lua",
  makefile: "Makefile",
  markdown: "Markdown",
  objectivec: "Objective-C",
  perl: "Perl",
  php: "PHP",
  "php-template": "PHP template",
  plaintext: "Texto simples",
  python: "Python",
  "python-repl": "Python REPL",
  r: "R",
  ruby: "Ruby",
  rust: "Rust",
  scss: "SCSS",
  shell: "Shell",
  sql: "SQL",
  swift: "Swift",
  typescript: "TypeScript",
  vbnet: "Visual Basic .NET",
  wasm: "WebAssembly",
  xml: "HTML / XML",
  yaml: "YAML",
};

const codeLanguageOptions = [
  { value: "", label: "Automático" },
  ...richTextLowlight.listLanguages()
    .filter((language) => language !== "plaintext")
    .sort((left, right) => (codeLanguageLabels[left] ?? left).localeCompare(codeLanguageLabels[right] ?? right))
    .map((language) => ({
      value: language,
      label: codeLanguageLabels[language] ?? language,
    })),
  { value: "plaintext", label: "Texto simples" },
];

const CodeBlockWithLanguage = CodeBlockLowlight.extend({
  addNodeView() {
    return ({ node, view, getPos }) => {
      let currentNode = node;
      const dom = document.createElement("div");
      dom.className = "rich-code-block";
      dom.dataset.type = "codeBlock";

      const toolbar = document.createElement("div");
      toolbar.className = "rich-code-block-toolbar";
      toolbar.contentEditable = "false";

      const label = document.createElement("span");
      label.className = "rich-code-block-label";
      label.textContent = "Sintaxe";

      const select = document.createElement("select");
      select.className = "rich-code-block-language";
      select.setAttribute("aria-label", "Sintaxe do bloco de código");
      select.title = "Escolher linguagem do bloco de código";
      for (const option of codeLanguageOptions) {
        const element = document.createElement("option");
        element.value = option.value;
        element.textContent = option.label;
        select.append(element);
      }

      const pre = document.createElement("pre");
      pre.className = "rich-code-block-pre";
      const code = document.createElement("code");
      pre.append(code);
      toolbar.append(label, select);
      dom.append(toolbar, pre);

      const syncLanguage = () => {
        const language = typeof currentNode.attrs.language === "string"
          ? currentNode.attrs.language
          : "";
        if (language && !Array.from(select.options).some((option) => option.value === language)) {
          const unknown = document.createElement("option");
          unknown.value = language;
          unknown.textContent = language;
          select.add(unknown, 1);
        }
        select.value = language;
        const previousLanguage = code.dataset.language ?? "";
        if (previousLanguage) code.classList.remove(`language-${previousLanguage}`);
        if (language) {
          code.classList.add(`language-${language}`);
          code.dataset.language = language;
        } else {
          delete code.dataset.language;
        }
      };

      const changeLanguage = () => {
        const position = getPos();
        if (typeof position !== "number") return;
        const latestNode = view.state.doc.nodeAt(position);
        if (!latestNode || latestNode.type.name !== "codeBlock") return;
        const language = select.value || null;
        if ((latestNode.attrs.language ?? null) !== language) {
          view.dispatch(view.state.tr.setNodeMarkup(position, undefined, {
            ...latestNode.attrs,
            language,
          }));
        }
        view.focus();
      };

      select.addEventListener("change", changeLanguage);
      syncLanguage();

      return {
        dom,
        contentDOM: code,
        update(updatedNode) {
          if (updatedNode.type !== currentNode.type) return false;
          currentNode = updatedNode;
          syncLanguage();
          return true;
        },
        stopEvent(event) {
          return event.target instanceof Element && toolbar.contains(event.target);
        },
        ignoreMutation(mutation) {
          return mutation.type === "selection"
            || (mutation.target instanceof Element && toolbar.contains(mutation.target));
        },
        destroy() {
          select.removeEventListener("change", changeLanguage);
        },
      };
    };
  },
}).configure({
  lowlight: richTextLowlight,
  enableTabIndentation: true,
  tabSize: 2,
});

function toPersistedDocument(document: ProseMirrorDocument): ProseMirrorDocument {
  function cleanAttrs(attrs: Record<string, unknown> | undefined, allowed: readonly string[]): Record<string, unknown> | undefined {
    if (!attrs) return undefined;
    const cleaned: Record<string, unknown> = {};
    for (const key of allowed) {
      const value = attrs[key];
      if (value !== undefined && value !== null) cleaned[key] = value;
    }
    return Object.keys(cleaned).length > 0 ? cleaned : undefined;
  }

  function clean(node: any): any {
    const result = { ...node };
    const allowed = persistedNodeAttrs[node.type];
    const attrs = allowed ? cleanAttrs(node.attrs, allowed) : undefined;
    if (attrs) result.attrs = attrs;
    else delete result.attrs;
    if (node.content) result.content = node.content.map(clean);
    if (node.marks) result.marks = node.marks.map((mark: any) => {
      if (mark.type === "link") {
        const { href, target, rel } = mark.attrs ?? {};
        return { type: "link", attrs: { href, ...(target != null ? { target } : {}), ...(rel != null ? { rel } : {}) } };
      }
      if (mark.type === "internalLink") {
        return { type: "internalLink", attrs: { noteId: mark.attrs?.noteId } };
      }
      if (mark.type === "videoTimestamp") {
        return { type: "videoTimestamp", attrs: { blockId: mark.attrs?.blockId, seconds: mark.attrs?.seconds } };
      }
      return { type: mark.type };
    });
    return result;
  }
  return clean(document) as ProseMirrorDocument;
}

type SuggestMode = "trigger" | "wrap" | "slash";

export default function RichTextEditor(props: Props) {
  let editorElement: HTMLDivElement | undefined;
  let suggestionElement: HTMLDivElement | undefined;
  let imageInput: HTMLInputElement | undefined;
  let lastNoteId: string | undefined;
  let lastRevealKey = "";
  let lastFocusRequest = 0;
  const [editor, setEditor] = createSignal<Editor | null>(null);
  const [pointerSelecting, setPointerSelecting] = createSignal(false);
  const [selectionVersion, setSelectionVersion] = createSignal(0);
  const [editorFocused, setEditorFocused] = createSignal(false);
  const [viewportTick, setViewportTick] = createSignal(0);
  const [formulaDialog, setFormulaDialog] = createSignal<{ mode: MathFormulaMode; latex: string; position?: number } | null>(null);
  const [youtubeDialog, setYouTubeDialog] = createSignal(false);

  const [suggestOpen, setSuggestOpen] = createSignal(false);
  const [suggestMode, setSuggestMode] = createSignal<SuggestMode>("trigger");
  const [suggestQuery, setSuggestQuery] = createSignal("");
  const [suggestStart, setSuggestStart] = createSignal(0);
  const [suggestItems, setSuggestItems] = createSignal<NoteSuggestion[]>([]);
  const [suggestIndex, setSuggestIndex] = createSignal(0);
  const [suggestPosition, setSuggestPosition] = createSignal({ top: 0, left: 0 });
  const [suggestLoading, setSuggestLoading] = createSignal(false);
  const [suggestCreating, setSuggestCreating] = createSignal(false);
  let wrapRange: { from: number; to: number } | null = null;
  let suggestTimer: number | undefined;
  let suggestRequest = 0;
  let lastAnchorPos = 0;
  let pendingYouTubeInsertPosition: number | null = null;

  function closeSuggestions() {
    window.clearTimeout(suggestTimer);
    setSuggestOpen(false);
    setSuggestLoading(false);
    setSuggestCreating(false);
    wrapRange = null;
    suggestRequest += 1;
  }

  function loadSuggestions(query: string) {
    window.clearTimeout(suggestTimer);
    const request = ++suggestRequest;
    suggestTimer = window.setTimeout(async () => {
      if (!suggestOpen()) return;
      setSuggestLoading(true);
      try {
        const items = (await api.suggestNotes(query)).filter((item) => item.noteId !== props.noteId);
        if (request !== suggestRequest || !suggestOpen()) return;
        setSuggestItems(items);
        setSuggestIndex(0);
      } catch {
        if (request === suggestRequest && suggestOpen()) {
          setSuggestItems([]);
          setSuggestIndex(0);
        }
      } finally {
        if (request === suggestRequest) setSuggestLoading(false);
      }
    }, query ? 90 : 0);
  }

  function positionSuggestion(instance: Editor, pos: number) {
    lastAnchorPos = pos;
    try {
      const coords = instance.view.coordsAtPos(pos);
      const width = suggestionElement?.offsetWidth || 364;
      const height = suggestionElement?.offsetHeight || 190;
      const gap = 8;
      const left = Math.max(10, Math.min(coords.left, window.innerWidth - width - 10));
      let top = coords.bottom + gap;
      if (top + height > window.innerHeight - 10) {
        top = Math.max(10, coords.top - height - gap);
      }
      setSuggestPosition((previous) => previous.top === top && previous.left === left ? previous : { top, left });
    } catch {
      // The position may be unavailable while the editor is being torn down.
    }
  }

  function syncTriggerSuggestion(instance: Editor) {
    if (suggestOpen() && suggestMode() === "wrap") return;
    const { state } = instance;
    const { $from, empty } = state.selection;
    if (!empty || !$from.parent.isTextblock || $from.parent.type.name === "codeBlock") {
      if (suggestOpen()) closeSuggestions();
      return;
    }
    const before = $from.parent.textBetween(0, $from.parentOffset, undefined, "\ufffc");
    const linkMatch = before.match(/\[\[([^\[\]\n]*)$/);
    const slashMatch = before.match(/(?:^|\s)\/([a-z]*)$/i);
    if (!linkMatch && !slashMatch) {
      if (suggestOpen()) closeSuggestions();
      return;
    }
    const mode: SuggestMode = linkMatch ? "trigger" : "slash";
    const match = linkMatch ?? slashMatch!;
    const start = state.selection.from - match[0].length + (mode === "slash" ? match[0].lastIndexOf("/") : 0);
    const query = linkMatch ? linkMatch[1] : slashMatch![1];
    const changed = !suggestOpen() || suggestMode() !== mode || suggestQuery() !== query || suggestStart() !== start;
    setSuggestMode(mode);
    setSuggestOpen(true);
    setSuggestStart(start);
    if (changed) {
      setSuggestQuery(query);
      setSuggestIndex(0);
      if (mode === "trigger") loadSuggestions(query);
      else {
        window.clearTimeout(suggestTimer);
        setSuggestItems([]);
        setSuggestLoading(false);
      }
    }
    positionSuggestion(instance, start);
  }

  const availableSlashCommands: Array<{
    id: string;
    title: string;
    description: string;
    kind: string;
    icon?: IconName;
    glyph?: string;
  }> = [
    { id: "image", title: "Inserir imagem", description: "Anexar imagem ao texto", kind: "arquivo", icon: "image" },
    { id: "tasks", title: "Lista de tarefas", description: "Lista com caixas de marcação", kind: "lista", icon: "list" },
    { id: "progress", title: "Progresso das tarefas", description: "Barra de progresso das tarefas desta nota", kind: "progresso", icon: "progress" },
    { id: "code", title: "Bloco de código", description: "Inserir código com destaque de sintaxe", kind: "código", icon: "code" },
    { id: "math", title: "Fórmula em linha", description: "Inserir expressão no parágrafo", kind: "LaTeX", glyph: "∑" },
    { id: "equation", title: "Equação em bloco", description: "Inserir fórmula destacada", kind: "LaTeX", glyph: "∑" },
    { id: "youtube", title: "Vídeo do YouTube", description: "Incorporar vídeo com progresso salvo e marcadores de tempo", kind: "vídeo", glyph: "▶" },
  ];

  function slashCommands() {
    const query = suggestQuery().toLowerCase();
    return availableSlashCommands.filter((command) => !query || command.id.startsWith(query) || command.title.toLowerCase().startsWith(query));
  }

  function openMathDialog(mode: MathFormulaMode, latex = "", position?: number) {
    closeSuggestions();
    setFormulaDialog({ mode, latex, ...(position === undefined ? {} : { position }) });
  }

  function confirmMathFormula(latex: string) {
    const pending = formulaDialog();
    const instance = editor();
    if (!pending || !instance) return;
    if (pending.position !== undefined) {
      const chain = instance.chain().setNodeSelection(pending.position);
      if (pending.mode === "inline") chain.updateInlineMath({ latex }).focus().run();
      else chain.updateBlockMath({ latex }).focus().run();
    } else if (pending.mode === "inline") {
      instance.chain().focus().insertInlineMath({ latex }).run();
    } else {
      instance.chain().focus().insertBlockMath({ latex }).run();
    }
  }

  function canCreateSuggestion() {
    if (suggestMode() !== "trigger" || !props.onCreateNote || suggestLoading() || suggestCreating()) return false;
    const title = suggestQuery().trim();
    if (!title) return false;
    return !suggestItems().some((item) => item.title.trim().toLowerCase() === title.toLowerCase());
  }

  function suggestionItemCount() {
    if (suggestMode() === "slash") return slashCommands().length;
    if (suggestMode() === "wrap") return suggestItems().length;
    return suggestItems().length + (canCreateSuggestion() ? 1 : 0);
  }

  function chooseSlashCommand() {
    const instance = editor();
    const command = slashCommands()[suggestIndex()];
    if (!instance || !command) { closeSuggestions(); return; }
    const from = suggestStart();
    const to = instance.state.selection.from;
    closeSuggestions();
    instance.view.dispatch(instance.state.tr.delete(from, to));
    if (command.id === "youtube") {
      pendingYouTubeInsertPosition = instance.state.selection.from;
      setYouTubeDialog(true);
      return;
    }
    instance.commands.focus();
    if (command.id === "image") chooseInlineImage();
    else if (command.id === "code") {
      // Convert the current paragraph so the caret stays inside the code block.
      instance.chain().focus().toggleCodeBlock().run();
    } else if (command.id === "tasks") {
      instance.chain().focus().insertContent({
        type: "taskList",
        content: [{ type: "taskItem", attrs: { checked: false }, content: [{ type: "paragraph" }] }],
      }).run();

      // insertContent can leave the selection after the new block. Move it
      // into the first task paragraph so typing starts beside the checkbox.
      const head = instance.state.selection.from;
      let target: { position: number; distance: number } | undefined;
      instance.state.doc.descendants((node, position) => {
        if (node.type.name !== "taskItem") return true;
        if (node.firstChild?.type.name === "paragraph") {
          const cursor = position + 2;
          const distance = Math.abs(head - (position + node.nodeSize));
          if (!target || distance < target.distance) target = { position: cursor, distance };
        }
        return false;
      });
      if (target) instance.chain().setTextSelection(target.position).focus().run();
    } else if (command.id === "progress") {
      instance.chain().focus().insertContent({ type: "taskProgress" }).run();
    } else openMathDialog(command.id === "math" ? "inline" : "block");
  }

  function chooseCurrentSuggestion() {
    if (suggestMode() === "slash") {
      chooseSlashCommand();
      return;
    }
    const index = suggestIndex();
    const item = suggestItems()[index];
    if (item) {
      chooseSuggestion(item);
      return;
    }
    if (suggestMode() === "trigger" && canCreateSuggestion() && index === suggestItems().length) {
      void createSuggestionFromQuery();
      return;
    }
    closeSuggestions();
  }

  function insertSuggestionLink(item: NoteSuggestion, from: number, to: number) {
    const instance = editor();
    if (!instance) return;
    const markType = instance.state.schema.marks.internalLink;
    const docSize = instance.state.doc.content.size;
    const safeFrom = Math.max(0, Math.min(from, docSize));
    const safeTo = Math.max(safeFrom, Math.min(to, docSize));
    const title = item.title || "Sem título";
    const tr = instance.state.tr.insertText(title, safeFrom, safeTo);
    if (markType) tr.addMark(safeFrom, safeFrom + title.length, markType.create({ noteId: item.noteId }));
    instance.view.dispatch(tr);
    instance.commands.focus();
  }

  async function createSuggestionFromQuery() {
    const instance = editor();
    const title = suggestQuery().trim();
    if (!instance || !title || suggestCreating() || !props.onCreateNote) {
      closeSuggestions();
      return;
    }
    const from = suggestStart();
    const to = instance.state.selection.from;
    setSuggestCreating(true);
    let created: NoteSuggestion | null = null;
    try {
      created = await props.onCreateNote(title);
    } catch {
      created = null;
    }
    setSuggestCreating(false);
    if (!created) {
      closeSuggestions();
      return;
    }
    if (editor() !== instance) return;
    closeSuggestions();
    if (to < from) return;
    insertSuggestionLink(created, from, to);
  }

  function chooseSuggestion(item: NoteSuggestion) {
    const instance = editor();
    if (!instance) return;
    const markType = instance.state.schema.marks.internalLink;
    if (suggestMode() === "wrap" && wrapRange) {
      const docSize = instance.state.doc.content.size;
      const from = Math.max(0, Math.min(wrapRange.from, docSize));
      const to = Math.max(from, Math.min(wrapRange.to, docSize));
      if (markType && to > from) {
        instance.view.dispatch(instance.state.tr.addMark(from, to, markType.create({ noteId: item.noteId })));
      }
      closeSuggestions();
      instance.commands.focus();
      return;
    }
    const from = suggestStart();
    const to = instance.state.selection.from;
    closeSuggestions();
    if (to < from) return;
    const title = item.title || "Sem título";
    const tr = instance.state.tr.insertText(title, from, to);
    if (markType) tr.addMark(from, from + title.length, markType.create({ noteId: item.noteId }));
    instance.view.dispatch(tr);
    instance.commands.focus();
  }

  function insertInternalLink() {
    const instance = editor();
    if (!instance) return;
    const { from, to } = instance.state.selection;
    if (from !== to) {
      closeSuggestions();
      setSuggestMode("wrap");
      wrapRange = { from, to };
      setSuggestStart(from);
      setSuggestQuery("");
      setSuggestOpen(true);
      setSuggestItems([]);
      setSuggestIndex(0);
      loadSuggestions("");
      positionSuggestion(instance, from);
      return;
    }
    closeSuggestions();
    setSuggestMode("trigger");
    instance.chain().focus().insertContent("[[").run();
    syncTriggerSuggestion(instance);
  }


  async function uploadAndInsertImage(file: File) {
    if (!file.type.startsWith("image/")) { props.onError?.("Selecione um arquivo de imagem."); return; }
    const targetEditor = editor();
    const targetNoteId = props.noteId;
    if (!targetEditor) return;
    try {
      const uploaded = await api.uploadInlineImage(targetNoteId, file);
      if (props.noteId !== targetNoteId || editor() !== targetEditor) return;
      targetEditor.chain().focus().insertContent({ type: "image", attrs: { attachmentId: uploaded.id, alt: file.name } }).run();
    } catch (error) {
      props.onError?.(error instanceof Error ? error.message : "Não foi possível inserir a imagem.");
    }
  }
  function chooseInlineImage() { imageInput?.click(); }

  function createVideoBlockId() {
    const bytes = new Uint8Array(16);
    window.crypto.getRandomValues(bytes);
    return Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join("");
  }

  function insertYouTubeVideo(videoId: string) {
    const instance = editor();
    if (!instance) return;

    const block = instance.state.schema.nodes.youtubeVideo.create({
      blockId: createVideoBlockId(),
      videoId,
    });
    const position = pendingYouTubeInsertPosition ?? instance.state.selection.from;
    pendingYouTubeInsertPosition = null;

    const { state, view } = instance;
    const $position = state.doc.resolve(Math.max(0, Math.min(position, state.doc.content.size)));
    if (!$position.parent.isTextblock) {
      const transaction = state.tr.insert($position.pos, block);
      view.dispatch(transaction.scrollIntoView());
      return;
    }

    const parent = $position.parent;
    const parentStart = $position.before();
    const parentEnd = $position.after();
    const beforeContent = parent.content.cut(0, $position.parentOffset);
    const afterContent = parent.content.cut($position.parentOffset);
    const replacement = [];
    if (beforeContent.size > 0) {
      replacement.push(parent.type.create(parent.attrs, beforeContent, parent.marks));
    }
    replacement.push(block);
    if (afterContent.size > 0) {
      replacement.push(parent.type.create(parent.attrs, afterContent, parent.marks));
    } else {
      replacement.push(state.schema.nodes.paragraph.create());
    }

    let transaction = state.tr.replaceWith(parentStart, parentEnd, replacement);
    const cursorPosition = parentStart
      + replacement.slice(0, replacement.length - 1).reduce((size, node) => size + node.nodeSize, 0)
      + 1;
    transaction = transaction.setSelection(TextSelection.near(transaction.doc.resolve(
      Math.min(cursorPosition, transaction.doc.content.size),
    )));
    view.dispatch(transaction.scrollIntoView());
  }

  onSettled(() => {
    if (!editorElement) return;
    const instance = new Editor({
      element: editorElement,
      extensions: [
        InternalLink,
        InlineImage,
        TaskList,
        TaskItem,
        TaskProgress,
        ...createYouTubeVideoExtensions(() => props.noteId, (message) => props.onError?.(message)),
        Mathematics.configure({
          inlineOptions: { onClick: (node, pos) => openMathDialog("inline", String(node.attrs.latex ?? ""), pos) },
          blockOptions: { onClick: (node, pos) => openMathDialog("block", String(node.attrs.latex ?? ""), pos) },
          katexOptions: { throwOnError: false, trust: false },
        }),
        NoteTable, NoteTableRow, NoteTableHeader, NoteTableCell,
        CodeBlockWithLanguage,
        StarterKit.configure({
          codeBlock: false,
          // External links are supported by the document schema.
          underline: false,
        }),
      ],
      content: toDocument(props.document, props.text),
      editorProps: {
        // Clipboard HTML is not imported into the document. Paste plain text
        // as paragraphs, retaining line breaks without importing markup.
        handlePaste: (view, event) => {
          const imageFile = Array.from(event.clipboardData?.files ?? []).find((file) => file.type.startsWith("image/"));
          if (imageFile) { event.preventDefault(); void uploadAndInsertImage(imageFile); return true; }
          event.preventDefault();
          const text = event.clipboardData?.getData("text/plain");
          if (!text) return true;
          const hasTaskMarkdown = /(?:^|\n)\s*[-*+]\s+\[[ xX]\](?:\s|$)/m.test(text);
          if (text.includes("|") || hasTaskMarkdown) {
            const doc = markdownDocument(text, window.location.href);
            if (doc.content.some(node => node.type === "table" || node.type === "taskList")) {
              view.dispatch(view.state.tr.replaceSelection(view.state.schema.nodeFromJSON(doc).slice(0)).scrollIntoView());
              return true;
            }
          }
          const lines = text.replace(/\r\n?/g, "\n").split("\n");
          const paragraphs = lines.map((line) => ({
            type: "paragraph",
            ...(line ? { content: [{ type: "text", text: line }] } : {}),
          }));
          const pasted = view.state.schema.nodeFromJSON({ type: "doc", content: paragraphs });
          // Open the pasted slice so its first and last lines merge into the
          // current paragraph instead of splitting it around a block insert.
          const slice = new Slice(pasted.content, 1, 1);
          view.dispatch(view.state.tr.replaceSelection(slice).scrollIntoView());
          return true;
        },
        // Do not import external HTML or files by dropping them into the editor.
        handleDrop: (_view, event) => {
          event.preventDefault();
          const imageFile = Array.from(event.dataTransfer?.files ?? []).find((file) => file.type.startsWith("image/"));
          if (imageFile) void uploadAndInsertImage(imageFile);
          return true;
        },
        handleKeyDown: (_view, event) => {
          if (!suggestOpen()) return false;
          const itemCount = suggestionItemCount();
          if (event.key === "ArrowDown") {
            event.preventDefault();
            if (itemCount > 0) setSuggestIndex((index) => (index + 1) % itemCount);
            return true;
          }
          if (event.key === "ArrowUp") {
            event.preventDefault();
            if (itemCount > 0) setSuggestIndex((index) => (index - 1 + itemCount) % itemCount);
            return true;
          }
          if (event.key === "Escape") {
            event.preventDefault();
            closeSuggestions();
            return true;
          }
          if (event.key === "Enter" || event.key === "Tab") {
            if (itemCount === 0) {
              closeSuggestions();
              return false;
            }
            event.preventDefault();
            chooseCurrentSuggestion();
            return true;
          }
          if (suggestMode() === "wrap" && !["Shift", "Control", "Alt", "Meta"].includes(event.key)) {
            closeSuggestions();
          }
          return false;
        },
        handleDOMEvents: {
          focus: () => {
            setEditorFocused(true);
            return false;
          },
          blur: () => {
            setEditorFocused(false);
            closeSuggestions();
            return false;
          },
          scroll: () => {
            const instance = editor();
            if (instance && suggestOpen()) positionSuggestion(instance, suggestMode() === "wrap" ? suggestStart() : instance.state.selection.from);
            return false;
          },
          click: (_view, event) => {
            if (!(event.target instanceof Element)) return false;
            const timestamp = event.target.closest("[data-video-block-id][data-video-seconds]");
            if (timestamp) {
              event.preventDefault();
              const blockId = timestamp.getAttribute("data-video-block-id") ?? "";
              const seconds = Number(timestamp.getAttribute("data-video-seconds"));
              const videoNode = Array.from(editorElement?.querySelectorAll<HTMLElement>('[data-type="youtubeVideo"][data-video-block-id]') ?? [])
                .find((element) => element.dataset.videoBlockId === blockId);
              if (videoNode && Number.isFinite(seconds) && seconds >= 0) {
                videoNode.dispatchEvent(new CustomEvent("core:youtube-seek", {
                  bubbles: true,
                  detail: { seconds },
                }));
              }
              return true;
            }
            const id = event.target.closest("[data-note-id]")?.getAttribute("data-note-id");
            if (!id) return false;
            event.preventDefault();
            props.onOpenNote(id);
            return true;
          },
        },
        handleClick: (_view, _pos, event) => {
          if (!(event.target instanceof Element)) return false;
          const id = event.target.closest("[data-note-id]")?.getAttribute("data-note-id");
          if (!id) return false;
          event.preventDefault();
          props.onOpenNote(id);
          return true;
        },
        attributes: {
          class: "tiptap-content",
          role: "textbox",
          "aria-label": "Conteúdo da nota",
          "aria-multiline": "true",
          spellcheck: "true",
        },
      },
      onUpdate: ({ editor: current }) => {
        props.onChange(toPersistedDocument(current.getJSON() as ProseMirrorDocument));
        syncTriggerSuggestion(current);
      },
      onSelectionUpdate: ({ editor: current }) => {
        setSelectionVersion((value) => value + 1);
        syncTriggerSuggestion(current);
      },
      onTransaction: () => setSelectionVersion((value) => value + 1),
    });
    instance.view.dispatch(instance.state.tr.setMeta("youtubeTimestampScan", true));
    setEditor(instance);
    return () => {
      closeSuggestions();
      instance.destroy();
    };
  });

  onCleanup(() => {
    window.clearTimeout(suggestTimer);
  });

  const finishPointerSelection = () => setPointerSelecting(false);
  window.addEventListener("pointerup", finishPointerSelection);
  window.addEventListener("pointercancel", finishPointerSelection);
  window.addEventListener("blur", finishPointerSelection);
  onCleanup(() => {
    window.removeEventListener("pointerup", finishPointerSelection);
    window.removeEventListener("pointercancel", finishPointerSelection);
    window.removeEventListener("blur", finishPointerSelection);
  });

  // Re-measure floating overlays when the page scrolls or the window resizes.
  const refreshOverlayPosition = (event?: Event) => {
    if (event?.target instanceof Element && event.target.closest(".suggestion-popup")) return;
    setViewportTick((value) => value + 1);
    const instance = editor();
    if (instance && suggestOpen()) {
      positionSuggestion(instance, suggestMode() === "wrap" ? suggestStart() : lastAnchorPos || instance.state.selection.from);
    }
  };
  window.addEventListener("scroll", refreshOverlayPosition, true);
  window.addEventListener("resize", refreshOverlayPosition);
  onCleanup(() => {
    window.removeEventListener("scroll", refreshOverlayPosition, true);
    window.removeEventListener("resize", refreshOverlayPosition);
  });

  // The popup height changes with the number of suggestions. Reposition after
  // render using the real box size so it never flies above the caret.
  createEffect(
    () => ({
      open: suggestOpen(),
      query: suggestQuery(),
      items: suggestItems(),
      loading: suggestLoading(),
      mode: suggestMode(),
      start: suggestStart(),
    }),
    (state) => {
      if (!state.open) return;
      window.requestAnimationFrame(() => {
        const instance = editor();
        if (!instance || !suggestOpen()) return;
        const anchor = state.mode === "wrap" ? state.start : lastAnchorPos || instance.state.selection.from;
        positionSuggestion(instance, anchor);
      });
    },
  );

  createEffect(
    () => {
      const instance = editor();
      const noteId = props.noteId;
      const incoming = toDocument(props.document, props.text);
      return {
        instance,
        noteId,
        incoming,
        incomingJSON: JSON.stringify(incoming),
        currentJSON: instance ? JSON.stringify(toPersistedDocument(instance.getJSON() as ProseMirrorDocument)) : "",
      };
    },
    (state) => {
      if (!state.instance) return;
      if (state.noteId !== lastNoteId || state.incomingJSON !== state.currentJSON) {
        state.instance.commands.setContent(state.incoming, { emitUpdate: false });
        lastNoteId = state.noteId;
      }
    },
  );

  createEffect(
    () => ({
      instance: editor(),
      noteId: props.noteId,
      reveal: props.revealTarget,
    }),
    (state) => {
      if (!state.instance || !state.reveal) return;
      const key = `${state.noteId}:${state.reveal.key}`;
      if (key === lastRevealKey) return;
      const selection = locateMarkerInDocument(state.instance.state.doc, state.reveal.marker, state.reveal.occurrence);
      if (!selection) return;
      lastRevealKey = key;
      state.instance.chain().focus().setTextSelection(selection).scrollIntoView().run();
    },
  );

  createEffect(
    () => ({
      instance: editor(),
      request: props.focusRequest ?? 0,
    }),
    (state) => {
      if (!state.instance || !state.request || state.request === lastFocusRequest) return;
      lastFocusRequest = state.request;
      state.instance.commands.focus("start");
    },
  );

  const isActive = (name: string, attributes?: Record<string, unknown>) => {
    selectionVersion();
    return editor()?.isActive(name, attributes) ?? false;
  };
  const run = (command: (instance: Editor) => void) => {
    const instance = editor();
    if (instance) command(instance);
  };
  const keepSelection = (event: MouseEvent) => event.preventDefault();

  const inlineToolbarVisible = createMemo(() => {
    selectionVersion();
    const instance = editor();
    return editorFocused() && !!instance && !instance.state.selection.empty && !suggestOpen();
  });

  const inlineToolbarPosition = createMemo(() => {
    selectionVersion();
    viewportTick();
    const instance = editor();
    if (!instance) return { top: 0, left: 0 };
    const { from, to } = instance.state.selection;
    if (from === to) return { top: 0, left: 0 };
    try {
      const start = instance.view.coordsAtPos(from);
      const end = instance.view.coordsAtPos(Math.max(from, to - 1));
      const width = 448;
      const height = 42;
      const gap = 10;
      const left = Math.max(10, Math.min((start.left + end.right) / 2 - width / 2, window.innerWidth - width - 10));
      let top = Math.min(start.top, end.top) - height - gap;
      if (top < 10) top = Math.max(start.bottom, end.bottom) + gap;
      return { top, left };
    } catch {
      return { top: 0, left: 0 };
    }
  });

  return (
    <section class="rich-editor" aria-label="Editor de texto rico">
      <input ref={imageInput} class="visually-hidden-input" type="file" accept="image/png,image/jpeg,image/gif,image/webp" tabindex="-1" aria-hidden="true" onChange={(event) => {
        const input = event.currentTarget; const file = input.files?.[0];
        if (file) void uploadAndInsertImage(file);
        input.value = "";
      }} />
      <Show when={inlineToolbarVisible()}>
        <div
          class={pointerSelecting() ? "inline-toolbar selecting" : "inline-toolbar"}
          role="toolbar"
          aria-label="Formatação do texto selecionado"
          style={{ top: `${inlineToolbarPosition().top}px`, left: `${inlineToolbarPosition().left}px` }}
        >
          <button type="button" class={isActive("paragraph") ? "editor-tool active" : "editor-tool"} aria-label="Parágrafo" title="Parágrafo" aria-pressed={isActive("paragraph") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().setParagraph().run())}><Icon name="pilcrow" size={15} /></button>
          <span class="editor-tool-separator" />
          <button type="button" class={isActive("heading", { level: 1 }) ? "editor-tool active" : "editor-tool"} aria-label="Título 1" title="Título 1" aria-pressed={isActive("heading", { level: 1 }) ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleHeading({ level: 1 }).run())}>H1</button>
          <button type="button" class={isActive("heading", { level: 2 }) ? "editor-tool active" : "editor-tool"} aria-label="Título 2" title="Título 2" aria-pressed={isActive("heading", { level: 2 }) ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleHeading({ level: 2 }).run())}>H2</button>
          <span class="editor-tool-separator" />
          <button type="button" class={isActive("bold") ? "editor-tool editor-tool-bold active" : "editor-tool editor-tool-bold"} aria-label="Negrito" title="Negrito (Ctrl+B)" aria-pressed={isActive("bold") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBold().run())}>B</button>
          <button type="button" class={isActive("italic") ? "editor-tool editor-tool-italic active" : "editor-tool editor-tool-italic"} aria-label="Itálico" title="Itálico (Ctrl+I)" aria-pressed={isActive("italic") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleItalic().run())}>I</button>
          <button type="button" class={isActive("strike") ? "editor-tool editor-tool-strike active" : "editor-tool editor-tool-strike"} aria-label="Tachado" title="Tachado" aria-pressed={isActive("strike") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleStrike().run())}>S</button>
          <button type="button" class={isActive("code") ? "editor-tool active" : "editor-tool"} aria-label="Código em linha" title="Código em linha" aria-pressed={isActive("code") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCode().run())}><Icon name="code" size={15} /></button>
          <span class="editor-tool-separator" />
          <button type="button" class={isActive("bulletList") ? "editor-tool active" : "editor-tool"} aria-label="Lista com marcadores" title="Lista com marcadores" aria-pressed={isActive("bulletList") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBulletList().run())}><Icon name="list" size={15} /></button>
          <button type="button" class={isActive("orderedList") ? "editor-tool active" : "editor-tool"} aria-label="Lista numerada" title="Lista numerada" aria-pressed={isActive("orderedList") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleOrderedList().run())}><Icon name="list-ordered" size={15} /></button>
          <button type="button" class={isActive("blockquote") ? "editor-tool active" : "editor-tool"} aria-label="Citação" title="Citação" aria-pressed={isActive("blockquote") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBlockquote().run())}><Icon name="quote" size={15} /></button>
          <button type="button" class={isActive("codeBlock") ? "editor-tool active" : "editor-tool"} aria-label="Bloco de código" title="Bloco de código" aria-pressed={isActive("codeBlock") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCodeBlock().run())}><Icon name="braces" size={15} /></button>
          <span class="editor-tool-separator" />
          <button type="button" class="editor-tool" title="Inserir link interno no texto selecionado" aria-label="Inserir link interno"
            onMouseDown={keepSelection} onClick={insertInternalLink}><Icon name="link" size={15} /></button>
          <button type="button" class="editor-tool" title="Remover link interno" aria-label="Remover link interno"
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().unsetMark("internalLink").run())}><Icon name="unlink" size={15} /></button>
        </div>
      </Show>
      <div
        class="rich-editor-surface"
        ref={editorElement}
        onPointerDown={(event) => {
          if (event.button === 0) setPointerSelecting(true);
        }}
      />
      <Show when={youtubeDialog()}>
        <YouTubeVideoDialog
          onClose={() => setYouTubeDialog(false)}
          onInsert={insertYouTubeVideo}
        />
      </Show>
      <Show when={formulaDialog()}>{pending =>
        <MathFormulaDialog
          mode={pending().mode}
          initialLatex={pending().latex}
          onClose={() => setFormulaDialog(null)}
          onConfirm={confirmMathFormula}
        />
      }</Show>
      <Show when={suggestOpen()}>
        <div
          ref={suggestionElement}
          class="suggestion-popup"
          role="listbox"
          aria-label="Comandos e sugestões de notas"
          style={{ top: `${suggestPosition().top}px`, left: `${suggestPosition().left}px` }}
        >
          <div class="suggestion-header">
            <span>{suggestMode() === "slash" ? "Comandos" : "Link para nota"}</span>
            <span class="suggestion-query">{suggestMode() === "slash" ? "/" + suggestQuery() : "[[" + suggestQuery()}</span>
          </div>
          <Show when={suggestMode() === "slash"} fallback={
            <Show when={!suggestLoading()} fallback={<div class="suggestion-empty">Buscando notas…</div>}>
              <Show when={suggestItems().length > 0 || canCreateSuggestion()} fallback={<div class="suggestion-empty">Nenhuma nota encontrada</div>}>
                <ul class="suggestion-list">
                  <For each={suggestItems()}>
                    {(item, index) => (
                      <li role="option" aria-selected={suggestIndex() === index() ? "true" : "false"}>
                        <button type="button" class={suggestIndex() === index() ? "suggestion-item active" : "suggestion-item"}
                          onMouseDown={keepSelection} onMouseEnter={() => setSuggestIndex(index())} onClick={() => chooseSuggestion(item)}>
                          <Icon name={item.type === "code" ? "code" : "file-text"} size={14} />
                          <span class="suggestion-title">{item.title}</span>
                          <Show when={item.type === "code"}><span class="suggestion-kind">código</span></Show>
                        </button>
                      </li>
                    )}
                  </For>
                  <Show when={canCreateSuggestion()}>
                    <li role="option" aria-selected={suggestIndex() === suggestItems().length ? "true" : "false"}>
                      <button
                        type="button"
                        class={suggestIndex() === suggestItems().length ? "suggestion-item active" : "suggestion-item"}
                        disabled={suggestCreating()}
                        onMouseDown={keepSelection}
                        onMouseEnter={() => setSuggestIndex(suggestItems().length)}
                        onClick={() => void createSuggestionFromQuery()}
                      >
                        <Icon name="plus" size={14} />
                        <span class="suggestion-title">{suggestCreating() ? "Criando nota…" : `Criar nota “${suggestQuery().trim()}”`}</span>
                        <span class="suggestion-kind">nova</span>
                      </button>
                    </li>
                  </Show>
                </ul>
              </Show>
            </Show>
          }>
            <Show when={slashCommands().length > 0} fallback={<div class="suggestion-empty">Nenhum comando encontrado</div>}>
              <ul class="suggestion-list">
                <For each={slashCommands()}>
                  {(command, index) => (
                    <li role="option" aria-selected={suggestIndex() === index() ? "true" : "false"}>
                      <button type="button" class={suggestIndex() === index() ? "suggestion-item active" : "suggestion-item"}
                        onMouseDown={keepSelection}
                        onMouseEnter={() => setSuggestIndex(index())}
                        onClick={() => { setSuggestIndex(index()); chooseSlashCommand(); }}>
                        <span class="suggestion-icon">
                          {command.icon ? <Icon name={command.icon} size={15} /> : command.glyph}
                        </span>
                        <span class="suggestion-title">{command.title}<small>{command.description}</small></span>
                        <span class="suggestion-kind">{command.kind}</span>
                      </button>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </Show>
          <div class="suggestion-footer">↑↓ navegar · Enter inserir · Esc fechar</div>
        </div>
      </Show>
    </section>
  );
}
