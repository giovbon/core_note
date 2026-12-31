import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { createTestWorkspace, E2E_PASSWORD, startTestServer } from "./support/server";
import { createLegacyVersionThreeDatabase } from "./support/legacy";
import {
  clickTreeNote,
  createRootNote,
  fetchFromPage,
  findRootNoteByTitle,
  login,
  renameCurrentNote,
  uniqueTitle,
  waitForAttachmentUpload,
  waitForNoteSave,
} from "./support/ui";
import { readZipEntries } from "./support/zip";

function sha256Hex(data: Buffer): string {
  return createHash("sha256").update(data).digest("hex");
}

async function typeIntoRichEditor(page: Page, text: string) {
  await page.locator(".tiptap-content").click();
  await page.keyboard.press("Control+End");
  await page.keyboard.type(text);
}

test("edita uma nota após recarregar e cancela ou confirma a exclusão permanente", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const title = uniqueTitle("Nota crítica");
  await renameCurrentNote(page, title);

  const initialContent = `conteúdo inicial ${Date.now()}`;
  const initialSave = waitForNoteSave(page);
  await page.locator(".tiptap-content").click();
  await page.keyboard.type(initialContent);
  expect((await initialSave).status()).toBe(200);
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");

  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await clickTreeNote(page, title);
  await expect(page.locator(".tiptap-content")).toContainText(initialContent);

  const editedContent = `${initialContent} editado`;
  const editSave = waitForNoteSave(page);
  await typeIntoRichEditor(page, " editado");
  expect((await editSave).status()).toBe(200);
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");
  await expect(page.locator(".tiptap-content")).toContainText(editedContent);

  await page.locator(".toolbar-actions").getByRole("button", { name: "Excluir", exact: true }).click();
  const confirmDialog = page.locator(".confirm-dialog");
  await expect(confirmDialog).toBeVisible();
  await confirmDialog.getByRole("button", { name: "Cancelar" }).click();
  await expect(confirmDialog).toBeHidden();
  await expect(page.locator(".title-input")).toHaveValue(title);
  await expect(page.locator(".tree-title").filter({ hasText: title })).toHaveCount(1);

  await page.locator(".toolbar-actions").getByRole("button", { name: "Excluir", exact: true }).click();
  await expect(confirmDialog).toBeVisible();
  const deletion = page.waitForResponse((response) => response.request().method() === "DELETE");
  await confirmDialog.getByRole("button", { name: "Mover para o Limbo" }).click();
  expect((await deletion).status()).toBe(204);
  await expect(page.getByRole("heading", { name: "Seu espaço de conhecimento" })).toBeVisible();
  await expect(page.locator(".tree-title").filter({ hasText: title })).toHaveCount(0);
});

test("configuração de tamanho do texto afeta apenas notas de texto e persiste", async ({ page }) => {
  const server = await startTestServer();
  try {
    await login(page, server.baseURL);
    await createRootNote(page);
    const title = uniqueTitle("Fonte crítica");
    await renameCurrentNote(page, title);

    await page.getByRole("button", { name: "Configurações" }).click();
    const dialog = page.locator(".settings-dialog");
    await expect(dialog).toBeVisible();
    const output = dialog.locator("#text-note-font-size-value");
    await expect(output).toContainText("16 px");
    await dialog.getByRole("button", { name: "Aumentar tamanho da fonte" }).click();
    await dialog.getByRole("button", { name: "Aumentar tamanho da fonte" }).click();
    await expect(output).toContainText("18 px");
    await expect(dialog.locator(".text-size-preview")).toHaveCSS("font-size", "18px");
    await dialog.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(dialog).toBeHidden();

    await expect(page.locator(".tiptap-content")).toHaveCSS("font-size", "18px");
    await page.reload();
    await expect(page.locator("header.topbar")).toBeVisible();
    await clickTreeNote(page, title);
    await expect(page.locator(".tiptap-content")).toHaveCSS("font-size", "18px");

    await createRootNote(page, "code");
    await expect(page.locator(".cm-content")).toHaveCSS("font-size", "13px");
  } finally {
    await server.cleanup();
  }
});

