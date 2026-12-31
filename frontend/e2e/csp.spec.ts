import { expect, test, type Page } from "@playwright/test";
import {
  createRootNote,
  login,
  renameCurrentNote,
  uniqueTitle,
  waitForAttachmentUpload,
} from "./support/ui";

type CspViolation = {
  directive: string;
  effectiveDirective: string;
  blockedURI: string;
  sourceFile: string;
  lineNumber: number;
  columnNumber: number;
};

async function watchCsp(page: Page) {
  await page.addInitScript(() => {
    (window as unknown as { __cspViolations: unknown[] }).__cspViolations = [];
    document.addEventListener("securitypolicyviolation", (event) => {
      (window as unknown as { __cspViolations: unknown[] }).__cspViolations.push({
        directive: event.violatedDirective,
        effectiveDirective: event.effectiveDirective,
        blockedURI: event.blockedURI,
        sourceFile: event.sourceFile,
        lineNumber: event.lineNumber,
        columnNumber: event.columnNumber,
      });
    });
  });
  const consoleErrors: string[] = [];
  page.on("console", (message) => {
    if (message.type() !== "error") return;
    // Chromium deprecates window "unload"; Excalidraw 0.18 still registers it.
    if (message.text() === "Permissions policy violation: unload is not allowed in this document.") return;
    consoleErrors.push(message.text());
  });
  page.on("pageerror", (error) => consoleErrors.push(`pageerror: ${error.message}`));
  return {
    async expectClean() {
      const violations = await page.evaluate(
        () => (window as unknown as { __cspViolations: CspViolation[] }).__cspViolations,
      );
      expect(violations, `violações de CSP: ${JSON.stringify(violations)}`).toEqual([]);
      expect(consoleErrors, `erros de console: ${JSON.stringify(consoleErrors)}`).toEqual([]);
    },
  };
}

test("editores de desenho, planilha e mapa mental funcionam sem violações de CSP", async ({ page }) => {
  const csp = await watchCsp(page);
  await login(page);

  const cases = [
    { label: "Desenho", selector: ".excalidraw" },
    { label: "Planilha", selector: ".spreadsheet-grid[role=grid]" },
    { label: "Mapa mental", selector: ".mindmap-canvas .me-root" },
  ];
  for (const item of cases) {
    await page.getByRole("button", { name: "Nova nota", exact: true }).click();
    await page.locator(".note-type-dialog").getByRole("button", { name: new RegExp(`^${item.label}`) }).click();
    await expect(page.locator(item.selector)).toBeVisible();
    await renameCurrentNote(page, uniqueTitle(`${item.label} CSP`));
    if (item.label === "Planilha") {
      await expect(page.locator(item.selector).getByRole("columnheader", { name: "A" })).toBeVisible();
      const toolbar = page.locator(".spreadsheet-toolbar");
      const toolbarHeight = await toolbar.evaluate((element) => element.getBoundingClientRect().height);
      await page.getByRole("button", { name: "Dicas da planilha" }).click();
      const help = page.locator(".spreadsheet-help-popover");
      await expect(help).toBeVisible();
      await expect(help).toContainText("=SUM(A1:A5)");
      expect(await toolbar.evaluate((element) => element.getBoundingClientRect().height)).toBe(toolbarHeight);
      expect(await help.evaluate((element) => getComputedStyle(element).position)).toBe("absolute");

      const colors = await page.locator(".spreadsheet-grid .tabulator").evaluate((element) => {
        const header = element.querySelector(".tabulator-header");
        const firstRow = element.querySelector(".tabulator-row");
        const firstCell = firstRow?.querySelector(".tabulator-cell:not(.tabulator-frozen)");
        return {
          header: header ? getComputedStyle(header).backgroundColor : "",
          row: firstRow ? getComputedStyle(firstRow).backgroundColor : "",
          cellText: firstCell ? getComputedStyle(firstCell).color : "",
        };
      });
      expect(colors.header).toBe("rgb(21, 29, 40)");
      expect(["rgb(12, 17, 24)", "rgb(16, 25, 35)"]).toContain(colors.row);
      expect(colors.cellText).toBe("rgb(215, 225, 238)");

      const editableCell = page.locator(".spreadsheet-grid .tabulator-row").first().locator(".tabulator-cell:not(.tabulator-frozen)").first();
      await editableCell.dblclick();
      const cellInput = editableCell.locator("input");
      await expect(cellInput).toBeVisible();
      await cellInput.fill("Texto legível");
      expect(await cellInput.evaluate((element) => getComputedStyle(element).color)).toBe("rgb(244, 247, 251)");
      await cellInput.press("Enter");
      await expect(editableCell).toHaveText("Texto legível");
      expect(await editableCell.evaluate((element) => getComputedStyle(element).color)).toBe("rgb(215, 225, 238)");
      await page.getByRole("button", { name: "Fechar dicas" }).click();
      await expect(help).toHaveCount(0);
    }
    if (item.label === "Mapa mental") {
      await expect(page.locator(".mindmap-canvas .me-root .me-tpc")).toBeVisible();
    }
    await page.waitForTimeout(300);
  }
  await csp.expectClean();
});

