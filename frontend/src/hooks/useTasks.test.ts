import { describe, expect, it } from "vitest";
import type { TaskItem } from "../api";
import { reconcileTasks } from "./useTasks";

function makeTask(overrides: Partial<TaskItem> = {}): TaskItem {
  return {
    noteId: "note-1",
    noteTitle: "Nota",
    noteType: "text",
    marker: "TODO",
    occurrence: 0,
    excerpt: "TODO: revisar o texto",
    updatedAt: "2026-12-29T10:00:00Z",
    ...overrides,
  };
}

describe("reconcileTasks", () => {
  it("keeps the current list and item references when only updatedAt changes", () => {
    const current = [makeTask()];
    const incoming = [makeTask({ updatedAt: "2026-12-29T10:01:00Z" })];

    const result = reconcileTasks(current, incoming);

    expect(result).toBe(current);
    expect(result[0]).toBe(current[0]);
  });

  it("replaces only the task whose displayed excerpt changed", () => {
    const unchanged = makeTask();
    const changed = makeTask({ marker: "FIXME", occurrence: 0, excerpt: "FIXME: corrigir isso" });
    const current = [unchanged, changed];
    const incoming = [
      makeTask({ updatedAt: "2026-12-29T10:01:00Z" }),
      makeTask({ marker: "FIXME", occurrence: 0, excerpt: "FIXME: corrigir aquilo" }),
    ];

    const result = reconcileTasks(current, incoming);

    expect(result).not.toBe(current);
    expect(result[0]).toBe(unchanged);
    expect(result[1]).not.toBe(changed);
    expect(result[1].excerpt).toBe("FIXME: corrigir aquilo");
  });

  it("preserves item references when the task order changes", () => {
    const first = makeTask();
    const second = makeTask({ marker: "FIXME", excerpt: "FIXME: ajustar" });

    const result = reconcileTasks([first, second], [
      makeTask({ marker: "FIXME", excerpt: "FIXME: ajustar", updatedAt: "2026-12-29T10:01:00Z" }),
      makeTask({ updatedAt: "2026-12-29T10:01:00Z" }),
    ]);

    expect(result[0]).toBe(second);
    expect(result[1]).toBe(first);
  });
});
