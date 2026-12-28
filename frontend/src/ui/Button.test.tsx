import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import { Button, IconButton } from "./index";

describe("Button e IconButton", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renderiza variantes e dispara clique", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onClick = vi.fn();
    dispose = render(
      () => (
        <div>
          <Button variant="primary" onClick={onClick}>Salvar</Button>
          <Button variant="danger">Excluir</Button>
          <IconButton label="Fechar" onClick={onClick}><span>×</span></IconButton>
        </div>
      ),
      container,
    );

    const [primary, danger] = Array.from(container.querySelectorAll<HTMLButtonElement>(".button"));
    expect(primary.className).toContain("button-primary");
    expect(primary.type).toBe("button");
    expect(danger.className).toContain("danger");

    primary.click();
    const iconButton = container.querySelector<HTMLButtonElement>(".icon-button")!;
    expect(iconButton.getAttribute("aria-label")).toBe("Fechar");
    expect(iconButton.title).toBe("Fechar");
    iconButton.click();
    expect(onClick).toHaveBeenCalledTimes(2);
  });
});
