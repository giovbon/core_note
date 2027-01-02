import { createEffect } from "solid-js";

interface Props {
  class?: string;
  value: string;
  ariaLabel: string;
  placeholder?: string;
  onValueInput: (value: string) => void;
  onValueBlur?: () => void;
  onEnter?: () => void;
}

/** Campo de título de uma linha visual que cresce e quebra o texto em várias
 * linhas em vez de esconder o final. Enter não insere quebra explícita. */
export default function AutoGrowTextarea(props: Props) {
  let textarea: HTMLTextAreaElement | undefined;

  function resize() {
    const element = textarea;
    if (!element) return;
    element.style.height = "auto";
    if (element.scrollHeight > 0) element.style.height = `${element.scrollHeight}px`;
  }

  createEffect(
    () => props.value,
    () => {
      // Recalcula a altura sempre que o título vindo do estado muda de nota.
      resize();
    },
  );

  return (
    <textarea
      ref={textarea}
      class={props.class}
      aria-label={props.ariaLabel}
      placeholder={props.placeholder}
      rows={1}
      value={props.value}
      onInput={(event) => {
        resize();
        props.onValueInput(event.currentTarget.value);
      }}
      onBlur={() => props.onValueBlur?.()}
      onKeyDown={(event) => {
        if (event.key === "Enter" && !event.isComposing) {
          event.preventDefault();
          props.onEnter?.();
        }
      }}
    />
  );
}
