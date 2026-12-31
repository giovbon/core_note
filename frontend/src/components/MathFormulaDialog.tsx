import "./MathFormulaDialog.css";
import { createMemo, createSignal } from "solid-js";
import katex from "katex";
import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";

export type MathFormulaMode = "inline" | "block";

export default function MathFormulaDialog(props: {
  mode: MathFormulaMode;
  initialLatex?: string;
  onClose: () => void;
  onConfirm: (latex: string) => void;
}) {
  const [latex, setLatex] = createSignal(props.initialLatex || "\\frac{a}{b}");
  let sourceInput: HTMLTextAreaElement | undefined;
  const normalized = createMemo(() => latex().trim());
  const currentLatex = () => {
    const field = sourceInput ?? document.getElementById("math-formula-source") as HTMLTextAreaElement | null;
    return (field?.value ?? latex()).trim();
  };
  function confirm(dialog: { close: () => void }) {
    const value = currentLatex();
    if (!value) return;
    setLatex(value);
    props.onConfirm(value);
    dialog.close();
  }
  const preview = createMemo(() => {
    const value = normalized();
    if (!value) return "";
    return katex.renderToString(value, {
      displayMode: props.mode === "block",
      throwOnError: false,
      strict: "warn",
      trust: false,
    });
  });
  const syntaxError = createMemo(() => {
    const value = normalized();
    if (!value) return false;
    try {
      katex.renderToString(value, { displayMode: props.mode === "block", throwOnError: true, trust: false });
      return false;
    } catch {
      return true;
    }
  });

  return (
    <Dialog
      class="math-formula-dialog"
      labelledBy="math-formula-title"
      onClose={props.onClose}
      render={(dialog) => (
        <form class="math-formula-panel" onSubmit={(event) => {
          event.preventDefault();
          confirm(dialog);
        }}>
          <header class="math-formula-header">
            <div class="math-formula-symbol" aria-hidden="true">∑</div>
            <div class="math-formula-heading">
              <h2 id="math-formula-title" class="ds-dialog-title">
                {props.mode === "inline" ? "Fórmula em linha" : "Equação em bloco"}
              </h2>
              <p class="ds-dialog-subtitle">Escreva a expressão usando LaTeX. A prévia mostra como ela ficará na nota.</p>
            </div>
            <IconButton label="Fechar" onClick={() => dialog.close()}>
              <Icon name="x" size={18} />
            </IconButton>
          </header>

          <label class="math-formula-label" for="math-formula-source">Expressão LaTeX</label>
          <textarea
            id="math-formula-source"
            class="math-formula-source"
            ref={(element) => { sourceInput = element; }}
            value={latex()}
            onInput={(event) => setLatex(event.currentTarget.value)}
            spellcheck={false}
            autocapitalize="off"
            autocomplete="off"
            autocorrect="off"
            rows={props.mode === "inline" ? 3 : 5}
            autofocus
          />

          <div class="math-formula-preview">
            <div class="math-formula-preview-heading">Prévia</div>
            <ShowPreview html={preview()} empty={!normalized()} />
          </div>
          <p class={syntaxError() ? "math-formula-hint math-formula-hint-error" : "math-formula-hint"}>
            {syntaxError() ? "A expressão contém um comando que o KaTeX não reconhece. Revise a sintaxe antes de inserir." : "Dica: use \\frac{a}{b}, \\sqrt{x}, expoentes com ^ e índices com _."}
          </p>

          <footer class="math-formula-actions">
            <Button variant="ghost" onClick={() => dialog.close()}>Cancelar</Button>
            <Button variant="primary" type="button" disabled={!normalized()} onClick={() => confirm(dialog)}>Inserir fórmula</Button>
          </footer>
        </form>
      )}
    />
  );
}

function ShowPreview(props: { html: string; empty: boolean }) {
  return (
    <div class="math-formula-preview-content">
      {props.empty
        ? <span class="math-formula-placeholder">Digite uma expressão para visualizar a fórmula.</span>
        : <div class="math-formula-render" innerHTML={props.html} />}
    </div>
  );
}
