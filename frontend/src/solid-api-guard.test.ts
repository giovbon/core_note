import { describe, expect, it } from "vitest";
import * as ts from "typescript";

// Carrega o texto-fonte de todos os arquivos TypeScript do frontend via Vite,
// sem precisar de APIs do Node (o tsconfig do projeto não inclui @types/node).
const sources = import.meta.glob("./**/*.{ts,tsx}", {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

function scriptKind(fileName: string): ts.ScriptKind {
  return fileName.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS;
}

function findInvalidEffectCalls(source: string, fileName: string): string[] {
  const sourceFile = ts.createSourceFile(fileName, source, ts.ScriptTarget.Latest, true, scriptKind(fileName));
  const violations: string[] = [];

  function visit(node: ts.Node) {
    if (
      ts.isCallExpression(node) &&
      ts.isIdentifier(node.expression) &&
      (node.expression.text === "createEffect" || node.expression.text === "createRenderEffect") &&
      node.arguments.length < 2
    ) {
      const { line, character } = sourceFile.getLineAndCharacterOfPosition(node.getStart(sourceFile));
      violations.push(`${fileName}:${line + 1}:${character + 1}`);
    }
    ts.forEachChild(node, visit);
  }

  visit(sourceFile);
  return violations;
}

describe("guarda da API reativa do Solid 2", () => {
  it("exige compute e efeito separados em createEffect/createRenderEffect", () => {
    const violations = Object.entries(sources)
      .filter(([path]) => !path.endsWith(".test.ts") && !path.endsWith(".test.tsx") && !path.endsWith(".d.ts"))
      .flatMap(([path, source]) => findInvalidEffectCalls(source, path));

    expect(
      violations,
      "Solid 2 exige dois argumentos: createEffect(() => fonte(), (valor) => { ... }). " +
        "Chamadas com apenas um argumento derrubam o sistema reativo e impedem as notas de abrir. " +
        `Corrija em: ${violations.join(", ")}`,
    ).toEqual([]);
  });
});
