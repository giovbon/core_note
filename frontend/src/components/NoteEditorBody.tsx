import type { Accessor, Setter } from "solid-js";
import { lazy, Loading, Show } from "solid-js";
import type { Note, NoteSuggestion, ProseMirrorDocument } from "../api";
import type { TaskRevealTarget } from "../taskMarkers";
import RichTextEditor from "./RichTextEditor";
import CodeMirrorEditor from "./CodeMirrorEditor";
const DrawingEditor = lazy(() => import("./DrawingEditor"));
import SpreadsheetEditor from "./SpreadsheetEditor";
import MindMapEditor from "./MindMapEditor";
import ChildNotes from "./ChildNotes";

interface NoteEditorBodyProps {
  note: Accessor<Note | null>;
  title: Accessor<string>;
  content: Accessor<string>;
  setContent: Setter<string>;
  richDocument: Accessor<ProseMirrorDocument | null>;
  setRichDocument: Setter<ProseMirrorDocument | null>;
  taskReveal: Accessor<TaskRevealTarget | null>;
  focusEditorRequest?: number;
  drawingRevision: Accessor<number>;
  childOrderRevision: Accessor<number>;
  titleOverrides: Accessor<Record<string, string>>;
  onMarkDirty: () => void;
  onOpenNote: (id: string) => void;
  onCreateNote: (title: string) => Promise<NoteSuggestion | null>;
  onError: (message: string) => void;
}

export default function NoteEditorBody(props: NoteEditorBodyProps) {
  const {
    note, title, content, setContent, richDocument, setRichDocument,
    taskReveal, drawingRevision, childOrderRevision, titleOverrides,
    onMarkDirty, onOpenNote, onCreateNote, onError,
  } = props;
  const markDirty = onMarkDirty;
  const setMessage = onError;
  const createNoteFromLink = onCreateNote;
  const openNote = onOpenNote;
  return (
    <>
                        <Show when={note()?.type === "mindmap"} fallback={
                        <Show when={note()?.type === "spreadsheet"} fallback={
                        <Show when={note()?.type === "drawing"} fallback={
                          <Show when={note()?.type === "text"} fallback={
                          <Show when={note()?.type === "code"} fallback={
                            <textarea
                              class="content-input"
                              aria-label="Conteúdo da nota"
                              placeholder="Comece a escrever..."
                              value={content()}
                              onInput={(event) => { setContent(event.currentTarget.value); markDirty(); }}
                              spellcheck={true}
                            />
                          }>
                            <CodeMirrorEditor
                              noteId={note()?.id ?? ""}
                              title={title()}
                              value={content()}
                              codeLanguage={note()?.codeLanguage}
                              onError={setMessage}
                              onChange={(value) => { setContent(value); markDirty(); }}
                              revealTarget={taskReveal()}
                            />
                          </Show>
                        }>
                          <>
                          <RichTextEditor
                            onOpenNote={(id) => void openNote(id)}
                            onCreateNote={createNoteFromLink}
                            noteId={note()?.id ?? ""}
                            document={richDocument()}
                            text={content()}
                            onChange={(document) => { setRichDocument(document); markDirty(); }}
                            onError={(error) => setMessage(error)}
                            revealTarget={taskReveal()}
                            focusRequest={props.focusEditorRequest}
                          />
                          </>
                          </Show>
                        }>
                          <Show when={note()?.id ? `${note()!.id}:${drawingRevision()}` : undefined} keyed>{(key) => (
                            <Loading fallback={<div class="editor-loading" role="status">Carregando editor de desenho…</div>}>
                              <DrawingEditor noteId={key.slice(0, key.lastIndexOf(":"))} value={content()} onChange={(value) => { setContent(value); markDirty(); }} onError={setMessage} />
                            </Loading>
                          )}</Show>
                        </Show>
                        }>
                          <Show when={note()?.id ? `${note()!.id}:${drawingRevision()}` : undefined} keyed>{(key) => (
                            <SpreadsheetEditor value={content()} onChange={(value) => { setContent(value); markDirty(); }} />
                          )}</Show>
                        </Show>
                        }>
                          <Show when={note()?.id ? `${note()!.id}:${drawingRevision()}` : undefined} keyed>{(key) => (
                            <MindMapEditor value={content()} title={title()} onChange={(value) => { setContent(value); markDirty(); }} onError={setMessage} />
                          )}</Show>
                        </Show>
      
      <Show when={props.note()?.id ? `${props.note()!.id}:${props.childOrderRevision()}` : undefined} keyed>
        {(key) => <ChildNotes id={key.slice(0, key.lastIndexOf(":"))} titleOverrides={props.titleOverrides} onOpen={props.onOpenNote} />}
      </Show>
    </>
  );
}
