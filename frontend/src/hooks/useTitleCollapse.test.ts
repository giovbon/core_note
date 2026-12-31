import { createRoot, createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  createKeyedTitleCollapse,
  createStaticTitleCollapse,
  persistTitleCollapsed,
  readTitleCollapsed,
} from "./useTitleCollapse";

describe("title collapse persistence", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    localStorage.clear();
  });

  it("reads and writes the established true/false format", () => {
    expect(readTitleCollapsed("missing")).toBe(false);
    persistTitleCollapsed("k", true);
    expect(localStorage.getItem("k")).toBe("true");
    expect(readTitleCollapsed("k")).toBe(true);
    persistTitleCollapsed("k", false);
    expect(localStorage.getItem("k")).toBe("false");
    expect(readTitleCollapsed("k")).toBe(false);
  });

  it("restores and toggles a static collapse key", async () => {
    localStorage.setItem("drawing-title-collapsed", "true");
    let dispose = () => {};
    const controller = createRoot((disposeRoot) => {
      dispose = disposeRoot;
      return createStaticTitleCollapse("drawing-title-collapsed");
    });
    expect(controller.collapsed()).toBe(true);
    controller.toggle();
    await vi.waitFor(() => expect(controller.collapsed()).toBe(false));
    expect(localStorage.getItem("drawing-title-collapsed")).toBe("false");
    dispose();
  });

  it("reloads and persists collapse per selected note", async () => {
    localStorage.setItem("notes-core.mindmap-title-collapsed.note-a", "true");
    localStorage.setItem("notes-core.mindmap-title-collapsed.note-b", "false");
    let dispose = () => {};
    const controller = createRoot((disposeRoot) => {
      dispose = disposeRoot;
      const [selectedId, setSelectedId] = createSignal("note-a");
      return {
        selectedId,
        setSelectedId,
        ...createKeyedTitleCollapse(() => "notes-core.mindmap-title-collapsed." + selectedId()),
      };
    });
    await vi.waitFor(() => expect(controller.collapsed()).toBe(true));
    controller.setSelectedId("note-b");
    await vi.waitFor(() => expect(controller.collapsed()).toBe(false));
    controller.setSelectedId("note-a");
    await vi.waitFor(() => expect(controller.collapsed()).toBe(true));

    controller.toggle();
    await vi.waitFor(() => expect(controller.collapsed()).toBe(false));
    expect(localStorage.getItem("notes-core.mindmap-title-collapsed.note-a")).toBe("false");
    dispose();
  });
});
