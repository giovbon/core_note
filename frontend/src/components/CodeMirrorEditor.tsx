import { createEffect, createSignal, onSettled, For } from "solid-js";
import { basicSetup } from "codemirror";
import { css } from "@codemirror/lang-css";
import { go } from "@codemirror/lang-go";
import { html } from "@codemirror/lang-html";
import { javascript } from "@codemirror/lang-javascript";
import { json } from "@codemirror/lang-json";
import { markdown } from "@codemirror/lang-markdown";
import { python } from "@codemirror/lang-python";
import { sql } from "@codemirror/lang-sql";
import { yaml } from "@codemirror/lang-yaml";
import { Annotation, Compartment, type Extension } from "@codemirror/state";

const externalValueChange = Annotation.define<boolean>();
import { EditorView } from "@codemirror/view";
import { selectionKeymap } from "./CodeMirrorSelection";
import { findMarkerOccurrence, type TaskRevealTarget } from "../taskMarkers";
import { api, type CodeLanguage } from "../api";

interface Props {
  noteId: string;
  title: string;
  value: string;
  onChange: (value: string) => void;
  codeLanguage?: CodeLanguage | null;
  onError?: (message: string) => void;
  revealTarget?: TaskRevealTarget | null;
}

const languageOptions: Array<{ value: CodeLanguage; label: string }> = [
  { value: "plain", label: "Texto simples" },
  { value: "markdown", label: "Markdown" },
  { value: "javascript", label: "JavaScript" },
  { value: "typescript", label: "TypeScript" },
  { value: "python", label: "Python" },
  { value: "go", label: "Go" },
  { value: "json", label: "JSON" },
  { value: "html", label: "HTML" },
  { value: "css", label: "CSS" },
  { value: "sql", label: "SQL" },
  { value: "yaml", label: "YAML" },
];

function detectLanguage(title: string): CodeLanguage {
  const extension = title.trim().toLowerCase().split(".").pop() ?? "";
  switch (extension) {
    case "md":
    case "markdown":
    case "mdown":
    case "mkd":
    case "mkdn":
      return "markdown";
    case "js":
    case "jsx":
    case "mjs":
    case "cjs":
      return "javascript";
    case "ts":
    case "tsx":
      return "typescript";
    case "py":
    case "pyw":
      return "python";
    case "go":
      return "go";
    case "json":
    case "jsonc":
      return "json";
    case "html":
    case "htm":
    case "xml":
      return "html";
    case "css":
      return "css";
    case "sql":
      return "sql";
    case "yaml":
    case "yml":
      return "yaml";
    default:
      return "plain";
  }
}

function resolveLanguage(savedLanguage: CodeLanguage | null | undefined, title: string): CodeLanguage {
  return savedLanguage && languageOptions.some((option) => option.value === savedLanguage)
    ? savedLanguage
    : detectLanguage(title);
}

function languageExtension(language: CodeLanguage): Extension {
  switch (language) {
    case "javascript":
      return javascript({ jsx: true });
    case "typescript":
      return javascript({ jsx: true, typescript: true });
    case "python":
      return python();
    case "go":
      return go();
    case "json":
      return json();
    case "html":
      return html();
    case "css":
      return css();
    case "sql":
      return sql();
    case "yaml":
      return yaml();
    case "markdown":
      return markdown({
        codeLanguages: (info) => {
          const language = info.trim().toLowerCase().split(/\s+/)[0];
          switch (language) {
            case "js":
            case "jsx":
            case "javascript":
            case "mjs":
            case "cjs":
              return javascript({ jsx: true }).language;
            case "ts":
            case "tsx":
            case "typescript":
              return javascript({ jsx: true, typescript: true }).language;
            case "py":
            case "python":
              return python().language;
            case "go":
              return go().language;
            case "json":
            case "jsonc":
              return json().language;
            case "html":
            case "xml":
              return html().language;
            case "css":
              return css().language;
            case "sql":
              return sql().language;
            case "yaml":
            case "yml":
              return yaml().language;
            default:
              return null;
          }
        },
      });
    case "plain":
      return [];
  }
}

const editorTheme = EditorView.theme({
  "&": {
    height: "100%",
    backgroundColor: "#11161d",
    color: "#cbd5df",
    fontSize: "13px",
  },
  ".cm-scroller": {
    overflow: "auto",
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
    lineHeight: "1.7",
  },
  ".cm-content": {
    padding: "16px 0",
    caretColor: "#a7d3bf",
  },
  ".cm-line": {
    padding: "0 16px",
  },
  ".cm-gutters": {
    backgroundColor: "#151b23",
    color: "#687586",
    border: "none",
    borderRight: "1px solid #29313c",
  },
  ".cm-activeLine": {
    // A camada de seleção fica atrás do conteúdo; fundo opaco esconde o destaque.
    backgroundColor: "rgba(27, 36, 46, 0.35)",
  },
  ".cm-activeLineGutter": {
    backgroundColor: "#202a35",
    color: "#c0cbd7",
  },
  "&.cm-focused .cm-cursor": {
    borderLeftColor: "#a7d3bf",
  },
  "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground": {
    backgroundColor: "rgba(126, 177, 226, 0.38)",
  },
  ".cm-selectionBackground": {
    backgroundColor: "rgba(126, 177, 226, 0.24)",
  },
  ".cm-tooltip": {
    backgroundColor: "#202832",
    border: "1px solid #3a4654",
    color: "#dbe3eb",
  },
  ".cm-tooltip-autocomplete ul li[aria-selected]": {
    backgroundColor: "#35443f",
  },
}, { dark: true });

