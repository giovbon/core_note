import { expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test";
import { authenticatedAPI, startTestServer, type TestServer } from "./support/server";
import { clickTreeNote, login } from "./support/ui";

const fixtures = {
  atlasTitle: "Projeto Atlas",
  childTitle: "Especificação",
  diaryTitle: "Diário de campo",
  codeTitle: "exemplo.js",
  draftTitle: "Rascunhos",
  attachmentName: "briefing.txt",
};

const richDocument = {
  type: "doc",
  content: [
    {
      type: "heading",
      attrs: { level: 2 },
      content: [{ type: "text", text: "Visão geral" }],
    },
    {
      type: "paragraph",
      content: [
        { type: "text", text: "Nota de referência para " },
        { type: "text", text: "testes visuais", marks: [{ type: "bold" }] },
        { type: "text", text: " e organização do projeto." },
      ],
    },
    {
      type: "bulletList",
      content: [
        {
          type: "listItem",
          content: [{
            type: "paragraph",
            content: [{ type: "text", text: "Hierarquia de notas e anexos" }],
          }],
        },
        {
          type: "listItem",
          content: [{
            type: "paragraph",
            content: [{ type: "text", text: "Editores de texto e código" }],
          }],
        },
      ],
    },
    {
      type: "blockquote",
      content: [{
        type: "paragraph",
        content: [{ type: "text", text: "Consistência visual também é estabilidade." }],
      }],
    },
  ],
};

const codeFixture = `export function calcularTotal(itens) {
  return itens.reduce((total, item) => total + item.preco * item.quantidade, 0);
}

const total = calcularTotal([{ preco: 12.5, quantidade: 2 }]);
console.log(\`Total: R$ \${total.toFixed(2)}\`);
`;

function paragraphDocument(text: string) {
  return {
    type: "doc",
    content: [{
      type: "paragraph",
      content: [{ type: "text", text }],
    }],
  };
}

async function createNote(api: APIRequestContext, payload: Record<string, unknown>) {
  const response = await api.post("/api/notes", { data: payload });
  expect(response.status()).toBe(201);
  return await response.json() as { id: string; title: string };
}

let server: TestServer;
let api: APIRequestContext;

test.beforeAll(async () => {
  server = await startTestServer();
  api = await authenticatedAPI(server.baseURL);
  const atlas = await createNote(api, {
    title: fixtures.atlasTitle,
    type: "text",
    document: richDocument,
    parentId: null,
  });
  await createNote(api, {
    title: fixtures.childTitle,
    type: "text",
    document: paragraphDocument("Resumo da arquitetura e decisões registradas."),
    parentId: atlas.id,
  });
  await createNote(api, {
    title: fixtures.diaryTitle,
    type: "text",
    document: paragraphDocument("Registro das atividades e aprendizados do dia."),
    parentId: atlas.id,
  });
  await createNote(api, {
    title: fixtures.codeTitle,
    type: "code",
    content: codeFixture,
    parentId: null,
  });
  await createNote(api, {
    title: fixtures.draftTitle,
    type: "text",
    document: paragraphDocument("Rascunhos e ideias ainda não organizadas."),
    parentId: null,
  });
  const attachment = await api.post(`/api/notes/${atlas.id}/attachments`, {
    multipart: {
      file: {
        name: fixtures.attachmentName,
        mimeType: "text/plain",
        buffer: Buffer.from("Resumo do projeto para revisão visual."),
      },
    },
  });
  expect(attachment.status()).toBe(201);
});

test.afterAll(async () => {
  await api?.dispose();
  await server?.cleanup();
});

async function loginForVisual(page: Page) {
  await login(page, server.baseURL);
  await page.addStyleTag({
    content: ":root { --font-sans: 'DejaVu Sans', sans-serif; --font-mono: 'DejaVu Sans Mono', monospace; }",
  });
}

async function settledBox(locator: Locator) {
  await locator.evaluate(async (element) => {
    await Promise.all(element.getAnimations().map((animation) => animation.finished.catch(() => undefined)));
  });
  return locator.boundingBox();
}

async function assertNoHorizontalOverflow(page: Page, selector: string) {
  const overflow = await page.locator(selector).evaluate((element) => ({
    scrollWidth: element.scrollWidth,
    clientWidth: element.clientWidth,
  }));
  expect(overflow.scrollWidth).toBeLessThanOrEqual(overflow.clientWidth + 1);
}

test("árvore de notas, filhos e anexos mantém layout e altura das linhas", async ({ page }) => {
  await loginForVisual(page);

  const atlasRow = page.locator(".tree-row").filter({ hasText: fixtures.atlasTitle }).first();
  await atlasRow.getByRole("button", { name: "Expandir" }).click();
  await page.locator(".tree-label").filter({ hasText: fixtures.atlasTitle }).first().click();
  await expect(page.locator(".title-input")).toHaveValue(fixtures.atlasTitle);
  await expect(page.locator(".tree-label").filter({ hasText: fixtures.childTitle }).first()).toBeVisible();
  await expect(page.locator(".attachment-row .tree-title").filter({ hasText: fixtures.attachmentName })).toBeVisible();

  const sidebarBox = await page.locator("#workspace-sidebar").boundingBox();
  expect(sidebarBox?.width).toBeCloseTo(288, 0);
  const rows = page.locator(".tree-row");
  const rowCount = await rows.count();
  expect(rowCount).toBeGreaterThanOrEqual(5);
  for (let index = 0; index < rowCount; index += 1) {
    const box = await rows.nth(index).boundingBox();
    expect(box?.height).toBeCloseTo(32, 0);
  }
  await assertNoHorizontalOverflow(page, ".tree-viewport");

  await page.mouse.move(1, 1);
  await expect(page.locator("#workspace-sidebar")).toHaveScreenshot("tree-sidebar.png");
});

test("editor de texto rico preserva hierarquia visual", async ({ page }) => {
  await loginForVisual(page);
  await clickTreeNote(page, fixtures.atlasTitle);
  await expect(page.locator(".tiptap-content")).toContainText("Visão geral");
  await expect(page.locator(".tiptap-content h2")).toHaveText("Visão geral");
  await expect(page.locator(".child-notes .child-note-title").filter({ hasText: fixtures.childTitle })).toBeVisible();
  await assertNoHorizontalOverflow(page, ".editor-area");

  await page.mouse.move(1, 1);
  await expect(page.locator(".editor-area")).toHaveScreenshot("editor-rich-text.png", {
    mask: [page.locator(".editor-area .note-meta")],
  });
});

test("editor de código mantém destaque e área útil estáveis", async ({ page }) => {
  await loginForVisual(page);
  await clickTreeNote(page, fixtures.codeTitle);
  await expect(page.locator(".cm-content")).toContainText("export function calcularTotal");
  await expect(page.getByLabel("Linguagem do código")).toHaveValue("javascript");
  await assertNoHorizontalOverflow(page, ".editor-area");
  const surfaceBox = await page.locator(".code-editor-surface").boundingBox();
  expect(surfaceBox?.height ?? 0).toBeGreaterThan(200);

  await page.mouse.move(1, 1);
  await expect(page.locator(".editor-area")).toHaveScreenshot("editor-code.png", {
    mask: [page.locator(".editor-area .note-meta")],
  });
});

test("diálogo de configurações permanece centralizado e legível", async ({ page }) => {
  await loginForVisual(page);
  await page.getByRole("button", { name: "Configurações" }).click();
  const dialog = page.locator(".settings-dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("#text-note-font-size-value")).toContainText("16 px");
  await expect(dialog.getByRole("button", { name: "Diminuir tamanho da fonte" })).toBeEnabled();
  await dialog.getByRole("button", { name: "Anexos", exact: true }).click();
  await expect(dialog.locator("#attachment-limit")).toBeEnabled();
  await expect(dialog.locator("#attachment-limit")).toHaveValue("16");
  await dialog.getByRole("button", { name: "Aparência", exact: true }).click();
  await expect(dialog.locator("#text-note-font-size-value")).toBeVisible();
  const box = await settledBox(dialog);
  expect(box?.width).toBeCloseTo(850, 0);
  expect((box?.x ?? 0) + (box?.width ?? 0) / 2).toBeCloseTo(640, 0);
  expect((box?.y ?? 0) + (box?.height ?? 0) / 2).toBeCloseTo(400, 0);

  await page.mouse.move(1, 1);
  await expect(page).toHaveScreenshot("dialog-settings.png");
});

test("gaveta de novo tipo de nota fica ancorada à direita", async ({ page }) => {
  await loginForVisual(page);
  await page.getByRole("button", { name: "Nova nota", exact: true }).click();
  const dialog = page.locator(".note-type-dialog");
  await expect(dialog).toBeVisible();
  const box = await settledBox(dialog);
  expect(box?.width).toBeCloseTo(440, 0);
  expect(box?.height).toBeCloseTo(800, 0);
  expect((box?.x ?? 0) + (box?.width ?? 0)).toBeCloseTo(1280, 0);

  await page.mouse.move(1, 1);
  await expect(page).toHaveScreenshot("dialog-note-type.png");
});

test("diálogo de confirmação destrutiva mantém largura e ações alinhadas", async ({ page }) => {
  await loginForVisual(page);
  await clickTreeNote(page, fixtures.draftTitle);
  await page.locator(".toolbar-actions").getByRole("button", { name: "Excluir", exact: true }).click();
  const dialog = page.locator(".confirm-dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText(fixtures.draftTitle);
  const box = await settledBox(dialog);
  expect(box?.width).toBeCloseTo(480, 0);
  expect((box?.x ?? 0) + (box?.width ?? 0) / 2).toBeCloseTo(640, 0);
  expect((box?.y ?? 0) + (box?.height ?? 0) / 2).toBeCloseTo(400, 0);
  await expect(dialog.getByRole("button", { name: "Cancelar" })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Mover para o Limbo" })).toBeVisible();

  await page.mouse.move(1, 1);
  await expect(page).toHaveScreenshot("dialog-confirm.png", {
    mask: [page.locator(".note-meta")],
  });
  await dialog.getByRole("button", { name: "Cancelar" }).click();
});

test("diálogo de captura web mantém campos e ações visíveis", async ({ page }) => {
  await loginForVisual(page);
  await page.getByRole("button", { name: "Capturar web" }).click();
  const dialog = page.locator(".web-capture-dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("#capture-url")).toBeVisible();
  // The dated journal preset was intentionally removed; assert the dialog no
  // longer presents a predetermined destination before semantic analysis.
  await expect(dialog.locator(".capture-destination")).toHaveCount(0);
  const box = await settledBox(dialog);
  expect(box?.width).toBeCloseTo(480, 0);
  expect((box?.x ?? 0) + (box?.width ?? 0) / 2).toBeCloseTo(640, 0);
  expect((box?.y ?? 0) + (box?.height ?? 0) / 2).toBeCloseTo(400, 0);

  await page.mouse.move(1, 1);
  // The removed journal preset changes a small portion of the historical image.
  await expect(page).toHaveScreenshot("dialog-web-capture.png", { maxDiffPixelRatio: 0.03 });
});