test("anexos podem ser reordenados, baixados e excluídos com confirmação", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const noteTitle = uniqueTitle("Anexos críticos");
  await renameCurrentNote(page, noteTitle);

  const stamp = Date.now();
  const firstName = `primeiro-${stamp}.txt`;
  const secondName = `segundo-${stamp}.txt`;
  const firstContent = "primeiro conteúdo do anexo";
  const secondContent = "segundo conteúdo do anexo";

  const firstUpload = waitForAttachmentUpload(page);
  await page.locator(".note-actions input[type=file]").setInputFiles({
    name: firstName,
    mimeType: "text/plain",
    buffer: Buffer.from(firstContent),
  });
  const firstResponse = await firstUpload;
  expect(firstResponse.status()).toBe(201);
  const firstAttachment = await firstResponse.json() as { id: string; noteId: string };

  const secondUpload = waitForAttachmentUpload(page);
  await page.locator(".note-actions input[type=file]").setInputFiles({
    name: secondName,
    mimeType: "text/plain",
    buffer: Buffer.from(secondContent),
  });
  const secondResponse = await secondUpload;
  expect(secondResponse.status()).toBe(201);
  const secondAttachment = await secondResponse.json() as { id: string; noteId: string };

  const firstRow = page.locator(".attachment-row").filter({ hasText: firstName });
  const secondRow = page.locator(".attachment-row").filter({ hasText: secondName });
  await expect(firstRow).toBeVisible();
  await expect(secondRow).toBeVisible();
  expect(await page.locator(".attachment-row .tree-title").allTextContents()).toEqual([firstName, secondName]);

  await firstRow.hover();
  await firstRow.getByRole("button", { name: `Mover "${firstName}" para baixo` }).click();
  await expect.poll(async () => page.locator(".attachment-row .tree-title").allTextContents())
    .toEqual([secondName, firstName]);

  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await clickTreeNote(page, noteTitle);
  const noteRow = page.locator(".tree-row").filter({ hasText: noteTitle }).first();
  const expandButton = noteRow.getByRole("button", { name: "Expandir" });
  if (await expandButton.count()) await expandButton.click();
  await expect(page.locator(".attachment-row").filter({ hasText: secondName })).toBeVisible();
  expect(await page.locator(".attachment-row .tree-title").allTextContents()).toEqual([secondName, firstName]);

  await page.locator(".attachment-row .tree-label").filter({ hasText: secondName }).click();
  await expect(page.getByRole("textbox", { name: "Título do anexo" })).toHaveValue(secondName);

  await secondRow.click({ button: "right" });
  const attachmentMenu = page.locator(".context-menu");
  await expect(attachmentMenu).toBeVisible();
  const downloadPromise = page.waitForEvent("download");
  await attachmentMenu.getByRole("menuitem", { name: "Baixar" }).click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toBe(secondName);
  const downloadedPath = await download.path();
  expect(downloadedPath).not.toBeNull();
  expect(fs.readFileSync(downloadedPath!, "utf8")).toBe(secondContent);

  await secondRow.click({ button: "right" });
  await page.locator(".context-menu").getByRole("menuitem", { name: "Excluir anexo" }).click();
  const confirmDialog = page.locator(".confirm-dialog");
  await expect(confirmDialog).toContainText(secondName);
  const deletion = page.waitForResponse((response) => {
    return response.request().method() === "DELETE"
      && new URL(response.url()).pathname === `/api/attachments/${secondAttachment.id}`;
  });
  await confirmDialog.getByRole("button", { name: "Excluir anexo", exact: true }).click();
  expect((await deletion).status()).toBe(204);
  await expect(page.locator(".welcome-state")).toBeVisible();
  await expect(page.locator(".attachment-row").filter({ hasText: secondName })).toHaveCount(0);
  await expect(page.locator(".attachment-row").filter({ hasText: firstName })).toBeVisible();

  const remainingResponse = await page.request.get(`/api/attachments?parentId=${firstAttachment.noteId}`);
  expect(remainingResponse.status()).toBe(200);
  const remaining = await remainingResponse.json() as Array<{ id: string }>;
  expect(remaining.map((item) => item.id)).toEqual([firstAttachment.id]);
});

