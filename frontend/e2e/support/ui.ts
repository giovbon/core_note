import { expect, type APIRequestContext, type Page, type Response } from "@playwright/test";

export const PASSWORD = "e2e-password-1234";

export function uniqueTitle(prefix: string): string {
  return `${prefix} ${Date.now()}-${Math.floor(Math.random() * 100000)}`;
}

export async function login(page: Page, baseURL?: string) {
  await page.goto(baseURL ?? "/");
  await expect(page.getByRole("heading", { name: "Core" })).toBeVisible();
  await page.getByLabel("Senha").fill(PASSWORD);
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.locator("header.topbar")).toBeVisible();
}

export async function chooseNoteType(page: Page, kind: "text" | "code" = "text") {
  const label = kind === "code" ? "Código" : "Texto";
  await page.locator(".note-type-dialog").getByRole("button", { name: new RegExp(`^${label}`) }).click();
  await expect(page.locator(".title-input")).toHaveValue(kind === "code" ? "Novo código" : "Nova nota");
}

export async function createRootNote(page: Page, kind: "text" | "code" = "text") {
  await page.getByRole("button", { name: "Nova nota", exact: true }).click();
  await chooseNoteType(page, kind);
}

export function waitForNoteSave(page: Page) {
  return page.waitForResponse((response) => {
    if (response.request().method() !== "PATCH") return false;
    const path = new URL(response.url()).pathname;
    return /^\/api\/notes\/[^/]+$/.test(path);
  });
}

export async function renameCurrentNote(page: Page, title: string) {
  const save = waitForNoteSave(page);
  await page.locator(".title-input").fill(title);
  const response = await save;
  expect(response.status()).toBe(200);
  await expect(page.locator(".save-indicator")).toHaveText("Salvo");
}

export async function clickTreeNote(page: Page, title: string) {
  await page.locator(".tree-label").filter({ hasText: title }).first().click();
  await expect(page.locator(".title-input")).toHaveValue(title);
}

export function waitForAttachmentUpload(page: Page): Promise<Response> {
  return page.waitForResponse((response) => {
    return response.request().method() === "POST"
      && /\/api\/notes\/[^/]+\/attachments$/.test(new URL(response.url()).pathname);
  });
}

export async function fetchFromPage<T>(page: Page, path: string): Promise<{ status: number; body: T }> {
  return page.evaluate(async (target) => {
    const response = await fetch(target);
    const contentType = response.headers.get("content-type") ?? "";
    const body = contentType.includes("json") ? await response.json() : await response.text();
    return { status: response.status, body };
  }, path) as Promise<{ status: number; body: T }>;
}

export async function findRootNoteByTitle(request: APIRequestContext, title: string): Promise<{ noteId: string; branchId: string }> {
  const response = await request.get("/api/tree?limit=500&offset=0");
  expect(response.status()).toBe(200);
  const items = await response.json() as Array<{ noteId: string; branchId: string; title: string }>;
  const item = items.find((candidate) => candidate.title === title);
  expect(item, `nota raiz "${title}" não encontrada`).toBeTruthy();
  return item!;
}
