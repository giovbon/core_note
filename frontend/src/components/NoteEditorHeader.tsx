import type { JSX } from "@solidjs/web";
import NoteTitleBar from "./NoteTitleBar";

interface NoteEditorHeaderProps {
  noteType: string;
  title: string;
  updatedAt?: string;
  drawingTitleCollapsed: boolean;
  mapTitleCollapsed: boolean;
  sheetTitleCollapsed: boolean;
  textTitleCollapsed?: boolean;
  codeTitleCollapsed?: boolean;
  expanded: boolean;
  actions: JSX.Element;
  onTitleInput: (value: string) => void;
  onTitleEnter?: () => void;
  onToggleDrawingTitle: () => void;
  onToggleMapTitle: () => void;
  onToggleSheetTitle: () => void;
  onToggleTextTitle?: () => void;
  onToggleCodeTitle?: () => void;
  onToggleExpanded: () => void;
}

/** Cabeçalho compartilhado por todos os tipos de nota. */
export default function NoteEditorHeader(props: NoteEditorHeaderProps) {
  const collapsed = () => {
    switch (props.noteType) {
      case "drawing": return props.drawingTitleCollapsed;
      case "mindmap": return props.mapTitleCollapsed;
      case "spreadsheet": return props.sheetTitleCollapsed;
      case "code": return props.codeTitleCollapsed ?? false;
      default: return props.textTitleCollapsed ?? false;
    }
  };
  const toggleCollapsed = () => {
    switch (props.noteType) {
      case "drawing": return props.onToggleDrawingTitle;
      case "mindmap": return props.onToggleMapTitle;
      case "spreadsheet": return props.onToggleSheetTitle;
      case "code": return props.onToggleCodeTitle;
      default: return props.onToggleTextTitle;
    }
  };
  const showExpand = () => props.noteType === "drawing" || props.noteType === "mindmap";

  return (
    <NoteTitleBar
      title={props.title}
      updatedAt={props.updatedAt}
      collapsed={collapsed()}
      onToggleCollapsed={toggleCollapsed()}
      onTitleInput={props.onTitleInput}
      onTitleEnter={props.onTitleEnter}
      actions={props.actions}
      className="note-header"
      showExpand={showExpand()}
      expanded={props.expanded}
      onToggleExpanded={props.onToggleExpanded}
    />
  );
}
