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

  const code = "const resposta = 42;\nconst dobro = resposta * 2;\nconsole.log(dobro);";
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

  const languageSave = page.waitForResponse((response) =>
    response.request().method() === "PUT"
      && /\/api\/notes\/[^/]+\/code-language$/.test(new URL(response.url()).pathname),
  );
  await page.getByLabel("Linguagem do código").selectOption("python");
  expect((await languageSave).status()).toBe(200);
  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await clickTreeNote(page, title);
  await expect(page.getByLabel("Linguagem do código")).toHaveValue("python");
  await expect(page.locator(".cm-content")).toContainText(code);

  const firstLine = page.locator(".cm-line").first();
  await firstLine.click({ position: { x: 20, y: 10 } });
  const activeLine = page.locator(".cm-line.cm-activeLine").first();
  await expect(activeLine).toBeAttached();
  const activeLineBackground = await activeLine.evaluate((element) => getComputedStyle(element).backgroundColor);
  expect(activeLineBackground).toBe("rgba(27, 36, 46, 0.35)");

  await page.keyboard.press("Home");
  await page.keyboard.press("Shift+ArrowDown");
  await page.keyboard.press("Shift+End");
  const selectionBackground = page.locator(".cm-selectionBackground").first();
  await expect(selectionBackground).toBeAttached();
  const selectionStyle = await selectionBackground.evaluate((element) => {
    const rect = element.getBoundingClientRect();
    return {
      backgroundColor: getComputedStyle(element).backgroundColor,
      width: rect.width,
      height: rect.height,
    };
  });
  expect(selectionStyle.backgroundColor).toBe("rgba(126, 177, 226, 0.38)");
  expect(selectionStyle.width).toBeGreaterThan(0);
  expect(selectionStyle.height).toBeGreaterThan(0);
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
  await expect(page.getByRole("textbox", { name: "Título do anexo" })).toHaveValue("e2e-anexo.txt");
  await expect(page.locator(".file-generic-preview")).toBeVisible();
  await expect(page.locator(".file-generic-preview")).toContainText(
    "Pré-visualização não disponível para este tipo de arquivo.",
  );
});

test("search opens a note and moves it to Limbo after confirmation", async ({ page }) => {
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
  await expect(confirmDialog).toContainText("Limbo");
  await expect(confirmDialog).toContainText("subnotas");
  await confirmDialog.getByRole("button", { name: "Mover para o Limbo" }).click();
  await expect(page.getByRole("heading", { name: "Seu espaço de conhecimento" })).toBeVisible();
  await expect(page.getByRole("button", { name: /Lixeira/ })).toHaveCount(0);
  await expect(page.locator(".tree-title").filter({ hasText: title })).toHaveCount(0);

  await searchInput.fill(title);
  await searchInput.press("Enter");
  await expect(page.locator(".search-result-card").filter({ hasText: title })).toHaveCount(0);
});


test("Limbo permite excluir definitivamente uma nota e sua hierarquia", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const parentTitle = uniqueTitle("Pasta no Limbo E2E");
  await renameCurrentNote(page, parentTitle);
  await page.locator(".tree-row").filter({ hasText: parentTitle }).click({ button: "right" });
  await page.getByRole("menuitem", { name: "Nova subnota" }).click();
  await chooseNoteType(page);

  const childTitle = uniqueTitle("Subnota no Limbo E2E");
  await renameCurrentNote(page, childTitle);

  await page.locator(".tree-row").filter({ hasText: parentTitle }).click({ button: "right" });
  await page.getByRole("menuitem", { name: "Excluir nota e subnotas" }).click();
  const moveDialog = page.locator(".confirm-dialog");
  await expect(moveDialog).toBeVisible();
  await moveDialog.getByRole("button", { name: "Mover para o Limbo" }).click();
  await expect(moveDialog).toBeHidden();

  await page.getByRole("tab", { name: "Limbo" }).click();
  const limboRow = page.locator(".limbo-row").filter({ hasText: parentTitle });
  await expect(limboRow).toBeVisible();
  await limboRow.locator(".tree-toggle").click();
  await expect(page.locator(".limbo-row").filter({ hasText: childTitle })).toBeVisible();

  await limboRow.hover();
  const actions = limboRow.locator(".limbo-actions .tree-reorder-button");
  await expect(actions).toHaveCount(3);
  const permanentDelete = limboRow.getByRole("button", { name: `Excluir definitivamente "${parentTitle}" e subnotas` });
  await permanentDelete.click();

  const confirmDialog = page.locator(".confirm-dialog");
  await expect(confirmDialog).toBeVisible();
  await expect(confirmDialog).toContainText("subnotas");
  const deleteResponse = page.waitForResponse((response) =>
    response.request().method() === "DELETE" && new URL(response.url()).pathname.startsWith("/api/limbo/"),
  );
  await confirmDialog.getByRole("button", { name: "Excluir definitivamente" }).click();
  expect((await deleteResponse).status()).toBe(204);
  await expect(confirmDialog).toBeHidden();
  await expect(page.locator(".limbo-row").filter({ hasText: parentTitle })).toHaveCount(0);
  await expect(page.locator(".limbo-row").filter({ hasText: childTitle })).toHaveCount(0);
});

test("mobile navigation opens the note drawer and keeps desktop layout separate", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);

  const quickActionLabels = page.locator(".mobile-topbar-actions > .mobile-action-button:not(.mobile-logout) span");
  await expect(quickActionLabels).toHaveCount(3);
  for (let index = 0; index < 3; index += 1) {
    await expect(quickActionLabels.nth(index)).toHaveCSS("display", "none");
  }

  const mobileNav = page.locator(".mobile-bottom-nav");
  await expect(mobileNav).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.body.clientWidth)).toBe(390);
  await expect.poll(() => page.evaluate(() => document.body.scrollWidth <= window.innerWidth)).toBe(true);
  await expect(mobileNav.getByRole("button")).toHaveCount(4);
  for (let index = 0; index < 4; index += 1) {
    await expect(mobileNav.getByRole("button").nth(index)).toBeInViewport({ ratio: 0.9 });
  }
  await expect(page.locator(".sidebar")).toHaveCount(0);

  await mobileNav.getByRole("button", { name: "Notas" }).click();
  await expect(page.locator(".sidebar")).toBeVisible();
  // Click the uncovered strip to the right of the drawer. The center of
  // the full-screen backdrop is intentionally covered by the sidebar panel.
  await page.locator(".mobile-sidebar-backdrop").click({ position: { x: 380, y: 20 } });
  await expect(page.locator(".sidebar")).toHaveCount(0);

  await mobileNav.getByRole("button", { name: "Pesquisar" }).click();
  await expect(page.getByLabel("Pesquisar notas")).toBeFocused();

  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(mobileNav).toBeHidden();
  await expect(page.locator(".topbar-actions")).toBeVisible();
  await expect(page.locator(".sidebar")).toBeVisible();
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
