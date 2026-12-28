import { afterEach, describe, expect, it } from "vitest";
import { createSignal } from "solid-js";
import { render } from "@solidjs/web";
import FrontmatterEditor from "./FrontmatterEditor";

describe("FrontmatterEditor", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renderiza, expande e reinicia o estado ao trocar de nota sem erro reativo", async () => {
    const [noteId, setNoteId] = createSignal("note-a");
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => <FrontmatterEditor noteId={noteId()} value={{ tags: ["solid"] }} onChange={() => {}} />,
      container,
    );

    const collapse = container.querySelector<HTMLButtonElement>(".frontmatter-collapse")!;
    expect(collapse.getAttribute("aria-expanded")).toBe("false");
    collapse.click();
    await expect.poll(() => collapse.getAttribute("aria-expanded")).toBe("true");

    setNoteId("note-b");
    await expect.poll(() => collapse.getAttribute("aria-expanded")).toBe("false");
  });
});
