export interface TreeItem {
  branchId: string;
  noteId: string;
  title: string;
  type: string;
  updatedAt: string;
  deletedAt?: string;
  hasChildren: boolean;
  hasAttachments: boolean;
  isCloned: boolean;
  preview?: string;
}

export interface NoteSuggestion {
  noteId: string;
  title: string;
  type: string;
}
export interface RelatedNote {
  noteId: string;
  title: string;
  type: string;
}

export interface SuggestedTag {
  name: string;
  value: string;
  noteCount: number;
}

export interface NoteRecommendations {
  status: "ready" | "indexing" | "unavailable" | "error";
  relatedNotes: RelatedNote[];
  suggestedTags: SuggestedTag[];
  indexedNotes: number;
}

export interface CaptureDestination {
  noteId: string;
  title: string;
  path: string[];
  noteCount: number;
  score: number;
}

export interface CaptureSuggestions {
  status: "ready" | "unavailable" | "empty";
  destinations: CaptureDestination[];
  suggestedTags: SuggestedTag[];
}

export type NoteView = "list" | "grid";

export type CodeLanguage =
  | "plain" | "markdown" | "javascript" | "typescript" | "python"
  | "go" | "json" | "html" | "css" | "sql" | "yaml";

export interface YouTubeVideoProgress {
  videoId: string;
  positionSeconds: number;
  durationSeconds: number;
  updatedAt: string;
}

export interface TreePage {
  items: TreeItem[];
  total: number;
  hasMore: boolean;
}

export type ProseMirrorMark =
  | { type: "bold" | "italic" | "strike" | "code" }
  | { type: "internalLink"; attrs: { noteId: string } }
  | { type: "videoTimestamp"; attrs: { blockId: string; seconds: number } }
  | { type: "link"; attrs: { href: string; target?: string; rel?: string } };

export interface ProseMirrorNode {
  type:
    | "doc"
    | "paragraph"
    | "heading"
    | "bulletList"
    | "orderedList"
    | "listItem"
    | "taskList"
    | "taskItem"
    | "taskProgress"
    | "blockquote"
    | "codeBlock"
    | "horizontalRule"
    | "text"
    | "hardBreak"
    | "image"
    | "table" | "tableRow" | "tableCell" | "tableHeader"
    | "inlineMath" | "blockMath" | "youtubeVideo";
  attrs?: { level?: number; start?: number; language?: string | null; attachmentId?: string; alt?: string | null; title?: string | null; latex?: string; checked?: boolean; blockId?: string; videoId?: string; seconds?: number };
  content?: ProseMirrorNode[];
  text?: string;
  marks?: ProseMirrorMark[];
}

export interface ProseMirrorDocument extends ProseMirrorNode {
  type: "doc";
  content: ProseMirrorNode[];
}

type NoteContentPayload =
  | { content: string; document?: never }
  | { document: ProseMirrorDocument; content?: never };

type NoteUpdateContentPayload =
  | NoteContentPayload
  | { content?: never; document?: never };

export interface Note {
  id: string;
  title: string;
  type: string;
  mime: string;
  content: string;
  codeLanguage?: CodeLanguage;
  document?: ProseMirrorDocument | null;
  documentVersion: number;
  createdAt: string;
  updatedAt: string;
}

export interface InheritedAttribute extends Attribute {
  sourceNoteTitle: string;
}

export interface Attachment {
  id: string;
  noteId: string;
  parentId: string | null;
  sha256: string;
  fileName: string;
  mediaType: string;
  size: number;
  createdAt: string;
  position?: number;
}

export interface SearchResult {
  noteId: string;
  title: string;
  type: string;
  updatedAt: string;
  snippet: string;
}

export interface SearchHighlight {
  start: number;
  end: number;
  kind: "text" | "semantic";
}

export interface HybridSearchResult extends SearchResult {
  highlights: SearchHighlight[];
  matchType: "text" | "semantic" | "both";
  score: number;
}

export interface HybridSearchResponse {
  results: HybridSearchResult[];
  total: number;
  semanticStatus: "ready" | "unavailable" | "not_applicable";
  semanticMessage?: string;
}

export interface TaskItem {
  noteId: string;
  noteTitle: string;
  noteType: string;
  marker: string;
  occurrence: number;
  excerpt: string;
  updatedAt: string;
}

export interface Attribute {
  id: string;
  noteId: string;
  name: string;
  value: string;
  isInheritable: boolean;
  position: number;
  createdAt: string;
  updatedAt: string;
}

