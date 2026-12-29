import type { Accessor } from "solid-js";
import { For, Show } from "solid-js";
import type { TaskItem } from "../api";

interface TaskPanelProps {
  tasks: Accessor<TaskItem[]>;
  loading: Accessor<boolean>;
  error: Accessor<string>;
  getExcerptParts: (task: TaskItem) => { text: string; marker?: boolean }[];
  onOpenTask: (task: TaskItem) => void;
}

export default function TaskPanel(props: TaskPanelProps) {
  return (
    <div class="task-panel">
      <div class="section-caption task-panel-caption">
        <span>Marcações</span>
        <Show when={props.tasks().length > 0}>
          <span class="task-count">{props.tasks().length}</span>
        </Show>
      </div>
      <Show when={props.tasks().length > 0} fallback={
        <Show when={props.loading()} fallback={
          <Show when={props.error()} fallback={<p class="search-session-empty">Nenhuma marcação encontrada nas notas.</p>}>
            <p class="task-error" role="alert">{props.error()}</p>
          </Show>
        }>
          <div class="task-loading" role="status"><span class="search-loading-spinner" /><span>Procurando marcações…</span></div>
        </Show>
      }>
        <div class="task-list">
          <For each={props.tasks()}>{(task) => (
            <button type="button" class="task-item" title={`${task.noteTitle} — ${task.marker}:`} onClick={() => props.onOpenTask(task)}>
              <span class="task-item-heading"><span class="task-marker-badge">{task.marker}:</span><span class="task-note-title">{task.noteTitle}</span></span>
              <span class="task-excerpt"><For each={props.getExcerptParts(task)}>{(part) => part.marker ? <mark class="task-marker-highlight">{part.text}</mark> : <span>{part.text}</span>}</For></span>
            </button>
          )}</For>
        </div>
        <Show when={props.error()}>
          <p class="task-error" role="status">Não foi possível atualizar as marcações. Exibindo a última lista carregada.</p>
        </Show>
      </Show>
    </div>
  );
}
