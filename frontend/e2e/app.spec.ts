import { expect, test, type Page } from "@playwright/test";

const PASSWORD = "e2e-password-1234";

function uniqueTitle(prefix: string): string {
  return `${prefix} ${Date.now()}-${Math.floor(Math.random() * 10000)}`;
}

async function login(page: Page) {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Core" })).toBeVisible();
  await page.getByLabel("Senha").fill(PASSWORD);
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.locator("header.topbar")).toBeVisible();
}

async function chooseNoteType(page: Page, kind: "text" | "code" = "text") {
  const label = kind === "code" ? "Código" : "Texto";
  await page.locator(".note-type-dialog").getByRole("button", { name: new RegExp(`^${label}`) }).click();
  await expect(page.locator(".title-input")).toHaveValue(kind === "code" ? "Novo código" : "Nova nota");
}

async function createRootNote(page: Page, kind: "text" | "code" = "text") {
  await page.getByRole("button", { name: "Nova nota", exact: true }).click();
  await chooseNoteType(page, kind);
}

function waitForNoteSave(page: Page) {
  return page.waitForResponse((response) => {
    if (response.request().method() !== "PATCH") return false;
    const path = new URL(response.url()).pathname;
    return /^\/api\/notes\/[^/]+$/.test(path);
  });
}

async function renameCurrentNote(page: Page, title: string) {
  const save = waitForNoteSave(page);
  await page.locator(".title-input").fill(title);
  await save;
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");
}

async function clickTreeNote(page: Page, title: string) {
  await page.locator(".tree-label").filter({ hasText: title }).first().click();
  await expect(page.locator(".title-input")).toHaveValue(title);
}

test("login, rich note autosave, child notes and reload", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const parentTitle = uniqueTitle("Pai E2E");
  await renameCurrentNote(page, parentTitle);

  await page.locator(".tree-row").filter({ hasText: parentTitle }).click({ button: "right" });
  await page.getByRole("menuitem", { name: "Nova subnota" }).click();
  await chooseNoteType(page);

  const childTitle = uniqueTitle("Filha E2E");
  await renameCurrentNote(page, childTitle);
  await expect(page.locator(".tree-label").filter({ hasText: childTitle })).toBeVisible();

  await clickTreeNote(page, parentTitle);
  await expect(page.locator(".child-notes .child-note-title")).toHaveText(childTitle);

  const childRequests: string[] = [];
  page.on("request", (request) => {
    const url = request.url();
    if (
      /\/api\/notes\/[^/]+\/view$/.test(url) ||
      /\/api\/tree\?parentId=/.test(url) ||
      /\/api\/attachments\?parentId=/.test(url)
    ) {
      childRequests.push(url);
    }
  });

  const content = `conteúdo e2e ${Date.now()}`;
  const save = waitForNoteSave(page);
  await page.locator(".tiptap-content").click();
  await page.keyboard.type(content);
  await save;
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");
  await page.waitForTimeout(200);
  expect(childRequests).toEqual([]);

  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await clickTreeNote(page, parentTitle);
  await expect(page.locator(".tiptap-content")).toContainText(content);
  await expect(page.locator(".child-notes .child-note-title")).toHaveText(childTitle);
});

test("code note saves content and preserves detected language after reload", async ({ page }) => {
  await login(page);
  await createRootNote(page, "code");

  const title = `${uniqueTitle("script e2e")}.js`;
  await renameCurrentNote(page, title);

  const code = "const resposta = 42;";
  const save = waitForNoteSave(page);
  await page.locator(".cm-content").click();
  await page.keyboard.type(code);
  await save;
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");

  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await clickTreeNote(page, title);
  await expect(page.locator(".cm-content")).toContainText(code);
  await expect(page.getByLabel("Linguagem do código")).toHaveValue("javascript");
});

test("attachment upload appears in tree and child panel and can be opened", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const title = uniqueTitle("Anexo E2E");
  await renameCurrentNote(page, title);

  const upload = page.waitForResponse((response) => {
    return response.request().method() === "POST" && /\/api\/notes\/[^/]+\/attachments$/.test(new URL(response.url()).pathname);
  });
  await page.locator(".note-actions input[type=file]").setInputFiles({
    name: "e2e-anexo.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("conteudo do anexo e2e"),
  });
  expect((await upload).status()).toBe(201);

  await expect(page.locator(".tree-title").filter({ hasText: "e2e-anexo.txt" })).toBeVisible();
  await expect(page.locator(".child-notes .child-note-title").filter({ hasText: "e2e-anexo.txt" })).toBeVisible();

  await page.locator(".attachment-row .tree-label").filter({ hasText: "e2e-anexo.txt" }).click();
  await expect(page.locator(".file-note-title")).toHaveText("e2e-anexo.txt");
  await expect(page.getByRole("link", { name: "Baixar" })).toBeVisible();
});

test("search opens a note and permanently deletes it after confirmation", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const title = uniqueTitle("Busca E2E");
  await renameCurrentNote(page, title);

  const searchInput = page.getByLabel("Pesquisar notas");
  await searchInput.fill(`title:${title}`);
  await searchInput.press("Enter");
  const result = page.locator(".search-result-card").filter({ hasText: title });
  await expect(result).toBeVisible();
  await result.click();
  await expect(page.locator(".title-input")).toHaveValue(title);

  await page.locator(".toolbar-actions").getByRole("button", { name: "Excluir", exact: true }).click();
  const confirmDialog = page.locator(".confirm-dialog");
  await expect(confirmDialog).toBeVisible();
  await expect(confirmDialog).toContainText("permanentemente");
  await expect(confirmDialog).toContainText("não pode ser desfeita");
  await confirmDialog.getByRole("button", { name: "Excluir permanentemente" }).click();
  await expect(page.getByRole("heading", { name: "Seu espaço de conhecimento" })).toBeVisible();
  await expect(page.getByRole("button", { name: /Lixeira/ })).toHaveCount(0);
  await expect(page.locator(".tree-title").filter({ hasText: title })).toHaveCount(0);

  await searchInput.fill(title);
  await searchInput.press("Enter");
  await expect(page.locator(".search-result-card").filter({ hasText: title })).toHaveCount(0);
});

test("creates a note from a missing [[link]] in the rich editor", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const sourceTitle = uniqueTitle("Fonte link E2E");
  await renameCurrentNote(page, sourceTitle);
  const linkTitle = uniqueTitle("Nota vinculada E2E");

  await page.locator(".tiptap-content").click();
  await page.keyboard.type("[[");
  await page.keyboard.type(linkTitle);
  const createButton = page.locator(".suggestion-popup button").filter({ hasText: `Criar nota “${linkTitle}”` });
  await expect(createButton).toBeVisible();
  await createButton.click();

  await expect(page.locator(".tiptap-content .internal-note-link")).toHaveText(linkTitle);
  await expect(page.locator(".tree-title").filter({ hasText: linkTitle })).toBeVisible();
});