export default function CodeMirrorEditor(props: Props) {
  let hostElement: HTMLDivElement | undefined;
  let lastNoteId: string | undefined;
  let lastRevealKey = "";
  const languageSlot = new Compartment();
  const [view, setView] = createSignal<EditorView | null>(null);
  const [language, setLanguage] = createSignal<CodeLanguage>(resolveLanguage(props.codeLanguage, props.title));
  const [languageSaving, setLanguageSaving] = createSignal(false);
  let languageSaveRevision = 0;

  onSettled(() => {
    if (!hostElement) return;

    const initialLanguage = resolveLanguage(props.codeLanguage, props.title);
    setLanguage(initialLanguage);
    const instance = new EditorView({
      parent: hostElement,
      doc: props.value,
      extensions: [
        basicSetup,
        selectionKeymap,
        editorTheme,
        languageSlot.of(languageExtension(initialLanguage)),
        EditorView.updateListener.of((update) => {
          if (update.docChanged && !update.transactions.some((transaction) => transaction.annotation(externalValueChange))) {
            props.onChange(update.state.doc.toString());
          }
        }),
        EditorView.contentAttributes.of({
          "aria-label": "Código da nota",
          spellcheck: "false",
        }),
      ],
    });

    setView(instance);
    return () => {
      instance.destroy();
      setView(null);
    };
  });

  createEffect(
    () => {
      const currentView = view();
      const noteId = props.noteId;
      const title = props.title;
      const codeLanguage = props.codeLanguage;
      const value = props.value;
      return { currentView, noteId, title, codeLanguage, value };
    },
    (state) => {
      if (!state.currentView) return;

      if (state.noteId !== lastNoteId) {
        lastNoteId = state.noteId;
        languageSaveRevision += 1;
        setLanguageSaving(false);
        const detected = resolveLanguage(state.codeLanguage, state.title);
        setLanguage(detected);
        state.currentView.dispatch({
          effects: languageSlot.reconfigure(languageExtension(detected)),
        });
      }

      const currentValue = state.currentView.state.doc.toString();
      if (currentValue !== state.value) {
        state.currentView.dispatch({
          changes: {
            from: 0,
            to: state.currentView.state.doc.length,
            insert: state.value,
          },
          annotations: externalValueChange.of(true),
        });
      }
    },
  );

  createEffect(
    () => {
      const currentView = view();
      const noteId = props.noteId;
      const reveal = props.revealTarget;
      return { currentView, noteId, reveal };
    },
    (state) => {
      if (!state.currentView || !state.reveal) return;
      const key = `${state.noteId}:${state.reveal.key}`;
      if (key === lastRevealKey) return;
      const match = findMarkerOccurrence(state.currentView.state.doc.toString(), state.reveal.marker, state.reveal.occurrence);
      if (!match) return;
      lastRevealKey = key;
      state.currentView.dispatch({
        selection: { anchor: match.start, head: match.end },
        effects: EditorView.scrollIntoView(match.start, { y: "center" }),
      });
      state.currentView.focus();
    },
  );

  async function changeLanguage(nextLanguage: CodeLanguage) {
    if (nextLanguage === language()) return;
    const previousLanguage = language();
    const noteId = props.noteId;
    const revision = ++languageSaveRevision;
    setLanguage(nextLanguage);
    setLanguageSaving(true);
    view()?.dispatch({ effects: languageSlot.reconfigure(languageExtension(nextLanguage)) });

    try {
      await api.setCodeLanguage(noteId, nextLanguage);
    } catch (error) {
      if (revision === languageSaveRevision && props.noteId === noteId) {
        setLanguage(previousLanguage);
        view()?.dispatch({ effects: languageSlot.reconfigure(languageExtension(previousLanguage)) });
        props.onError?.(error instanceof Error ? error.message : "Não foi possível salvar a linguagem da nota");
      }
    } finally {
      if (revision === languageSaveRevision) setLanguageSaving(false);
    }
  }

  return (
    <section class="code-editor" aria-label="Editor de código">
      <div class="code-editor-toolbar">
        <label class="code-language-control">
          <span>Linguagem</span>
          <select
            class="ds-input"
            aria-label="Linguagem do código"
            value={language()}
            disabled={languageSaving()}
            onChange={(event) => void changeLanguage(event.currentTarget.value as CodeLanguage)}
          >
            <For each={languageOptions}>
              {(option) => <option value={option.value}>{option.label}</option>}
            </For>
          </select>
        </label>
        <span class="code-editor-note">CodeMirror 6 · conteúdo salvo como texto simples</span>
      </div>
      <div class="code-editor-surface" ref={hostElement} />
    </section>
  );
}
