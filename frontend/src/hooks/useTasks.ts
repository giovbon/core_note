import { createSignal } from "solid-js";
import { api, type TaskItem } from "../api";
import type { TaskRevealTarget } from "../taskMarkers";

function taskIdentity(task: TaskItem): string {
  return JSON.stringify([task.noteId, task.marker, task.occurrence]);
}

function sameTaskPresentation(left: TaskItem, right: TaskItem): boolean {
  // updatedAt changes whenever the containing note is saved, but it is not
  // displayed by the task panel. Reuse the old object unless visible content
  // changes, so Solid's <For> can keep unchanged rows mounted.
  return left.noteTitle === right.noteTitle
    && left.marker === right.marker
    && left.excerpt === right.excerpt;
}

export function reconcileTasks(current: TaskItem[], incoming: TaskItem[]): TaskItem[] {
  if (current.length === 0 || incoming.length === 0) {
    return current.length === incoming.length ? current : incoming;
  }

  const previousByIdentity = new Map(current.map(task => [taskIdentity(task), task]));
  let sameOrderAndContent = current.length === incoming.length;

  const reconciled = incoming.map((task, index) => {
    const previous = previousByIdentity.get(taskIdentity(task));
    if (!previous || !sameTaskPresentation(previous, task)) {
      sameOrderAndContent = false;
      return task;
    }
    if (current[index] !== previous) sameOrderAndContent = false;
    return previous;
  });

  return sameOrderAndContent ? current : reconciled;
}

export function createTasks() {
  const [tasks, setTasks] = createSignal<TaskItem[]>([]);
  const [tasksLoading, setTasksLoading] = createSignal(false);
  const [tasksError, setTasksError] = createSignal("");
  const [taskReveal, setTaskReveal] = createSignal<TaskRevealTarget | null>(null);
  let taskRequest = 0;
  let taskRevealSerial = 0;

  async function loadTasks() {
    const request = ++taskRequest;
    setTasksLoading(true);
    setTasksError("");
    try {
      const result = await api.tasks();
      if (request !== taskRequest) return;
      setTasks(current => reconcileTasks(current, result));
    } catch (error) {
      if (request !== taskRequest) return;
      setTasksError(error instanceof Error ? error.message : "Falha ao carregar tarefas");
    } finally {
      if (request === taskRequest) setTasksLoading(false);
    }
  }

  function taskExcerptParts(task: TaskItem): { text: string; marker?: boolean }[] {
    const needle = `${task.marker}:`;
    const index = task.excerpt.indexOf(needle);
    if (index < 0) return [{ text: task.excerpt }];
    const parts: { text: string; marker?: boolean }[] = [];
    if (index > 0) parts.push({ text: task.excerpt.slice(0, index) });
    parts.push({ text: needle, marker: true });
    if (index + needle.length < task.excerpt.length) {
      parts.push({ text: task.excerpt.slice(index + needle.length) });
    }
    return parts;
  }

  function nextTaskReveal(task: TaskItem): TaskRevealTarget {
    return {
      key: `${Date.now()}-${++taskRevealSerial}`,
      marker: task.marker,
      occurrence: task.occurrence,
    };
  }

  return {
    tasks,
    tasksLoading,
    tasksError,
    taskReveal,
    setTaskReveal,
    loadTasks,
    taskExcerptParts,
    nextTaskReveal,
  };
}