test("renomeia anexos e abre imagens ampliadas em tela cheia", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const noteTitle = uniqueTitle("Anexo imagem");
  await renameCurrentNote(page, noteTitle);
  const stamp = Date.now();
  const imageName = `imagem-${stamp}.png`;
  const png = Buffer.from(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
    "base64",
  );
  const upload = waitForAttachmentUpload(page);
  await page.locator(".note-actions input[type=file]").setInputFiles({
    name: imageName,
    mimeType: "image/png",
    buffer: png,
  });
  const uploadResponse = await upload;
  expect(uploadResponse.status()).toBe(201);
  const attachment = await uploadResponse.json() as { id: string };

  const imageRow = page.locator(".attachment-row .tree-label").filter({ hasText: imageName });
  await expect(imageRow).toBeVisible();
  await imageRow.click();
  await expect(page.getByRole("textbox", { name: "Título do anexo" })).toHaveValue(imageName);
  await expect(page.locator(".file-preview img")).toBeVisible();

  await page.getByRole("button", { name: "Ampliar", exact: true }).click();
  const viewer = page.locator(".image-viewer-dialog");
  await expect(viewer).toBeVisible();
  await viewer.evaluate(async (element) => {
    await Promise.all(element.getAnimations().map((animation) => animation.finished.catch(() => undefined)));
  });
  const viewerBox = await viewer.boundingBox();
  expect(viewerBox?.width).toBeCloseTo(1280, 0);
  expect(viewerBox?.height).toBeCloseTo(800, 0);
  await expect(viewer.locator("img")).toHaveAttribute("src", new RegExp(`/api/attachments/${attachment.id}/download$`));
  await viewer.getByRole("button", { name: "Fechar imagem ampliada" }).click();
  await expect(viewer).toBeHidden();

  await imageRow.click({ button: "right" });
  const attachmentMenu = page.locator(".context-menu");
  await expect(attachmentMenu).toBeVisible();
  await attachmentMenu.getByRole("menuitem", { name: "Renomear" }).click();
  const nameInput = page.getByLabel("Nome do anexo");
  await expect(nameInput).toBeVisible();
  const newName = `renomeada-${stamp}.png`;
  await nameInput.fill(newName);
  await page.getByRole("button", { name: "Salvar nome" }).click();
  await expect(page.getByRole("textbox", { name: "Título do anexo" })).toHaveValue(newName);
  await expect(page.locator(".attachment-row .tree-title").filter({ hasText: newName })).toBeVisible();

  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await clickTreeNote(page, noteTitle);
  await expect(page.locator(".child-notes .child-note-title").filter({ hasText: newName })).toBeVisible();
});

