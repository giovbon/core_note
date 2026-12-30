import "./WebCaptureDialog.css";
import "./OrganizeNoteDialog.css";
import { createSignal, For, onSettled, Show } from "solid-js";
import { api, type CaptureSuggestions } from "../api";
import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";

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
    setSuggestions(null);
    setChosen(false);
    try {
      const result = await api.organizeSuggestions(props.target.branchId);
      if (alive && version === requestVersion) setSuggestions(result);
    } catch {
      if (alive && version === requestVersion) setLoadError("Não foi possível carregar as sugestões.");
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

  const canMove = () => suggestions()?.status === "ready"
    && chosen()
    && !busy()
    && (destination() !== props.target.parentId);

  const canChooseRoot = () => props.target.parentId !== null;

  return (
    <Dialog
      class="web-capture-dialog organize-note-dialog"
      labelledBy="organize-title"
      canClose={() => !busy()}
      onClose={props.onClose}
      render={(dialog) => (
        <div class="capture-panel organize-panel">
          <header class="capture-header">
            <div class="capture-symbol" aria-hidden="true"><Icon name="restore-tree" size={21} /></div>
            <div class="organize-heading">
              <h2 id="organize-title" class="ds-dialog-title">Auto-organizar</h2>
              <p class="ds-dialog-subtitle">Encontre um local com notas de conteúdo semelhante.</p>
            </div>
            <IconButton label="Fechar" disabled={busy()} onClick={() => dialog.close()}>
              <Icon name="x" size={18} />
            </IconButton>
          </header>

          <div class="capture-summary organize-summary">
            <strong title={props.target.title}>{props.target.title}</strong>
            <small>Nota que será organizada</small>
          </div>

          <Show when={!loading()} fallback={
            <div class="organize-status" role="status">
              <span class="spinner" aria-hidden="true" />
              <div><strong>Analisando conteúdo</strong><small>Comparando esta nota com os assuntos da sua árvore.</small></div>
            </div>
          }>
            <Show when={!loadError()} fallback={
              <div class="organize-status organize-status-error" role="alert">
                <div><strong>Não foi possível carregar as sugestões</strong><small>Tente consultar novamente.</small></div>
              </div>
            }>
              <Show when={suggestions()?.status === "empty"} fallback={
                <Show when={suggestions()?.status === "ready"} fallback={
                  <div class="organize-status organize-status-error" role="status">
                    <div><strong>Modelo semântico indisponível</strong><small>Não foi possível comparar esta nota agora. Tente novamente.</small></div>
                  </div>
                }>
                  <Show when={(suggestions()?.destinations.length ?? 0) > 0 || canChooseRoot()} fallback={
                    <div class="organize-status">
                      <div><strong>Nenhum destino semelhante encontrado</strong><small>Não há pastas com notas suficientemente parecidas. A nota pode permanecer onde está.</small></div>
                    </div>
                  }>
                    <fieldset class="capture-destinations organize-destinations">
                      <legend>Escolha um destino</legend>
                      <Show when={(suggestions()?.destinations.length ?? 0) === 0}>
                        <p class="organize-no-suggestions">Nenhuma pasta relacionada foi encontrada. A raiz está disponível como alternativa.</p>
                      </Show>
                      <Show when={canChooseRoot()}>
                        <label class="capture-option">
                          <input
                            type="radio"
                            name="organize-destination"
                            checked={chosen() && destination() === null}
                            onChange={() => { setDestination(null); setChosen(true); }}
                            disabled={busy()}
                          />
                          <span class="capture-option-body"><strong>Raiz</strong><small>Mover para fora de qualquer pasta.</small></span>
                        </label>
                      </Show>
                      <For each={suggestions()?.destinations ?? []}>
                        {(item) => (
                          <label class="capture-option">
                            <input
                              type="radio"
                              name="organize-destination"
                              checked={chosen() && destination() === item.noteId}
                              onChange={() => { setDestination(item.noteId); setChosen(true); }}
                              disabled={busy()}
                            />
                            <span class="capture-option-body">
                              <span class="capture-option-heading">
                                <strong>{item.title}</strong>
                                <small>{item.noteCount} {item.noteCount === 1 ? "nota semelhante" : "notas semelhantes"}</small>
                              </span>
                              <code>{item.path.join(" / ")}</code>
                            </span>
                          </label>
                        )}
                      </For>
                    </fieldset>
                  </Show>
                </Show>
              }>
                <div class="organize-status">
                  <div><strong>Esta nota ainda não tem conteúdo para comparar</strong><small>Adicione texto ao corpo ou tags e tente novamente. O título sozinho não é suficiente para uma sugestão confiável.</small></div>
                </div>
              </Show>
            </Show>
          </Show>

          <Show when={moveError()}>
            <p class="organize-move-error" role="alert">{moveError()}</p>
          </Show>

          <footer class="capture-actions organize-actions">
            <Button variant="ghost" disabled={busy()} onClick={() => dialog.close()}>{suggestions()?.status === "ready" && ((suggestions()?.destinations.length ?? 0) > 0 || canChooseRoot()) ? "Cancelar" : "Fechar"}</Button>
            <Show when={loadError() || suggestions()?.status === "unavailable"}>
              <Button variant="ghost" disabled={busy() || loading()} onClick={() => void loadSuggestions()}>Tentar novamente</Button>
            </Show>
            <Show when={suggestions()?.status === "ready" && ((suggestions()?.destinations.length ?? 0) > 0 || canChooseRoot())}>
              <Button variant="primary" disabled={!canMove()} onClick={() => void move()}>
                {busy() ? "Movendo…" : "Mover nota"}
              </Button>
            </Show>
          </footer>
        </div>
      )}
    />
  );
}
