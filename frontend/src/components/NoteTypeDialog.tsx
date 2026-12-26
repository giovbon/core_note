import { onSettled } from "solid-js";

export default function NoteTypeDialog(props: { onClose: () => void; onChoose: (type: "text" | "code") => void }) {
  let dialog!: HTMLDialogElement;
  onSettled(() => { dialog.showModal(); });
  return (
    <dialog ref={dialog} class="settings-dialog" aria-labelledby="note-type-title"
      onCancel={(event) => { event.preventDefault(); props.onClose(); }}>
      <div class="settings-layout">
        <header class="settings-header">
          <h2 id="note-type-title">Nova nota</h2>
          <button type="button" class="button button-ghost" aria-label="Fechar" onClick={props.onClose}>×</button>
        </header>
        <section class="settings-content">
          <p>Escolha o tipo de nota:</p>
          <button type="button" class="button button-ghost" onClick={() => props.onChoose("text")}>Nota de texto</button>
          <button type="button" class="button button-ghost" onClick={() => props.onChoose("code")}>Nota de código</button>
        </section>
      </div>
    </dialog>
  );
}
