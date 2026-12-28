import type { JSX } from "@solidjs/web";

export type ButtonVariant = "primary" | "ghost" | "subtle" | "danger";

export interface ButtonProps {
  children?: JSX.Element;
  variant?: ButtonVariant;
  size?: "sm" | "md";
  type?: "button" | "submit" | "reset";
  class?: string;
  disabled?: boolean;
  title?: string;
  form?: string;
  "aria-label"?: string;
  "aria-pressed"?: "true" | "false";
  "aria-controls"?: string;
  onClick?: (event: MouseEvent) => void;
}

function variantClass(variant: ButtonVariant): string {
  switch (variant) {
    case "primary": return " button-primary";
    case "danger": return " button-ghost danger";
    case "subtle": return "";
    default: return " button-ghost";
  }
}

export function Button(props: ButtonProps) {
  const classes = () =>
    `button${props.size === "sm" ? " button-sm" : ""}${variantClass(props.variant ?? "ghost")}${props.class ? ` ${props.class}` : ""}`;

  return (
    <button
      type={props.type ?? "button"}
      class={classes()}
      disabled={props.disabled}
      title={props.title}
      form={props.form}
      aria-label={props["aria-label"]}
      aria-pressed={props["aria-pressed"]}
      aria-controls={props["aria-controls"]}
      onClick={(event) => props.onClick?.(event)}
    >
      {props.children}
    </button>
  );
}
