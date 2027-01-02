import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { APIError, api, type Note, type TreeItem } from "./api";

const note: Note = {
  id: "note-1",
  title: "Nota",
  type: "text",
  mime: "text/plain",
  content: "conteúdo",
  documentVersion: 1,
  createdAt: "2026-12-24T12:00:00Z",
  updatedAt: "2026-12-24T12:00:00Z",
};

const treeItem: TreeItem = {
  branchId: "branch-1",
  noteId: "note-1",
  title: "Nota",
  type: "text",
  updatedAt: "2026-12-24T12:00:00Z",
  hasChildren: false,
  hasAttachments: false,
  isCloned: false,
};

function jsonResponse(body: unknown, init: { status?: number; headers?: Record<string, string> } = {}): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status: init.status ?? 200,
    headers: { "Content-Type": "application/json", ...init.headers },
  });
}

describe("api", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    fetchMock.mockReset();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("treePage envia paginação e lê total e hasMore dos cabeçalhos", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse([treeItem], {
      headers: { "X-Total-Count": "7", "X-Has-More": "true" },
    }));

    const page = await api.treePage("parent id", 50, 10, true);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0][0]).toBe("/api/tree?parentId=parent+id&limit=50&offset=10&preview=1");
    expect(page).toEqual({ items: [treeItem], total: 7, hasMore: true });
  });

  it("treePage usa a quantidade de itens quando X-Total-Count está ausente", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse([treeItem]));

    const page = await api.treePage();

    expect(page).toEqual({ items: [treeItem], total: 1, hasMore: false });
  });

  it("requestAll percorre todas as páginas até X-Has-More deixar de ser verdadeiro", async () => {
    const secondItem: TreeItem = { ...treeItem, branchId: "branch-2", noteId: "note-2", title: "Segunda" };
    fetchMock
      .mockResolvedValueOnce(jsonResponse([treeItem], { headers: { "X-Has-More": "true" } }))
      .mockResolvedValueOnce(jsonResponse([secondItem], { headers: { "X-Has-More": "false" } }));

    const items = await api.tree();

    expect(items).toEqual([treeItem, secondItem]);
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/tree?limit=200&offset=0",
      "/api/tree?limit=200&offset=200",
    ]);
  });

  it("attachmentsAt adiciona o parentId à paginação", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse([]));

    await api.attachmentsAt("parent-1");

    expect(fetchMock.mock.calls[0][0]).toBe("/api/attachments?parentId=parent-1&limit=200&offset=0");
  });

  it("updateNote envia PATCH JSON com a versão esperada", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(note));

    await api.updateNote("note-1", {
      title: "Novo título",
      content: "novo conteúdo",
      expectedUpdatedAt: "2026-12-24T12:00:00Z",
    });

    const [path, init] = fetchMock.mock.calls[0];
    expect(path).toBe("/api/notes/note-1");
    expect(init.method).toBe("PATCH");
    expect(init.credentials).toBe("same-origin");
    expect(init.headers).toMatchObject({ "Content-Type": "application/json" });
    expect(JSON.parse(init.body)).toEqual({
      title: "Novo título",
      content: "novo conteúdo",
      expectedUpdatedAt: "2026-12-24T12:00:00Z",
    });
  });

  it("persiste a linguagem escolhida para uma nota de código", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ language: "python" }));

    await expect(api.setCodeLanguage("note-1", "python")).resolves.toEqual({ language: "python" });

    const [path, init] = fetchMock.mock.calls[0];
    expect(path).toBe("/api/notes/note-1/code-language");
    expect(init.method).toBe("PUT");
    expect(JSON.parse(init.body)).toEqual({ language: "python" });
  });

  it("retorna undefined em respostas 204", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));

    await expect(api.deleteNote("note-1")).resolves.toBeUndefined();
  });

  it("limboPage consulta a árvore do Limbo com paginação", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse([treeItem], {
      headers: { "X-Total-Count": "2", "X-Has-More": "true" },
    }));

    const page = await api.limboPage("parent id", 25, 10);

    expect(fetchMock.mock.calls[0][0]).toBe("/api/limbo?parentId=parent+id&limit=25&offset=10");
    expect(page).toEqual({ items: [treeItem], total: 2, hasMore: true });
  });

  it("restoreNote envia a opção de restaurar descendentes", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ restored: 3 }));

    await expect(api.restoreNote("note-1", true)).resolves.toEqual({ restored: 3 });

    const [path, init] = fetchMock.mock.calls[0];
    expect(path).toBe("/api/notes/note-1/restore");
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body)).toEqual({ includeDescendants: true });
  });

  it("converte o envelope de erro em APIError com status, código e requestId", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(
      { error: { code: "not_found", message: "Nota não encontrada", requestId: "body-req" } },
      { status: 404, headers: { "X-Request-ID": "header-req" } },
    ));

    let caught: unknown;
    try {
      await api.note("missing");
    } catch (error) {
      caught = error;
    }

    expect(caught).toBeInstanceOf(APIError);
    const error = caught as APIError;
    expect(error.message).toBe("Nota não encontrada");
    expect(error.status).toBe(404);
    expect(error.code).toBe("not_found");
    expect(error.requestId).toBe("body-req");
  });

  it("usa o requestId do cabeçalho e mensagem padrão quando o corpo não é JSON", async () => {
    fetchMock.mockResolvedValueOnce(new Response("erro interno", {
      status: 500,
      headers: { "X-Request-ID": "header-req" },
    }));

    let caught: unknown;
    try {
      await api.note("boom");
    } catch (error) {
      caught = error;
    }

    expect(caught).toBeInstanceOf(APIError);
    const error = caught as APIError;
    expect(error.message).toBe("HTTP 500");
    expect(error.status).toBe(500);
    expect(error.code).toBeUndefined();
    expect(error.requestId).toBe("header-req");
  });

  it("dispara auth-required em 401 de rotas protegidas", async () => {
    const listener = vi.fn();
    window.addEventListener("notes-core:auth-required", listener);
    fetchMock.mockResolvedValueOnce(jsonResponse(
      { error: { code: "unauthorized", message: "Sessão expirada" } },
      { status: 401 },
    ));

    await expect(api.note("note-1")).rejects.toBeInstanceOf(APIError);
    expect(listener).toHaveBeenCalledTimes(1);
    window.removeEventListener("notes-core:auth-required", listener);
  });

  it("não dispara auth-required quando o próprio login retorna 401", async () => {
    const listener = vi.fn();
    window.addEventListener("notes-core:auth-required", listener);
    fetchMock.mockResolvedValueOnce(jsonResponse(
      { error: { code: "unauthorized", message: "Senha inválida" } },
      { status: 401 },
    ));

    await expect(api.login("errada")).rejects.toBeInstanceOf(APIError);
    expect(listener).not.toHaveBeenCalled();
    window.removeEventListener("notes-core:auth-required", listener);
  });

  it("links solicita os links de saída paginados", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse([], { headers: { "X-Has-More": "false" } }));

    await api.links("note-1");

    expect(fetchMock.mock.calls[0][0]).toBe("/api/notes/note-1/links?limit=200&offset=0");
  });

  it("search codifica operadores de filtro na query", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse([]));

    await api.search("label:status=draft");

    expect(fetchMock.mock.calls[0][0]).toBe("/api/search?q=label%3Astatus%3Ddraft");
  });

  it("updateAttribute envia PATCH parcial", async () => {
    const updated = {
      id: "tag-1", noteId: "note-1", name: "status", value: "done",
      isInheritable: true, position: 0, createdAt: "now", updatedAt: "later",
    };
    fetchMock.mockResolvedValueOnce(jsonResponse(updated));

    await api.updateAttribute("tag-1", { value: "done", isInheritable: true });

    expect(fetchMock.mock.calls[0][0]).toBe("/api/attributes/tag-1");
    expect(fetchMock.mock.calls[0][1]).toMatchObject({
      method: "PATCH",
      body: JSON.stringify({ value: "done", isInheritable: true }),
    });
  });
});
