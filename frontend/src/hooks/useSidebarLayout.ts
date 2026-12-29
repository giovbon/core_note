import { createSignal } from "solid-js";

export type SidebarMode = "notes" | "search" | "tasks" | "limbo";

export const SIDEBAR_MIN_WIDTH = 228;
export const SIDEBAR_MAX_WIDTH = 540;
const SIDEBAR_STORAGE_KEY = "notes-core.sidebar-width";
const SIDEBAR_COLLAPSED_STORAGE_KEY = "notes-core.sidebar-collapsed";
const PDF_HEADER_COLLAPSED_STORAGE_KEY = "notes-core.pdf-header-collapsed";

export function initialStoredBoolean(key: string): boolean {
  if (typeof window === "undefined") return false;
  try {
    return window.localStorage.getItem(key) === "1";
  } catch {
    // Storage can be unavailable in private contexts; use the default state.
    return false;
  }
}

export function persistStoredBoolean(key: string, value: boolean) {
  try {
    window.localStorage.setItem(key, value ? "1" : "0");
  } catch {
    // Ignore storage failures; the toggle still works for this session.
  }
}

function clampSidebarWidth(width: number): number {
  const viewport = typeof window === "undefined" ? 1280 : window.innerWidth;
  const max = Math.max(SIDEBAR_MIN_WIDTH, Math.min(SIDEBAR_MAX_WIDTH, viewport - 420));
  return Math.max(SIDEBAR_MIN_WIDTH, Math.min(width, max));
}

function initialSidebarWidth(): number {
  try {
    const stored = Number(window.localStorage.getItem(SIDEBAR_STORAGE_KEY));
    if (Number.isFinite(stored) && stored > 0) return clampSidebarWidth(stored);
  } catch {
    // Storage can be unavailable in private contexts; use the default width.
  }
  return 288;
}

function isMobileViewport(): boolean {
  if (typeof window === "undefined") return false;
  return window.matchMedia?.("(max-width: 760px)").matches ?? window.innerWidth <= 760;
}

function initialSidebarCollapsed(): boolean {
  if (!isMobileViewport()) return initialStoredBoolean(SIDEBAR_COLLAPSED_STORAGE_KEY);
  try {
    const stored = window.localStorage.getItem(`${SIDEBAR_COLLAPSED_STORAGE_KEY}.mobile`);
    return stored === null ? true : stored === "1";
  } catch {
    return true;
  }
}

function persistSidebarCollapsed(value: boolean) {
  const key = isMobileViewport() ? `${SIDEBAR_COLLAPSED_STORAGE_KEY}.mobile` : SIDEBAR_COLLAPSED_STORAGE_KEY;
  persistStoredBoolean(key, value);
}

export function createSidebarLayout() {
  const [sidebarWidth, setSidebarWidth] = createSignal(initialSidebarWidth());
  const [sidebarCollapsed, setSidebarCollapsed] = createSignal(initialSidebarCollapsed());
  const [pdfHeaderCollapsed, setPdfHeaderCollapsed] = createSignal(initialStoredBoolean(PDF_HEADER_COLLAPSED_STORAGE_KEY));

  function persistSidebarWidth() {
    try {
      window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(sidebarWidth()));
    } catch {
      // Ignore storage failures; resizing still works for this session.
    }
  }

  function startSidebarResize(event: PointerEvent) {
    if (event.button !== 0) return;
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = sidebarWidth();
    const previousCursor = document.body.style.cursor;
    const previousSelect = document.body.style.userSelect;
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
    const onMove = (moveEvent: PointerEvent) => {
      setSidebarWidth(clampSidebarWidth(startWidth + moveEvent.clientX - startX));
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      document.body.style.cursor = previousCursor;
      document.body.style.userSelect = previousSelect;
      persistSidebarWidth();
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  function handleResizerKeyDown(event: KeyboardEvent) {
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
    event.preventDefault();
    const delta = event.key === "ArrowLeft" ? -16 : 16;
    setSidebarWidth((width) => clampSidebarWidth(width + delta));
    persistSidebarWidth();
  }

  function toggleSidebar() {
    const collapsed = !sidebarCollapsed();
    setSidebarCollapsed(collapsed);
    persistSidebarCollapsed(collapsed);
  }

  function closeMobileSidebar() {
    if (!isMobileViewport()) return;
    setSidebarCollapsed(true);
    persistSidebarCollapsed(true);
  }

  function resetSidebarPreferenceForViewport() {
    setSidebarCollapsed(initialSidebarCollapsed());
  }

  function togglePdfHeader() {
    const collapsed = !pdfHeaderCollapsed();
    setPdfHeaderCollapsed(collapsed);
    persistStoredBoolean(PDF_HEADER_COLLAPSED_STORAGE_KEY, collapsed);
  }

  return {
    sidebarWidth,
    sidebarCollapsed,
    setSidebarCollapsed,
    pdfHeaderCollapsed,
    toggleSidebar,
    closeMobileSidebar,
    resetSidebarPreferenceForViewport,
    startSidebarResize,
    handleResizerKeyDown,
    togglePdfHeader,
  };
}
