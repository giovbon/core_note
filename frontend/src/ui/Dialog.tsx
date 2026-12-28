import { createSignal, onCleanup, onSettled } from "solid-js";
import type { JSX } from "@solidjs/web";

export interface DialogControls {
  /** Fecha com animação de saída e executa `after` (ou `onClose`) ao final. */
  close: (after?: () => void) => void;
  closing: () => boolean;
}

export interface DialogProps {
  labelledBy?: string;
  class?: string;
  placement?: "center" | "right";
  /** Fecha ao clicar fora do painel. Padrão: true. */
  closeOnBackdrop?: boolean;
  /** Permite bloquear o fechamento enquanto uma operação está em andamento. */
  canClose?: () => boolean;
  onClose: () => void;
  render: (controls: DialogControls) => JSX.Element;
}

// Deve acompanhar --duration-fast do CSS; um pequeno respiro evita cortar o
// último quadro da animação de saída.
const EXIT_DELAY_MS = 130;

function prefersReducedMotion(): boolean {
  return typeof window !== "undefined"
    && typeof window.matchMedia === "function"
    && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

/**
 * Diálogo modal nativo com comportamento único no app:
 * - abre com showModal() (foco preso e Esc capturado pelo navegador);
 * - Esc e clique no backdrop fecham, salvo quando `canClose` retorna falso;
 * - a saída é animada antes de chamar `onClose`, devolvendo o foco ao
 *   elemento que abriu o diálogo.
 */
export function Dialog(props: DialogProps) {
  let dialog!: HTMLDialogElement;
  const [closing, setClosing] = createSignal(false);
  let timer: number | undefined;
  let disposed = false;
  let finished = false;
  let previousFocus: HTMLElement | null = null;

  const allowed = () => !props.canClose || props.canClose();

  function finish(after?: () => void) {
    if (finished || disposed) return;
    finished = true;
    if (after) after();
    else props.onClose();
    if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true });
  }

  function close(after?: () => void) {
    if (finished || closing() || !allowed()) return;
    setClosing(true);
    if (prefersReducedMotion()) {
      finish(after);
      return;
    }
    timer = window.setTimeout(() => finish(after), EXIT_DELAY_MS);
  }

  const controls: DialogControls = { close, closing };

  onSettled(() => {
    previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (!dialog.open && typeof dialog.showModal === "function") dialog.showModal();
  });

  onCleanup(() => {
    disposed = true;
    if (timer !== undefined) window.clearTimeout(timer);
    if (dialog?.open && typeof dialog.close === "function") {
      try { dialog.close(); } catch { /* elemento já foi removido do DOM */ }
    }
  });

  function handleCancel(event: Event) {
    event.preventDefault();
    if (allowed()) close();
  }

  function handleClick(event: MouseEvent) {
    if (event.target === dialog && props.closeOnBackdrop !== false && allowed()) close();
  }

  return (
    <dialog
      ref={dialog}
      class={`ds-dialog ${props.placement === "right" ? "ds-dialog-drawer" : "ds-dialog-center"}${props.class ? ` ${props.class}` : ""}`}
      aria-labelledby={props.labelledBy}
      data-closing={closing() ? "true" : undefined}
      onCancel={handleCancel}
      onClick={handleClick}
    >
      {props.render(controls)}
    </dialog>
  );
}
