import { createSignal, For, onSettled, Show } from "solid-js";
import { api, type CaptureSuggestions } from "../api";
import { Button, Dialog } from "../ui";

export interface OrganizeTarget {
  branchId: string;
  noteId: string;
  title: string;
  parentId: string | null;
}

export default function OrganizeNoteDialog(props: {
  target: OrganizeTarget;
  onClose: () => void;
  onMove: (branchId: string, parentId: string | null) => Promise<void>;
}) {
  const [suggestions, setSuggestions] = createSignal<CaptureSuggestions | null>(null);
  const [loading, setLoading] = createSignal(true);
  const [loadError, setLoadError] = createSignal("");
  const [destination, setDestination] = createSignal<string | null>(null);
  const [chosen, setChosen] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [moveError, setMoveError] = createSignal("");
  let alive = true;
  let requestVersion = 0;

  async function loadSuggestions() {
    const version = ++requestVersion;
    setLoading(true);
    setLoadError("");
    try {
      const result = await api.organizeSuggestions(props.target.branchId);
      if (alive && version === requestVersion) setSuggestions(result);
    } catch {
      if (alive && version === requestVersion) setLoadError("Não foi possível consultar os destinos.");
    } finally {
      if (alive && version === requestVersion) setLoading(false);
    }
  }

  onSettled(() => {
    void loadSuggestions();
    return () => {
      alive = false;
      requestVersion++;
    };
  });

  async function move() {
    if (!chosen() || busy()) return;
    setBusy(true);
    setMoveError("");
    try {
      await props.onMove(props.target.branchId, destination());
      props.onClose();
    } catch (error) {
      setMoveError(error instanceof Error ? error.message : "Não foi possível mover a nota.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog labelledBy="organize-title" canClose={() => !busy()} onClose={props.onClose} render={dialog => (
      <div class="capture-panel">
        <header class="capture-header">
          <div><h2 id="organize-title" class="ds-dialog-title">Auto-organizar</h2>
          <p class="ds-dialog-subtitle">Escolha um destino para “{props.target.title}”.</p></div>
        </header>
        <Show when={!loading()} fallback={<p role="status">Analisando destinos…</p>}>
          <Show when={!loadError()} fallback={<p role="alert">{loadError()}</p>}>
            <Show when={suggestions()?.status === "ready"} fallback={<p role="status">Embedding indisponível ou em processamento. Tente novamente.</p>}>
              <fieldset class="capture-destinations">
                <legend>Destinos sugeridos</legend>
                <Show when={props.target.parentId !== null}>
                  <label class="capture-option"><input type="radio" name="organize-destination" checked={chosen() && destination() === null} onChange={() => { setDestination(null); setChosen(true); }} /><strong>Raiz</strong></label>
                </Show>
                <For each={suggestions()?.destinations ?? []}>{item => (
                  <label class="capture-option">
                    <input type="radio" name="organize-destination" checked={chosen() && destination() === item.noteId} onChange={() => { setDestination(item.noteId); setChosen(true); }} />
                    <span class="capture-option-body"><strong>{item.title}</strong><small>{item.noteCount} nota(s) parecida(s)</small><code>{item.path.join(" / ")}</code></span>
                  </label>
                )}</For>
                <Show when={!(suggestions()?.destinations.length)}><p>Nenhum destino semelhante encontrado.</p></Show>
              </fieldset>
            </Show>
          </Show>
        </Show>
        <Show when={moveError()}><p role="alert">{moveError()}</p></Show>
        <footer class="capture-actions">
          <Button variant="ghost" disabled={busy()} onClick={() => dialog.close()}>Cancelar</Button>
          <Button variant="ghost" disabled={busy() || loading()} onClick={() => { setChosen(false); void loadSuggestions(); }}>Tentar novamente</Button>
          <Button variant="primary" disabled={!chosen() || busy() || loading()} onClick={() => void move()}>{busy() ? "Movendo…" : "Mover nota"}</Button>
        </footer>
      </div>
    )} />
  );
}