export type AttributeUpdate = Partial<Pick<Attribute, "name" | "value" | "isInheritable" | "position">>;

export const TEXT_NOTE_FONT_SIZE_MIN = 12;
export const TEXT_NOTE_FONT_SIZE_MAX = 28;
export const DEFAULT_TEXT_NOTE_FONT_SIZE = 16;

export interface AppSettings {
  maxAttachmentMiB: number;
  maxRelatedNotes: number;
  relatedMinScorePercent: number;
  relatedScoreFloorPercent: number;
  hybridSearchSemanticFloorPercent: number;
  unloadSemanticWorkerWhenIdle: boolean;
  searchTextWeight: number;
  searchSemanticWeight: number;
  textNoteFontSize: number;
  taskMarkers: string[];
  limboRetentionDays: number;
}

export interface AuthStatus {
  enabled: boolean;
  authenticated: boolean;
}

interface APIErrorPayload {
  error?: { code?: string; message?: string; requestId?: string };
}

export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string,
    readonly requestId?: string,
  ) {
    super(message);
    this.name = "APIError";
  }
}

function notifyUnauthorized(response: Response, path: string) {
  if (response.status === 401 && path !== "/api/auth/login" && typeof window !== "undefined") {
    window.dispatchEvent(new Event("notes-core:auth-required"));
  }
}

async function responseError(response: Response): Promise<APIError> {
  let detail = `HTTP ${response.status}`;
  let code: string | undefined;
  let requestId: string | undefined;
  try {
    const body = (await response.json()) as APIErrorPayload;
    detail = body.error?.message ?? detail;
    code = body.error?.code;
    requestId = body.error?.requestId ?? response.headers.get("X-Request-ID") ?? undefined;
  } catch {
    requestId = response.headers.get("X-Request-ID") ?? undefined;
  }
  return new APIError(detail, response.status, code, requestId);
}

async function fetchAPI(path: string, init?: RequestInit): Promise<Response> {
  const response = await fetch(path, { credentials: "same-origin", ...init });
  notifyUnauthorized(response, path);
  if (!response.ok) throw await responseError(response);
  return response;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetchAPI(path, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...init?.headers,
    },
  });
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

async function requestForm<T>(path: string, form: FormData): Promise<T> {
  const response = await fetchAPI(path, { method: "POST", body: form });
  return (await response.json()) as T;
}

interface Page<T> {
  items: T[];
  total: number;
  hasMore: boolean;
}

async function requestPage<T>(path: string): Promise<Page<T>> {
  const response = await fetchAPI(path, { headers: { "Content-Type": "application/json" } });
  const items = (await response.json()) as T[];
  const rawTotal = response.headers.get("X-Total-Count");
  const totalHeader = rawTotal === null ? Number.NaN : Number(rawTotal);
  return {
    items,
    total: Number.isFinite(totalHeader) && totalHeader >= 0 ? totalHeader : items.length,
    hasMore: response.headers.get("X-Has-More") === "true",
  };
}

// Collection endpoints are consumed page by page so every HTTP response stays
// bounded, while the existing UI continues receiving a plain array.
async function requestAll<T>(path: string): Promise<T[]> {
  const pageSize = 200;
  const items: T[] = [];
  let offset = 0;

  while (true) {
    const separator = path.includes("?") ? "&" : "?";
    const page = await requestPage<T>(`${path}${separator}limit=${pageSize}&offset=${offset}`);
    items.push(...page.items);
    if (!page.hasMore || page.items.length === 0) break;
    offset += pageSize;
  }
  return items;
}

