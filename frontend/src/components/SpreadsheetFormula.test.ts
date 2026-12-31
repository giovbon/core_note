import { describe, expect, it } from "vitest";
import { evaluateFormula } from "./SpreadsheetFormula";

const sheet = {
  columns: ["A", "B", "C"].map((title, index) => ({ title, field: "c" + index })),
  rows: [
    { c0: "10", c1: "2" },
    { c0: "20", c1: "3" },
    { c0: "30", c1: "=A1+B2" },
    { c0: "", c1: "=SUM(A1:A3)" },
  ],
};

describe("SpreadsheetFormula", () => {
  it("calcula operacoes e referencias de celulas", () => {
    expect(evaluateFormula(sheet, "=A1+B2*3", 2, 2)).toBe("19");
    expect(evaluateFormula(sheet, "=(A1+B1)/2", 2, 2)).toBe("6");
  });

  it("calcula funcoes sobre intervalos", () => {
    expect(evaluateFormula(sheet, "=SUM(A1:A3)", 3, 2)).toBe("60");
    expect(evaluateFormula(sheet, "=AVERAGE(A1:A3)", 3, 2)).toBe("20");
    expect(evaluateFormula(sheet, "=MIN(A1:A3)", 3, 2)).toBe("10");
    expect(evaluateFormula(sheet, "=MAX(A1:A3)", 3, 2)).toBe("30");
    expect(evaluateFormula(sheet, "=COUNT(A1:A4)", 3, 2)).toBe("3");
    expect(evaluateFormula(sheet, "=average(a1:a4)", 3, 2)).toBe("20");
  });

  it("recalcula dependencias e informa erros", () => {
    expect(evaluateFormula(sheet, "=B3+1", 3, 2)).toBe("14");
    expect(evaluateFormula(sheet, "=1/0", 3, 2)).toBe("#DIV/0!");
    expect(evaluateFormula(sheet, "=UNKNOWN(A1)", 3, 2)).toBe("#NAME?");
  });

  it("detecta referencias circulares", () => {
    const circular = { ...sheet, rows: [{ c0: "=B1", c1: "=A1" }] };
    expect(evaluateFormula(circular, "=A1", 0, 1)).toBe("#CYCLE!");
  });
});
