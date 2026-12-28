import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import { Button, Dialog } from "./index";

describe("Dialog", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;
  let trigger: HTMLButtonElement | undefined;
  let showModal: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    showModal = vi.fn();
    HTMLDialogElement.prototype.showModal = showModal as unknown as HTMLDialogElement["showModal"];
    trigger = document.createElement("button");
    trigger.textContent = "Abrir";
    document.body.appendChild(trigger);
    trigger.focus();
  });

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
    trigger?.remove();
    trigger = undefined;
  });

  function renderDialog(props: Partial<Parameters<typeof Dialog>[0]> = {}) {
    const onClose = props.onClose ?? vi.fn();
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <Dialog
          labelledBy="test-title"
          {...props}
          onClose={onClose}
          render={(controls) => (
            <div>
              <h2 id="test-title">Diálogo de teste</h2>
              <Button variant="primary" onClick={() => controls.close()}>Fechar</Button>
            </div>
          )}
        />
      ),
      container,
    );
    return { onClose, dialog: container.querySelector("dialog")! };
  }

  it("abre como modal, anima a saída e devolve o foco ao fechar", async () => {
    const { onClose, dialog } = renderDialog();
    expect(showModal).toHaveBeenCalledTimes(1);
    expect(dialog.className).toContain("ds-dialog-center");

    dialog.querySelector("button")!.click();
    await vi.waitFor(() => expect(dialog.getAttribute("data-closing")).toBe("true"));
    expect(onClose).not.toHaveBeenCalled();

    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(document.activeElement).toBe(trigger);
  });

  it("fecha com Esc e clique no backdrop, respeitando canClose", async () => {
    const { onClose, dialog } = renderDialog();
    const cancel = new Event("cancel", { bubbles: true, cancelable: true });
    dialog.dispatchEvent(cancel);
    expect(cancel.defaultPrevented).toBe(true);
    await vi.waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));

    dispose?.();
    dispose = undefined;
    container?.remove();

    const blocked = renderDialog({ canClose: () => false });
    const blockedDialog = blocked.dialog;
    blockedDialog.dispatchEvent(new Event("cancel", { bubbles: true, cancelable: true }));
    blockedDialog.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await new Promise((resolve) => window.setTimeout(resolve, 170));
    expect(blocked.onClose).not.toHaveBeenCalled();
  });

  it("permite desativar o fechamento pelo backdrop e usa a variação de gaveta", async () => {
    const { onClose, dialog } = renderDialog({ closeOnBackdrop: false, placement: "right" });
    expect(dialog.className).toContain("ds-dialog-drawer");
    dialog.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await new Promise((resolve) => window.setTimeout(resolve, 170));
    expect(onClose).not.toHaveBeenCalled();
  });
});