export const api = {
  settings(): Promise<AppSettings> {
    return request<AppSettings>("/api/settings");
  },
  updateSettings(settings: AppSettings): Promise<AppSettings> {
    return request<AppSettings>("/api/settings", { method: "PUT", body: JSON.stringify(settings) });
  },
  authStatus(): Promise<AuthStatus> {
    return request<AuthStatus>("/api/auth/status");
  },
  login(password: string): Promise<void> {
    return request<void>("/api/auth/login", {
      method: "POST",
      body: JSON.stringify({ password }),
    });
  },
  logout(): Promise<void> {
    return request<void>("/api/auth/logout", { method: "POST" });
  },
  async treePage(parentId?: string, limit = 200, offset = 0, preview = false): Promise<TreePage> {
    const params = new URLSearchParams();
    if (parentId) params.set("parentId", parentId);
    params.set("limit", String(limit));
    params.set("offset", String(offset));
    if (preview) params.set("preview", "1");
    return requestPage<TreeItem>(`/api/tree?${params.toString()}`);
  },
  tree(parentId?: string): Promise<TreeItem[]> {
    const params = new URLSearchParams();
    if (parentId) params.set("parentId", parentId);
    const query = params.toString();
    return requestAll<TreeItem>(`/api/tree${query ? `?${query}` : ""}`);
  },
  youtubeProgress(noteId: string, blockId: string, videoId: string): Promise<YouTubeVideoProgress> {
    const query = new URLSearchParams({ videoId });
    return request(`/api/notes/${encodeURIComponent(noteId)}/videos/${encodeURIComponent(blockId)}/progress?${query.toString()}`);
  },
  updateYouTubeProgress(noteId: string, blockId: string, input: Pick<YouTubeVideoProgress, "videoId" | "positionSeconds" | "durationSeconds">): Promise<YouTubeVideoProgress> {
    return request(`/api/notes/${encodeURIComponent(noteId)}/videos/${encodeURIComponent(blockId)}/progress`, {
      method: "PUT",
      body: JSON.stringify(input),
    });
  },
  noteView(id: string): Promise<{ view: NoteView }> {
    return request(`/api/notes/${encodeURIComponent(id)}/view`);
  },
  setNoteView(id: string, view: NoteView): Promise<{ view: NoteView }> {
    return request(`/api/notes/${encodeURIComponent(id)}/view`, { method: "PUT", body: JSON.stringify({ view }) });
  },
  setCodeLanguage(id: string, language: CodeLanguage): Promise<{ language: CodeLanguage }> {
    return request(`/api/notes/${encodeURIComponent(id)}/code-language`, {
      method: "PUT",
      body: JSON.stringify({ language }),
    });
  },
  notePath(id: string, branchId?: string): Promise<{ noteId: string; branchId: string }[]> {
    const query = branchId ? `?branchId=${encodeURIComponent(branchId)}` : "";
    return request(`/api/notes/${encodeURIComponent(id)}/path${query}`);
  },
  note(id: string): Promise<Note> {
    return request<Note>(`/api/notes/${encodeURIComponent(id)}`);
  },
  createNote(input: {
    title: string;
    type: string;
    parentId: string | null;
    tags?: string[];
  } & NoteContentPayload): Promise<Note> {
    return request<Note>("/api/notes", {
      method: "POST",
      body: JSON.stringify(input),
    });
  },
  updateNote(id: string, input: {
    title: string;
    type?: "text" | "code";
    expectedUpdatedAt: string;
  } & NoteUpdateContentPayload): Promise<Note> {
    return request<Note>(`/api/notes/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    });
  },
  deleteNote(id: string): Promise<void> {
    return request<void>(`/api/notes/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  restoreNote(id: string, includeDescendants = false): Promise<{ restored: number }> {
    return request<{ restored: number }>(`/api/notes/${encodeURIComponent(id)}/restore`, {
      method: "POST",
      body: JSON.stringify({ includeDescendants }),
    });
  },
  permanentlyDeleteLimboNote(id: string): Promise<void> {
    return request<void>(`/api/limbo/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  async limboPage(parentId?: string, limit = 200, offset = 0): Promise<TreePage> {
    const params = new URLSearchParams();
    if (parentId) params.set("parentId", parentId);
    params.set("limit", String(limit));
    params.set("offset", String(offset));
    return requestPage<TreeItem>(`/api/limbo?${params.toString()}`);
  },
  limbo(parentId?: string): Promise<TreeItem[]> {
    const params = new URLSearchParams();
    if (parentId) params.set("parentId", parentId);
    const query = params.toString();
    return requestAll<TreeItem>(`/api/limbo${query ? `?${query}` : ""}`);
  },
  createBranch(parentId: string, childId: string): Promise<{ branchId: string; status: string }> {
    return request<{ branchId: string; status: string }>("/api/branches", {
      method: "POST",
      body: JSON.stringify({ parentId, childId }),
    });
  },
  organizeSuggestions(branchId: string): Promise<CaptureSuggestions> {
    return request<CaptureSuggestions>(`/api/branches/${encodeURIComponent(branchId)}/organize`);
  },
  updateBranch(branchId: string, parentId: string | null, position?: number): Promise<{ branchId: string; status: string }> {
    return request<{ branchId: string; status: string }>(`/api/branches/${encodeURIComponent(branchId)}`, {
      method: "PATCH",
      body: JSON.stringify({ parentId, ...(position === undefined ? {} : { position }) }),
    });
  },
  deleteBranch(branchId: string): Promise<void> {
    return request<void>(`/api/branches/${encodeURIComponent(branchId)}`, { method: "DELETE" });
  },
  attachments(noteId: string): Promise<Attachment[]> {
    return requestAll<Attachment>(`/api/notes/${encodeURIComponent(noteId)}/attachments`);
  },
  attachmentsAt(parentId: string | null): Promise<Attachment[]> {
    const query = parentId ? `?parentId=${encodeURIComponent(parentId)}` : "";
    return requestAll<Attachment>(`/api/attachments${query}`);
  },
  uploadAttachment(noteId: string, file: File): Promise<Attachment> {
    const form = new FormData();
    form.append("file", file, file.name);
    return requestForm<Attachment>(`/api/notes/${encodeURIComponent(noteId)}/attachments`, form);
  },
  uploadInlineImage(noteId: string, file: File): Promise<Attachment> {
    const form = new FormData();
    form.append("file", file, file.name);
    form.append("usage", "inline");
    return requestForm<Attachment>(`/api/notes/${encodeURIComponent(noteId)}/attachments`, form);
  },
  moveAttachment(id: string, parentId: string | null, position?: number): Promise<Attachment> {
    return request<Attachment>(`/api/attachments/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ parentId, ...(position === undefined ? {} : { position }) }),
    });
  },
  renameAttachment(id: string, fileName: string): Promise<Attachment> {
    return request<Attachment>(`/api/attachments/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ fileName }),
    });
  },
  deleteAttachment(id: string): Promise<void> {
    return request<void>(`/api/attachments/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  attachmentDownloadUrl(id: string): string {
    return `/api/attachments/${encodeURIComponent(id)}/download`;
  },
  attachmentPreviewUrl(id: string): string {
    return `/api/attachments/${encodeURIComponent(id)}/download?inline=1`;
  },
  attributes(noteId: string): Promise<Attribute[]> {
    return requestAll<Attribute>(`/api/notes/${encodeURIComponent(noteId)}/attributes`);
  },
  noteRecommendations(noteId: string): Promise<NoteRecommendations> {
    return request<NoteRecommendations>(`/api/notes/${encodeURIComponent(noteId)}/recommendations`);
  },
  captureSuggestions(input: { title: string; content?: string; document?: ProseMirrorDocument }): Promise<CaptureSuggestions> {
    return request<CaptureSuggestions>("/api/web/capture/suggestions", {
      method: "POST",
      body: JSON.stringify(input),
    });
  },
  inheritedAttributes(noteId: string): Promise<InheritedAttribute[]> {
    return requestAll<InheritedAttribute>(`/api/notes/${encodeURIComponent(noteId)}/inherited-attributes`);
  },
  createAttribute(noteId: string, input: Pick<Attribute, "name" | "value" | "isInheritable">): Promise<Attribute> {
    return request<Attribute>(`/api/notes/${encodeURIComponent(noteId)}/attributes`, {
      method: "POST",
      body: JSON.stringify(input),
    });
  },
  updateAttribute(id: string, input: AttributeUpdate): Promise<Attribute> {
    return request<Attribute>(`/api/attributes/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    });
  },
  deleteAttribute(id: string): Promise<void> {
    return request<void>(`/api/attributes/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  backlinks(id: string): Promise<SearchResult[]> {
    return requestAll<SearchResult>(`/api/notes/${encodeURIComponent(id)}/backlinks`);
  },
  links(id: string): Promise<SearchResult[]> {
    return requestAll<SearchResult>(`/api/notes/${encodeURIComponent(id)}/links`);
  },
  search(query: string): Promise<SearchResult[]> {
    return request<SearchResult[]>(`/api/search?q=${encodeURIComponent(query)}`);
  },
  hybridSearch(query: string): Promise<HybridSearchResponse> {
    return request<HybridSearchResponse>(`/api/search/hybrid?q=${encodeURIComponent(query)}`);
  },
  tasks(): Promise<TaskItem[]> {
    return request<TaskItem[]>("/api/tasks");
  },
  suggestNotes(query: string): Promise<NoteSuggestion[]> {
    return request<NoteSuggestion[]>(`/api/notes/suggest?q=${encodeURIComponent(query)}&limit=10`);
  },
};
