import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import NoteTitleBar from "./NoteTitleBar";

describe("NoteTitleBar", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("edita o título e alterna o estado recolhido", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onTitleInput = vi.fn();
    const onToggleCollapsed = vi.fn();
    const onToggleExpanded = vi.fn();
    dispose = render(
      () => (
        <NoteTitleBar
          title="Mapa"
          collapsed={false}
          onToggleCollapsed={onToggleCollapsed}
          onTitleInput={onTitleInput}
          showExpand
          expanded={false}
          onToggleExpanded={onToggleExpanded}
        />
      ),
      container,
    );

    const input = container.querySelector<HTMLInputElement>(".title-input")!;
    expect(input.value).toBe("Mapa");
    input.value = "Mapa atualizado";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    expect(onTitleInput).toHaveBeenCalledWith("Mapa atualizado");

    container.querySelector<HTMLButtonElement>('[aria-label="Recolher título"]')!.click();
    expect(onToggleCollapsed).toHaveBeenCalled();
    container.querySelector<HTMLButtonElement>('[aria-label="Editar em nota cheia"]')!.click();
    expect(onToggleExpanded).toHaveBeenCalled();
  });

  it("mostra apenas o rótulo quando recolhido", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <NoteTitleBar
          title="Planilha"
          collapsed
          onToggleCollapsed={() => {}}
          onTitleInput={() => {}}
        />
      ),
      container,
    );

    expect(container.querySelector(".title-input")).toBeNull();
    expect(container.querySelector(".drawing-title-label")?.textContent).toBe("Planilha");
    expect(container.querySelector('[aria-label="Exibir título"]')).not.toBeNull();
  });
});