function minimalPdf(text: string): Buffer {
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
  ];
  const stream = `BT /F1 12 Tf 20 100 Td (${text}) Tj ET`;
  objects.push(`<< /Length ${Buffer.byteLength(stream, "latin1")} >>\nstream\n${stream}\nendstream`);
  let body = "%PDF-1.4\n";
  const offsets: number[] = [];
  objects.forEach((object, index) => {
    offsets.push(Buffer.byteLength(body, "latin1"));
    body += `${index + 1} 0 obj\n${object}\nendobj\n`;
  });
  const xrefOffset = Buffer.byteLength(body, "latin1");
  body += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
  for (const offset of offsets) {
    body += `${String(offset).padStart(10, "0")} 00000 n \n`;
  }
  body += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`;
  return Buffer.from(body, "latin1");
}

test("preview de PDF usa leitor nativo no desktop e PDF.js no mobile sem violações de CSP", async ({ page }) => {
  const csp = await watchCsp(page);
  await login(page);
  await createRootNote(page);
  await renameCurrentNote(page, uniqueTitle("PDF CSP"));

  const upload = waitForAttachmentUpload(page);
  await page.locator(".note-actions input[type=file]").setInputFiles({
    name: "documento-csp.pdf",
    mimeType: "application/pdf",
    buffer: minimalPdf("Pagina CSP"),
  });
  expect((await upload).status()).toBe(201);

  const pdfRow = page.locator(".attachment-row").filter({ hasText: "documento-csp.pdf" });
  await expect(pdfRow).toBeVisible();
  const preview = page.waitForResponse((response) => {
    return response.request().method() === "GET"
      && /\/api\/attachments\/[^/]+\/download\?inline=1$/.test(response.url());
  });
  await pdfRow.locator(".tree-label").click();
  const previewResponse = await preview;
  expect(previewResponse.status()).toBe(200);
  expect(previewResponse.headers()["content-type"]).toContain("application/pdf");
  expect(previewResponse.headers()["x-frame-options"]).toBe("SAMEORIGIN");

  await expect(page.locator(".pdf-preview")).toBeVisible();
  const iframe = page.locator(".pdf-preview iframe");
  await expect(iframe).toBeVisible();
  await expect(iframe).toHaveAttribute("src", /\/download\?inline=1$/);
  await page.setViewportSize({ width: 361, height: 729 });
  await expect(page.locator(".pdf-page")).toHaveCount(1);
  await expect(page.locator(".pdf-page canvas")).toBeVisible();
  await page.waitForTimeout(800);
  const metrics = await page.evaluate(() => {
    const preview = document.querySelector<HTMLElement>(".pdf-preview");
    const pageElement = document.querySelector<HTMLElement>(".pdf-page");
    const canvas = pageElement?.querySelector<HTMLCanvasElement>("canvas");
    return {
      previewWidth: preview?.clientWidth ?? 0,
      pageWidth: pageElement?.clientWidth ?? 0,
      canvasWidth: canvas?.width ?? 0,
      canvasHeight: canvas?.height ?? 0,
    };
  });
  expect(metrics.pageWidth).toBeGreaterThan(metrics.previewWidth * 0.85);
  expect(metrics.canvasWidth).toBeGreaterThan(100);
  expect(metrics.canvasHeight).toBeGreaterThan(100);
  await csp.expectClean();
});
