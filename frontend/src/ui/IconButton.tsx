import type { JSX } from "@solidjs/web";

export interface IconButtonProps {
  label: string;
  title?: string;
  size?: "sm" | "md";
  class?: string;
  disabled?: boolean;
  "aria-expanded"?: "true" | "false";
  "aria-pressed"?: "true" | "false";
  "aria-controls"?: string;
  onClick?: (event: MouseEvent) => void;
  children?: JSX.Element;
}

/** Botão apenas com ícone; exige rótulo acessível e mantém tooltip padrão. */
export function IconButton(props: IconButtonProps) {
  const classes = () =>
    `icon-button${props.size === "sm" ? " icon-button-sm" : ""}${props.class ? ` ${props.class}` : ""}`;

  return (
    <button
      type="button"
      class={classes()}
      aria-label={props.label}
      title={props.title ?? props.label}
      disabled={props.disabled}
      aria-expanded={props["aria-expanded"]}
      aria-pressed={props["aria-pressed"]}
      aria-controls={props["aria-controls"]}
      onClick={(event) => props.onClick?.(event)}
    >
      {props.children}
    </button>
  );
}
