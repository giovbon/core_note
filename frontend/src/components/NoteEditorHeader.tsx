import { Show } from "solid-js";
import type { JSX } from "@solidjs/web";
import NoteTitleBar from "./NoteTitleBar";
import AutoGrowTextarea from "../ui/AutoGrowTextarea";

interface NoteEditorHeaderProps {
  noteType: string;
  title: string;
  updatedAt?: string;
  drawingTitleCollapsed: boolean;
  mapTitleCollapsed: boolean;
  sheetTitleCollapsed: boolean;
  expanded: boolean;
  actions: JSX.Element;
  onTitleInput: (value: string) => void;
  onToggleDrawingTitle: () => void;
  onToggleMapTitle: () => void;
  onToggleSheetTitle: () => void;
  onToggleExpanded: () => void;
}

/** Cabeçalho apropriado ao tipo de editor da nota ativa. */
export default function NoteEditorHeader(props: NoteEditorHeaderProps) {
  return (
    <>
      <Show when={props.noteType === "drawing"}>
        <NoteTitleBar
          title={props.title}
          updatedAt={props.updatedAt}
          collapsed={props.drawingTitleCollapsed}
          onToggleCollapsed={props.onToggleDrawingTitle}
          onTitleInput={props.onTitleInput}
          actions={props.actions}
          showExpand
          expanded={props.expanded}
          onToggleExpanded={props.onToggleExpanded}
        />
      </Show>
      <Show when={props.noteType === "mindmap"}>
        <NoteTitleBar
          title={props.title}
          updatedAt={props.updatedAt}
          collapsed={props.mapTitleCollapsed}
          onToggleCollapsed={props.onToggleMapTitle}
          onTitleInput={props.onTitleInput}
          actions={props.actions}
          showExpand
          expanded={props.expanded}
          onToggleExpanded={props.onToggleExpanded}
        />
      </Show>
      <Show when={props.noteType === "spreadsheet"}>
        <NoteTitleBar
          title={props.title}
          updatedAt={props.updatedAt}
          collapsed={props.sheetTitleCollapsed}
          onToggleCollapsed={props.onToggleSheetTitle}
          onTitleInput={props.onTitleInput}
          actions={props.actions}
        />
      </Show>
      <Show when={props.noteType !== "drawing" && props.noteType !== "spreadsheet" && props.noteType !== "mindmap"}>
        <div class="note-header">
          <div class="note-header-info">
            <AutoGrowTextarea
              class="title-input"
              ariaLabel="Título da nota"
              placeholder="Sem título"
              value={props.title}
              onValueInput={props.onTitleInput}
            />
            <div class="note-meta">
              {props.updatedAt ? `Atualizada em ${new Date(props.updatedAt).toLocaleString("pt-BR")}` : ""}
            </div>
          </div>
          {props.actions}
        </div>
      </Show>
    </>
  );
}
