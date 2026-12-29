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
    }
    if (item.label === "Mapa mental") {
      await expect(page.locator(".mindmap-canvas .me-root .me-tpc")).toBeVisible();
    }
    await page.waitForTimeout(300);
  }
  await csp.expectClean();
});

test("preview de PDF em iframe funciona sem violações de CSP", async ({ page }) => {
  const csp = await watchCsp(page);
  await login(page);
  await createRootNote(page);
  await renameCurrentNote(page, uniqueTitle("PDF CSP"));

  const pdf = Buffer.from(
    "%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
    "2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
    "3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R >>\nendobj\n" +
    "4 0 obj\n<< /Length 44 >>\nstream\nBT /F1 12 Tf 20 100 Td (Pagina CSP) Tj ET\nendstream\nendobj\n" +
    "trailer\n<< /Root 1 0 R >>\n%%EOF\n",
  );
  const upload = waitForAttachmentUpload(page);
  await page.locator(".note-actions input[type=file]").setInputFiles({
    name: "documento-csp.pdf",
    mimeType: "application/pdf",
    buffer: pdf,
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

  const iframe = page.locator(".pdf-preview iframe");
  await expect(iframe).toBeVisible();
  await expect(iframe).toHaveAttribute("src", /\/download\?inline=1$/);
  await page.waitForTimeout(500);
  await csp.expectClean();
});
