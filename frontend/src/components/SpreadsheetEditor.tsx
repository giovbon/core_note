import { onSettled, onCleanup, createSignal } from "solid-js";
import type { TabulatorFull as Tabulator } from "tabulator-tables";
import { evaluateFormula } from "./SpreadsheetFormula";

type Column = { field: string; title: string };
type Sheet = { version: 1; columns: Column[]; rows: Record<string, string>[] };
const initial = (): Sheet => ({
  version: 1,
  columns: ["A", "B", "C"].map((title, i) => ({ title, field: "c" + i })),
  rows: Array.from({ length: 5 }, () => ({})),
});

function parse(value: string): Sheet {
  try {
    const s = JSON.parse(value);
    if (s.version === 1 && Array.isArray(s.columns) && Array.isArray(s.rows)
      && s.columns.every((c: Column) => typeof c.field === "string" && typeof c.title === "string")
      && s.rows.every((r: unknown) => r !== null && typeof r === "object" && !Array.isArray(r))) return s;
  } catch { /* New, empty sheet. */ }
  return initial();
}

export default function SpreadsheetEditor(props: { value: string; onChange: (value: string) => void }) {
  let host!: HTMLDivElement;
  let table: Tabulator | undefined;
  let sheet = parse(props.value);
  let disposed = false;
  const [helpOpen, setHelpOpen] = createSignal(false);

  function save() {
    if (!table || disposed) return;
    sheet.rows = table.getData() as Record<string, string>[];
    props.onChange(JSON.stringify(sheet));
    (table as unknown as { redraw: (force?: boolean) => void }).redraw(true);
  }

  function definitions() {
    return sheet.columns.map((column, columnIndex) => ({
      title: column.title, field: column.field, editor: "input", headerSort: false,
      formatter: (cell: { getValue: () => unknown; getRow: () => { getPosition: (active?: boolean) => number } }) => {
        const raw = String(cell.getValue() ?? "");
        if (!raw.startsWith("=")) return raw;
        return evaluateFormula(sheet, raw, Math.max(0, cell.getRow().getPosition(true)), columnIndex);
      },
      minWidth: 100, width: 160, resizable: true,
      headerContextMenu: [
        { label: "Renomear coluna", action: () => {
          const name = window.prompt("Nome da coluna", column.title)?.trim();
          if (!name || !table) return;
          column.title = name;
          table.updateColumnDefinition(column.field, { title: name });
          save();
        } },
        { label: "Excluir coluna", action: () => {
          if (!table || sheet.columns.length <= 1 || !window.confirm("Excluir esta coluna e seus dados?")) return;
          sheet.rows = table.getData() as Record<string, string>[];
          sheet.columns = sheet.columns.filter(c => c.field !== column.field);
          sheet.rows.forEach(row => delete row[column.field]);
          table.setColumns(definitions());
          table.replaceData(sheet.rows);
          save();
        } },
      ],
    }));
  }

  onSettled(() => {
    void initialize();
  });
  async function initialize() {
    try {
      const [module] = await Promise.all([
        import("tabulator-tables"),
        import("tabulator-tables/dist/css/tabulator_midnight.min.css"),
      ]);
      await import("./SpreadsheetEditor.css");
      if (disposed) return;
      table = new module.TabulatorFull(host, {
      data: sheet.rows, columns: definitions(), layout: "fitDataFill",
      height: "100%", placeholder: "Adicione uma linha",
      rowHeader: { formatter: "rownum", width: 45, headerSort: false, frozen: true },
      rowContextMenu: [{ label: "Excluir linha", action: (_event: unknown, row: { delete: () => void }) => {
        if (window.confirm("Excluir esta linha?")) row.delete();
      } }],
    });
    table.on("cellEdited", save);
    table.on("rowAdded", save);
    table.on("rowDeleted", save);
    } catch (error) {
      console.error("Falha ao carregar planilha", error);
      if (!disposed && host) host.textContent = "Não foi possível carregar a planilha. Recarregue a página."; 
    }
  }
  onCleanup(() => { disposed = true; table?.destroy(); });

  function addRow() { if (table) void table.addRow({}); }
  function addColumn() {
    if (!table) return;
    const title = window.prompt("Nome da nova coluna", "Nova coluna")?.trim();
    if (!title) return;
    sheet.columns.push({ field: "c_" + Date.now().toString(36) + "_" + Math.random().toString(36).slice(2), title });
    table.setColumns(definitions());
    save();
  }

  return <section class="spreadsheet-editor">
    <div class="spreadsheet-toolbar">
      <button class="button" type="button" onClick={addRow}>+ Linha</button>
      <button class="button" type="button" onClick={addColumn}>+ Coluna</button>
      <div class="spreadsheet-help-wrap">
        <button
          class="button button-ghost button-sm spreadsheet-help-trigger"
          type="button"
          aria-label="Dicas da planilha"
          aria-expanded={helpOpen() ? "true" : "false"}
          aria-controls="spreadsheet-help-panel"
          onClick={() => { setHelpOpen(!helpOpen()); }}
        >
          <span class="spreadsheet-help-icon" aria-hidden="true">?</span>
          <span>Dicas</span>
        </button>
        {helpOpen() && (
          <aside class="spreadsheet-help-popover" id="spreadsheet-help-panel" aria-label="Dicas da planilha">
            <div class="spreadsheet-help-header">
              <div>
                <div class="spreadsheet-help-heading">Ajuda da planilha</div>
                <p>Digite uma fórmula diretamente em uma célula. Toda fórmula começa com <code>=</code>.</p>
              </div>
              <button class="icon-button spreadsheet-help-close" type="button" aria-label="Fechar dicas" onClick={() => setHelpOpen(false)}>×</button>
            </div>
            <div class="spreadsheet-help-section">
              <span class="spreadsheet-help-label">Funções disponíveis</span>
              <div class="spreadsheet-formula-list">
                <div><code>=SUM(A1:A5)</code><span>Soma os valores</span></div>
                <div><code>=AVERAGE(A1:A5)</code><span>Calcula a média</span></div>
                <div><code>=MIN(A1:A5)</code><span>Retorna o menor valor</span></div>
                <div><code>=MAX(A1:A5)</code><span>Retorna o maior valor</span></div>
                <div><code>=COUNT(A1:A5)</code><span>Conta as células numéricas</span></div>
              </div>
            </div>
            <div class="spreadsheet-help-section">
              <span class="spreadsheet-help-label">Operadores</span>
              <p><code>+</code> soma · <code>-</code> subtração · <code>*</code> multiplicação · <code>/</code> divisão · <code>^</code> potência · <code>()</code> agrupamento</p>
            </div>
            <div class="spreadsheet-help-section">
              <span class="spreadsheet-help-label">Referências</span>
              <p>Use <code>A1</code> para uma célula ou <code>A1:A5</code> para um intervalo. Exemplo: <code>=A1+B2*3</code>.</p>
            </div>
            <div class="spreadsheet-help-foot">Clique com o botão direito no cabeçalho para renomear ou excluir colunas. Na linha, para excluí-la.</div>
          </aside>
        )}
      </div>
    </div>
    <div class="spreadsheet-grid" ref={host} />
  </section>;
}
