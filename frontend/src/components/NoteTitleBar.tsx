import { Show } from "solid-js";
import type { JSX } from "@solidjs/web";
import { Icon } from "./Icons";
import { IconButton } from "../ui/IconButton";
import AutoGrowTextarea from "../ui/AutoGrowTextarea";
import "./NoteTitleBar.css";

interface Props {
  title: string;
  updatedAt?: string;
  collapsed: boolean;
  onToggleCollapsed: () => void;
  onTitleInput: (value: string) => void;
  actions?: JSX.Element;
  showExpand?: boolean;
  expanded?: boolean;
  onToggleExpanded?: () => void;
}

/** Cabeçalho de título compartilhado pelos editores que ocupam toda a área
 * da nota (desenho, mapa mental e planilha). */
export default function NoteTitleBar(props: Props) {
  const collapseLabel = () => props.collapsed ? "Exibir título" : "Recolher título";
  const meta = () => props.updatedAt ? `Atualizada em ${new Date(props.updatedAt).toLocaleString("pt-BR")}` : "";

  return (
    <div class="drawing-title-bar">
      <IconButton
        label={collapseLabel()}
        aria-expanded={props.collapsed ? "false" : "true"}
        onClick={props.onToggleCollapsed}
      >
        <Icon name={props.collapsed ? "chevron-down" : "chevron-up"} size={18} />
      </IconButton>
      <Show
        when={!props.collapsed}
        fallback={<span class="drawing-title-label">{props.title}</span>}
      >
        <AutoGrowTextarea
          class="title-input"
          ariaLabel="Título da nota"
          placeholder="Sem título"
          value={props.title}
          onValueInput={props.onTitleInput}
        />
        <div class="note-meta">{meta()}</div>
      </Show>
      <Show when={props.actions}>
        <div class="drawing-title-actions">{props.actions}</div>
      </Show>
      <Show when={props.showExpand}>
        <IconButton
          label={props.expanded ? "Sair da nota cheia" : "Editar em nota cheia"}
          title={props.expanded ? "Sair da nota cheia (Esc)" : "Editar em nota cheia"}
          class="drawing-expand-button"
          aria-pressed={props.expanded ? "true" : "false"}
          onClick={() => props.onToggleExpanded?.()}
        >
          <Icon name={props.expanded ? "minimize" : "maximize"} size={18} />
        </IconButton>
      </Show>
    </div>
  );
}
