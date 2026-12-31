export type FormulaSheet = {
  columns: Array<{ field: string; title: string }>;
  rows: Array<Record<string, unknown>>;
};

type Value = number | number[];
type Token = { type: "number" | "ref" | "name" | "operator" | "eof"; value: string };

class FormulaError extends Error {
  constructor(readonly code: string) { super(code); }
}

function tokenize(source: string): Token[] {
  const tokens: Token[] = [];
  let i = 0;
  while (i < source.length) {
    const rest = source.slice(i);
    const whitespace = rest.match(/^\s+/);
    if (whitespace) { i += whitespace[0].length; continue; }
    const match = rest.match(/^(?:\$?[A-Z]+\$?\d+|\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|[A-Z_][A-Z0-9_]*|[()+\-*/^,:])/i);
    if (!match) throw new FormulaError("#ERROR!");
    const value = match[0].toUpperCase();
    const type: Token["type"] = /^\$?[A-Z]+\$?\d+$/.test(value) ? "ref"
      : /^\d/.test(value) ? "number"
      : /^[A-Z_]/.test(value) ? "name" : "operator";
    tokens.push({ type, value });
    i += value.length;
  }
  tokens.push({ type: "eof", value: "" });
  return tokens;
}

function columnIndex(label: string): number {
  let result = 0;
  for (const char of label) result = result * 26 + char.charCodeAt(0) - 64;
  return result - 1;
}

function reference(value: string): { row: number; column: number } {
  const match = value.replace(/\$/g, "").match(/^([A-Z]+)(\d+)$/);
  if (!match) throw new FormulaError("#REF!");
  return { column: columnIndex(match[1]), row: Number(match[2]) - 1 };
}

export function evaluateFormula(sheet: FormulaSheet, formula: string, rowIndex: number, columnIndexValue: number): string {
  const active = new Set<string>();
  const calculateCell = (source: string, row: number, column: number): number => {
    const key = row + ":" + column;
    if (active.has(key)) throw new FormulaError("#CYCLE!");
    active.add(key);
    try { return calculate(source, row, column); }
    finally { active.delete(key); }
  };
  const resolveCell = (row: number, column: number): number => {
    if (row < 0 || column < 0 || row >= sheet.rows.length || column >= sheet.columns.length) return 0;
    const raw = String(sheet.rows[row]?.[sheet.columns[column].field] ?? "").trim();
    if (!raw) return 0;
    if (raw.startsWith("=")) return calculateCell(raw, row, column);
    const number = Number(raw.replace(",", "."));
    return Number.isFinite(number) ? number : 0;
  };
  const scalar = (value: Value): number => {
    if (Array.isArray(value)) throw new FormulaError("#VALUE!");
    return value;
  };
  const calculate = (source: string, _row: number, _column: number): number => {
    const tokens = tokenize(source.startsWith("=") ? source.slice(1) : source);
    let position = 0;
    const peek = () => tokens[position];
    const take = () => tokens[position++];

    const parseExpression = (): Value => {
      const parsePrimary = (): Value => {
        const token = take();
        if (token.type === "number") return Number(token.value);
        if (token.value === "+" || token.value === "-") {
          const value = scalar(parsePrimary());
          return token.value === "-" ? -value : value;
        }
        if (token.value === "(") {
          const value = parseExpression();
          if (take().value !== ")") throw new FormulaError("#ERROR!");
          return value;
        }
        if (token.type === "ref") {
          const start = reference(token.value);
          if (peek().value === ":") {
            take();
            const endToken = take();
            if (endToken.type !== "ref") throw new FormulaError("#REF!");
            const end = reference(endToken.value);
            const values: number[] = [];
            for (let row = Math.min(start.row, end.row); row <= Math.max(start.row, end.row); row++) {
              for (let column = Math.min(start.column, end.column); column <= Math.max(start.column, end.column); column++) {
                const raw = String(sheet.rows[row]?.[sheet.columns[column].field] ?? "").trim();
              if (!raw) continue;
              if (!raw.startsWith("=") && !Number.isFinite(Number(raw.replace(",", ".")))) continue;
              values.push(resolveCell(row, column));
              }
            }
            return values;
          }
          return resolveCell(start.row, start.column);
        }
        if (token.type === "name") {
          if (take().value !== "(") throw new FormulaError("#NAME?");
          const args: Value[] = [];
          if (peek().value !== ")") {
            do {
              args.push(parseExpression());
              if (peek().value !== ",") break;
              take();
            } while (true);
          }
          if (take().value !== ")") throw new FormulaError("#ERROR!");
          const values = args.flatMap(arg => Array.isArray(arg) ? arg : [arg]);
          switch (token.value) {
            case "SUM": return values.reduce((sum, value) => sum + value, 0);
            case "AVERAGE":
              if (!values.length) throw new FormulaError("#DIV/0!");
              return values.reduce((sum, value) => sum + value, 0) / values.length;
            case "MIN": return values.length ? Math.min(...values) : 0;
            case "MAX": return values.length ? Math.max(...values) : 0;
            case "COUNT": return values.length;
            default: throw new FormulaError("#NAME?");
          }
        }
        throw new FormulaError("#ERROR!");
      };
      const parsePower = (): Value => {
        const left = parsePrimary();
        if (peek().value === "^") { take(); return Math.pow(scalar(left), scalar(parsePower())); }
        return left;
      };
      const parseTerm = (): Value => {
        let left = parsePower();
        while (peek().value === "*" || peek().value === "/") {
          const op = take().value;
          const right = scalar(parsePower());
          if (op === "/" && right === 0) throw new FormulaError("#DIV/0!");
          left = op === "*" ? scalar(left) * right : scalar(left) / right;
        }
        return left;
      };
      let left = parseTerm();
      while (peek().value === "+" || peek().value === "-") {
        const op = take().value;
        const right = scalar(parseTerm());
        left = op === "+" ? scalar(left) + right : scalar(left) - right;
      }
      return left;
    };

    const result = scalar(parseExpression());
    if (peek().type !== "eof") throw new FormulaError("#ERROR!");
    if (!Number.isFinite(result)) throw new FormulaError("#ERROR!");
    return result;
  };

  try {
    const result = calculateCell(formula, rowIndex, columnIndexValue);
    return Number.isInteger(result) ? String(result) : String(Number(result.toFixed(8)));
  } catch (error) {
    return error instanceof FormulaError ? error.code : "#ERROR!";
  }
}
