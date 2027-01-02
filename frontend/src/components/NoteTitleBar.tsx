import { Show } from "solid-js";
import type { JSX } from "@solidjs/web";
import { Icon } from "./Icons";
import { IconButton } from "../ui/IconButton";
import AutoGrowTextarea from "../ui/AutoGrowTextarea";
import "./NoteTitleBar.css";

interface Props {
  title: string;
  updatedAt?: string;
  /** Conteúdo personalizado para os metadados (sobrepõe `updatedAt`). */
  meta?: JSX.Element;
  collapsed?: boolean;
  onToggleCollapsed?: () => void;
  onTitleInput: (value: string) => void;
  onTitleBlur?: () => void;
  onTitleEnter?: () => void;
  titleLabel?: string;
  titlePlaceholder?: string;
  titleFieldClass?: string;
  actions?: JSX.Element;
  actionsClass?: string;
  className?: string;
  showExpand?: boolean;
  expanded?: boolean;
  onToggleExpanded?: () => void;
}

/** Cabeçalho de título compartilhado por todos os editores de nota e pelo
 * espaço de anexos, para que a barra superior seja igual em qualquer tipo. */
export default function NoteTitleBar(props: Props) {
  const collapsed = () => Boolean(props.collapsed);
  const collapseLabel = () => collapsed() ? "Exibir título" : "Recolher título";
  const defaultMeta = () => props.updatedAt
    ? `Atualizada em ${new Date(props.updatedAt).toLocaleString("pt-BR")}`
    : "";
  const classes = () => [
    "note-title-bar",
    "drawing-title-bar",
    props.className,
  ].filter(Boolean).join(" ");

  return (
    <header class={classes()}>
      <Show when={props.onToggleCollapsed}>
        <IconButton
          label={collapseLabel()}
          aria-expanded={collapsed() ? "false" : "true"}
          class="note-title-collapse-button"
          onClick={() => props.onToggleCollapsed?.()}
        >
          <Icon name={collapsed() ? "chevron-down" : "chevron-up"} size={18} />
        </IconButton>
      </Show>
      <Show
        when={!collapsed()}
        fallback={
          <span class="note-title-label drawing-title-label">{props.title}</span>
        }
      >
        <div class={`note-title-field${props.titleFieldClass ? ` ${props.titleFieldClass}` : ""}`}>
          <AutoGrowTextarea
            class="title-input"
            ariaLabel={props.titleLabel ?? "Título da nota"}
            placeholder={props.titlePlaceholder ?? "Sem título"}
            value={props.title}
            onValueInput={props.onTitleInput}
            onValueBlur={props.onTitleBlur}
            onEnter={props.onTitleEnter}
          />
        </div>
        <div class="note-meta">
          <Show when={props.meta} fallback={defaultMeta()}>
            {props.meta}
          </Show>
        </div>
      </Show>
      <Show when={props.actions}>
        <div class={`note-title-actions drawing-title-actions${props.actionsClass ? ` ${props.actionsClass}` : ""}`}>
          {props.actions}
        </div>
      </Show>
      <Show when={props.showExpand}>
        <IconButton
          label={props.expanded ? "Sair da nota cheia" : "Editar em nota cheia"}
          title={props.expanded ? "Sair da nota cheia (Esc)" : "Editar em nota cheia"}
          class="note-title-expand-button drawing-expand-button"
          aria-pressed={props.expanded ? "true" : "false"}
          onClick={() => props.onToggleExpanded?.()}
        >
          <Icon name={props.expanded ? "minimize" : "maximize"} size={18} />
        </IconButton>
      </Show>
    </header>
  );
}
