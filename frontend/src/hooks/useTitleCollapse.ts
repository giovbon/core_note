import { createEffect, createSignal } from "solid-js";

export function readTitleCollapsed(key: string): boolean {
  try {
    return localStorage.getItem(key) === "true";
  } catch {
    return false;
  }
}

export function persistTitleCollapsed(key: string, collapsed: boolean) {
  try {
    localStorage.setItem(key, String(collapsed));
  } catch {
    /* storage unavailable */
  }
}

function toggleStoredTitle(collapsed: () => boolean, setCollapsed: (value: boolean) => void, key: string) {
  const next = !collapsed();
  setCollapsed(next);
  persistTitleCollapsed(key, next);
}

/** Title collapse state stored per note id; reloads when the selected note changes. */
export function createKeyedTitleCollapse(key: () => string) {
  const [collapsed, setCollapsed] = createSignal(false);
  createEffect(() => key(), (currentKey) => {
    setCollapsed(readTitleCollapsed(currentKey));
  });
  function toggle() {
    toggleStoredTitle(collapsed, setCollapsed, key());
  }
  return { collapsed, toggle };
}

/** Title collapse state stored under a fixed key. */
export function createStaticTitleCollapse(key: string) {
  const [collapsed, setCollapsed] = createSignal(readTitleCollapsed(key));
  function toggle() {
    toggleStoredTitle(collapsed, setCollapsed, key);
  }
  return { collapsed, toggle };
}