test("conflito de edição permite carregar a versão remota", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const title = uniqueTitle("Conflito remoto");
  await renameCurrentNote(page, title);
  const item = await findRootNoteByTitle(page.request, title);

  const currentResponse = await page.request.get(`/api/notes/${item.noteId}`);
  const current = await currentResponse.json() as { updatedAt: string };
  const remoteTitle = `${title} remoto`;
  const remoteContent = `conteúdo remoto ${Date.now()}`;
  const remotePatch = await page.request.patch(`/api/notes/${item.noteId}`, {
    data: {
      title: remoteTitle,
      content: remoteContent,
      expectedUpdatedAt: current.updatedAt,
    },
  });
  expect(remotePatch.status()).toBe(200);

  const conflict = page.waitForResponse((response) => {
    return response.request().method() === "PATCH"
      && new URL(response.url()).pathname === `/api/notes/${item.noteId}`
      && response.status() === 409;
  });
  await typeIntoRichEditor(page, " alteração local");
  expect((await conflict).status()).toBe(409);
  await expect(page.locator(".save-indicator")).toHaveText("Conflito de edição");
  await expect(page.getByRole("button", { name: "Usar versão remota" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Manter minha versão" })).toBeVisible();

  await page.getByRole("button", { name: "Usar versão remota" }).click();
  await expect(page.locator(".title-input")).toHaveValue(remoteTitle);
  await expect(page.locator(".tiptap-content")).toContainText(remoteContent);
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");
});

test("conflito de edição permite manter a versão local", async ({ page }) => {
  await login(page);
  await createRootNote(page);

  const title = uniqueTitle("Conflito local");
  await renameCurrentNote(page, title);
  const item = await findRootNoteByTitle(page.request, title);

  const currentResponse = await page.request.get(`/api/notes/${item.noteId}`);
  const current = await currentResponse.json() as { updatedAt: string };
  const remoteContent = `conteúdo remoto que deve ser descartado ${Date.now()}`;
  const remotePatch = await page.request.patch(`/api/notes/${item.noteId}`, {
    data: {
      title: `${title} remoto`,
      content: remoteContent,
      expectedUpdatedAt: current.updatedAt,
    },
  });
  expect(remotePatch.status()).toBe(200);

  const localSuffix = `versão local ${Date.now()}`;
  const conflict = page.waitForResponse((response) => {
    return response.request().method() === "PATCH"
      && new URL(response.url()).pathname === `/api/notes/${item.noteId}`
      && response.status() === 409;
  });
  await typeIntoRichEditor(page, localSuffix);
  expect((await conflict).status()).toBe(409);
  await expect(page.locator(".save-indicator")).toHaveText("Conflito de edição");

  const retrySave = page.waitForResponse((response) => {
    return response.request().method() === "PATCH"
      && new URL(response.url()).pathname === `/api/notes/${item.noteId}`
      && response.status() === 200;
  });
  await page.getByRole("button", { name: "Manter minha versão" }).click();
  expect((await retrySave).status()).toBe(200);
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");
  await expect(page.locator(".title-input")).toHaveValue(title);
  await expect(page.locator(".tiptap-content")).toContainText(localSuffix);
  await expect(page.locator(".tiptap-content")).not.toContainText(remoteContent);

  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await clickTreeNote(page, title);
  await expect(page.locator(".tiptap-content")).toContainText(localSuffix);
  await expect(page.locator(".tiptap-content")).not.toContainText(remoteContent);
});

test("backup completo contém snapshot e blobs e restaura em um servidor limpo", async ({ browser, page }) => {
  await login(page);
  await createRootNote(page);

  const noteTitle = uniqueTitle("Backup crítico");
  await renameCurrentNote(page, noteTitle);
  const content = `conteúdo preservado no backup ${Date.now()}`;
  const save = waitForNoteSave(page);
  await page.locator(".tiptap-content").click();
  await page.keyboard.type(content);
  expect((await save).status()).toBe(200);

  const stamp = Date.now();
  const attachmentName = `backup-${stamp}.txt`;
  const attachmentContent = `anexo preservado no backup ${stamp}`;
  const upload = waitForAttachmentUpload(page);
  await page.locator(".note-actions input[type=file]").setInputFiles({
    name: attachmentName,
    mimeType: "text/plain",
    buffer: Buffer.from(attachmentContent),
  });
  const uploadResponse = await upload;
  expect(uploadResponse.status()).toBe(201);
  const attachment = await uploadResponse.json() as { id: string; noteId: string; sha256: string };
  const attachmentBytes = Buffer.from(attachmentContent);
  expect(attachment.sha256).toBe(sha256Hex(attachmentBytes));

  const backupResponse = await page.request.get("/api/backup");
  expect(backupResponse.status()).toBe(200);
  expect(backupResponse.headers()["content-type"]).toContain("application/zip");
  const archive = readZipEntries(await backupResponse.body());

  const manifestBuffer = archive.get("manifest.json");
  expect(manifestBuffer, "manifest.json ausente no backup").toBeTruthy();
  const manifest = JSON.parse(manifestBuffer!.toString("utf8")) as {
    format: string;
    version: number;
    databaseFile: string;
    files: Array<{ path: string; size: number; sha256: string }>;
  };
  expect(manifest.format).toBe("notes-core-backup");
  expect(manifest.version).toBe(1);
  expect(manifest.databaseFile).toBe("database.sqlite");
  expect(manifest.files.length).toBeGreaterThanOrEqual(2);

  for (const file of manifest.files) {
    const data = archive.get(file.path);
    expect(data, `entrada "${file.path}" ausente no ZIP`).toBeTruthy();
    expect(data!.length).toBe(file.size);
    expect(sha256Hex(data!)).toBe(file.sha256);
  }

  const databaseBytes = archive.get("database.sqlite");
  expect(databaseBytes).toBeTruthy();
  expect(databaseBytes!.subarray(0, 16).toString("binary")).toBe("SQLite format 3\u0000");

  const blobPath = `blobs/${attachment.sha256.slice(0, 2)}/${attachment.sha256}`;
  expect(archive.get(blobPath)?.equals(attachmentBytes)).toBe(true);

  const restoredWorkspace = createTestWorkspace("notes-core-restore-");
  let restoredServer: Awaited<ReturnType<typeof startTestServer>> | undefined;
  let restoredContext: Awaited<ReturnType<typeof browser.newContext>> | undefined;
  try {
    fs.writeFileSync(restoredWorkspace.dbPath, databaseBytes!);
    for (const [name, data] of archive) {
      if (!name.startsWith("blobs/")) continue;
      const target = path.join(restoredWorkspace.blobDir, name.slice("blobs/".length));
      if (!target.startsWith(restoredWorkspace.blobDir + path.sep)) {
        throw new Error(`caminho de blob inválido no backup: ${name}`);
      }
      fs.mkdirSync(path.dirname(target), { recursive: true, mode: 0o700 });
      fs.writeFileSync(target, data);
    }

    restoredServer = await startTestServer({ workspace: restoredWorkspace });
    restoredContext = await browser.newContext({ viewport: { width: 1280, height: 800 } });
    const restoredPage = await restoredContext.newPage();
    await login(restoredPage, restoredServer.baseURL);
    await clickTreeNote(restoredPage, noteTitle);
    await expect(restoredPage.locator(".tiptap-content")).toContainText(content);
    await expect(restoredPage.locator(".child-notes .child-note-title").filter({ hasText: attachmentName })).toBeVisible();

    const attachmentsResponse = await fetchFromPage<Array<{ id: string; sha256: string }>>(
      restoredPage,
      `/api/attachments?parentId=${attachment.noteId}`,
    );
    expect(attachmentsResponse.status).toBe(200);
    expect(attachmentsResponse.body).toEqual([
      expect.objectContaining({ id: attachment.id, sha256: attachment.sha256 }),
    ]);
    const downloadResponse = await fetchFromPage<string>(restoredPage, `/api/attachments/${attachment.id}/download`);
    expect(downloadResponse.status).toBe(200);
    expect(downloadResponse.body).toBe(attachmentContent);
  } finally {
    await restoredContext?.close();
    if (restoredServer) await restoredServer.cleanup();
    else restoredWorkspace.cleanup();
  }
});

test("banco em schema legado é migrado na inicialização sem perder dados", async ({ page }) => {
  const workspace = createTestWorkspace("notes-core-legacy-");
  let server: Awaited<ReturnType<typeof startTestServer>> | undefined;
  try {
    const fixture = await createLegacyVersionThreeDatabase(workspace);
    server = await startTestServer({ workspace });
    await login(page, server.baseURL);

    await expect(page.locator(".tree-title").filter({ hasText: fixture.noteTitle })).toBeVisible();
    await clickTreeNote(page, fixture.noteTitle);
    await expect(page.locator(".tiptap-content")).toContainText(fixture.noteContent);

    const notesRow = page.locator(".tree-row").filter({ hasText: fixture.noteTitle }).first();
    await notesRow.getByRole("button", { name: "Expandir" }).click();
    await expect(page.locator(".attachment-row .tree-title").filter({ hasText: fixture.attachmentName })).toBeVisible();

    const attributesResponse = await fetchFromPage<unknown[]>(page, `/api/notes/${fixture.noteId}/attributes`);
    expect(attributesResponse.status).toBe(200);
    expect(attributesResponse.body).toEqual([
      expect.objectContaining({
        id: fixture.attributeId,
        name: "status",
        value: "legacy",
        isInheritable: true,
      }),
    ]);

    const attachmentsResponse = await fetchFromPage<unknown[]>(page, `/api/notes/${fixture.noteId}/attachments`);
    expect(attachmentsResponse.status).toBe(200);
    expect(attachmentsResponse.body).toEqual([
      expect.objectContaining({
        id: fixture.attachmentId,
        parentId: fixture.noteId,
        fileName: fixture.attachmentName,
        sha256: fixture.blobSha256,
      }),
    ]);

    const download = await fetchFromPage<string>(page, `/api/attachments/${fixture.attachmentId}/download`);
    expect(download.status).toBe(200);
    expect(download.body).toBe(fixture.attachmentContent);
  } finally {
    if (server) await server.cleanup();
    else workspace.cleanup();
  }
});

test("reinício do servidor preserva nota e anexo e invalida a sessão em memória", async ({ page }) => {
  const server = await startTestServer();
  try {
    await login(page, server.baseURL);
    await createRootNote(page);

    const title = uniqueTitle("Persistência após reinício");
    await renameCurrentNote(page, title);
    const content = `conteúdo persistente ${Date.now()}`;
    const save = waitForNoteSave(page);
    await page.locator(".tiptap-content").click();
    await page.keyboard.type(content);
    expect((await save).status()).toBe(200);

    const stamp = Date.now();
    const attachmentName = `persistente-${stamp}.txt`;
    const attachmentContent = `anexo persistente ${stamp}`;
    const upload = waitForAttachmentUpload(page);
    await page.locator(".note-actions input[type=file]").setInputFiles({
      name: attachmentName,
      mimeType: "text/plain",
      buffer: Buffer.from(attachmentContent),
    });
    const uploadResponse = await upload;
    expect(uploadResponse.status()).toBe(201);
    const attachment = await uploadResponse.json() as { id: string };
    await expect(page.locator(".attachment-row").filter({ hasText: attachmentName })).toBeVisible();

    await server.restart();
    await page.goto(server.baseURL);
    await expect(page.getByRole("heading", { name: "Core" })).toBeVisible();
    await expect(page.locator("#auth-password")).toBeVisible();
    await expect(page.locator("header.topbar")).toHaveCount(0);

    await page.getByLabel("Senha").fill(E2E_PASSWORD);
    await page.getByRole("button", { name: "Entrar" }).click();
    await expect(page.locator("header.topbar")).toBeVisible();
    await expect(page.locator(".tree-title").filter({ hasText: title })).toBeVisible();
    await clickTreeNote(page, title);
    await expect(page.locator(".tiptap-content")).toContainText(content);
    await expect(page.locator(".child-notes .child-note-title").filter({ hasText: attachmentName })).toBeVisible();

    const download = await page.evaluate(async (attachmentId) => {
      const response = await fetch(`/api/attachments/${attachmentId}/download`);
      return { status: response.status, text: await response.text() };
    }, attachment.id);
    expect(download.status).toBe(200);
    expect(download.text).toBe(attachmentContent);
  } finally {
    await server.cleanup();
  }
});
