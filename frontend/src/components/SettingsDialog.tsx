import { createSignal, For, onSettled, Show } from "solid-js";
import {
  api,
  DEFAULT_TEXT_NOTE_FONT_SIZE,
  TEXT_NOTE_FONT_SIZE_MAX,
  TEXT_NOTE_FONT_SIZE_MIN,
  type AppSettings,
} from "../api";
import { isValidTaskMarker, normalizeTaskMarker } from "../taskMarkers";
import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";

function clampTextNoteFontSize(size: number): number {
  return Math.max(TEXT_NOTE_FONT_SIZE_MIN, Math.min(TEXT_NOTE_FONT_SIZE_MAX, Math.round(size)));
}

export default function SettingsDialog(props: {
  onClose: () => void;
  onRelatedNotesSettingsChange?: () => void;
  onTextNoteFontSizeChange?: (size: number) => void;
  onTaskMarkersChange?: () => void;
}) {
  const [section, setSection] = createSignal<"appearance" | "attachments" | "tasks" | "semantics" | "limbo" | "export">("appearance");
  const [value, setValue] = createSignal("");
  const [settings, setSettings] = createSignal<AppSettings>({
    maxAttachmentMiB: 16,
    maxRelatedNotes: 6,
    relatedMinScorePercent: 70,
    relatedScoreFloorPercent: 30,
    hybridSearchSemanticFloorPercent: 20,
    unloadSemanticWorkerWhenIdle: true,
    searchTextWeight: 60,
    searchSemanticWeight: 40,
    textNoteFontSize: DEFAULT_TEXT_NOTE_FONT_SIZE,
    taskMarkers: ["TODO"],
    limboRetentionDays: 7,
  });
  const [markerDraft, setMarkerDraft] = createSignal("");
  const [markerError, setMarkerError] = createSignal("");
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [error, setError] = createSignal("");

  onSettled(() => {
    void api.settings().then(loaded => {
      const fontSize = clampTextNoteFontSize(loaded.textNoteFontSize ?? DEFAULT_TEXT_NOTE_FONT_SIZE);
      setSettings({
        ...loaded,
        maxRelatedNotes: loaded.maxRelatedNotes ?? 6,
        relatedMinScorePercent: loaded.relatedMinScorePercent ?? 70,
        relatedScoreFloorPercent: loaded.relatedScoreFloorPercent ?? 30,
        hybridSearchSemanticFloorPercent: loaded.hybridSearchSemanticFloorPercent ?? 20,
        textNoteFontSize: fontSize,
        taskMarkers: loaded.taskMarkers ?? ["TODO"],
        limboRetentionDays: loaded.limboRetentionDays ?? 7,
      });
      setValue(String(loaded.maxAttachmentMiB));
      props.onTextNoteFontSizeChange?.(fontSize);
    })
      .catch(() => setError("Não foi possível carregar as configurações."))
      .finally(() => setLoading(false));
  });

  let pending: Promise<void> = Promise.resolve();
  let revision = 0;

  function persist(next: AppSettings, onSaved?: () => void) {
    const current = ++revision;
    setSaving(true);
    setError("");
    pending = pending.then(async () => {
      if (current !== revision) return;
      try {
        const saved = await api.updateSettings(next);
        if (current === revision) {
          setSettings(saved);
          onSaved?.();
        }
      } catch {
        if (current === revision) setError("Não foi possível salvar as configurações.");
      } finally {
        if (current === revision) setSaving(false);
      }
    });
  }

  function saveLimit(raw: string) {
    const limit = Number(raw);
    if (!Number.isInteger(limit) || limit < 1 || limit > 1024) {
      setError("Informe um número inteiro entre 1 e 1024 MiB.");
      return;
    }
    const next = { ...settings(), maxAttachmentMiB: limit };
    setSettings(next);
    persist(next);
  }

  function saveRelatedNotesLimit(raw: string) {
    const limit = Number(raw);
    if (![3, 6, 9, 12, 15].includes(limit)) return;
    const next = { ...settings(), maxRelatedNotes: limit };
    setSettings(next);
    persist(next, () => props.onRelatedNotesSettingsChange?.());
  }

  function saveRelatedMinScorePercent(raw: string) {
    const percent = Number(raw);
    if (!Number.isInteger(percent) || percent < 30 || percent > 100) return;
    const next = { ...settings(), relatedMinScorePercent: percent };
    setSettings(next);
    persist(next, () => props.onRelatedNotesSettingsChange?.());
  }

  function saveRelatedScoreFloorPercent(raw: string) {
    const percent = Number(raw);
    if (!Number.isInteger(percent) || percent < 0 || percent > 100) return;
    const next = { ...settings(), relatedScoreFloorPercent: percent };
    setSettings(next);
    persist(next, () => props.onRelatedNotesSettingsChange?.());
  }

  function saveHybridSearchSemanticFloorPercent(raw: string) {
    const percent = Number(raw);
    if (!Number.isInteger(percent) || percent < 0 || percent > 100) return;
    const next = { ...settings(), hybridSearchSemanticFloorPercent: percent };
    setSettings(next);
    persist(next);
  }

  function setUnloadWhenIdle(enabled: boolean) {
    const next = { ...settings(), unloadSemanticWorkerWhenIdle: enabled };
    setSettings(next);
    persist(next);
  }

  function setSearchTextWeight(raw: string) {
    const weight = Number(raw);
    if (!Number.isInteger(weight) || weight < 0 || weight > 100) return;
    const next = {
      ...settings(),
      searchTextWeight: weight,
      searchSemanticWeight: 100 - weight,
    };
    setSettings(next);
    persist(next);
  }

  function setTextNoteFontSize(nextSize: number) {
    const size = clampTextNoteFontSize(nextSize);
    if (size === settings().textNoteFontSize) return;
    const next = { ...settings(), textNoteFontSize: size };
    setSettings(next);
    props.onTextNoteFontSizeChange?.(size);
    persist(next);
  }

  function saveLimboRetentionDays(raw: string) {
    const days = Number(raw);
    if (!Number.isInteger(days) || days < 1 || days > 3650) {
      setError("Informe um número inteiro entre 1 e 3650 dias.");
      return;
    }
    if (days === settings().limboRetentionDays) return;
    setError("");
    const next = { ...settings(), limboRetentionDays: days };
    setSettings(next);
    persist(next);
  }

  function addTaskMarker() {
    const marker = normalizeTaskMarker(markerDraft());
    if (!marker) {
      setMarkerError("Informe uma palavra de marcação.");
      return;
    }
    if (!isValidTaskMarker(marker)) {
      setMarkerError("Use de 1 a 32 letras, números, hífen ou sublinhado, sem dois-pontos.");
      return;
    }
    if (settings().taskMarkers.includes(marker)) {
      setMarkerError(`“${marker}” já está cadastrado.`);
      return;
    }
    if (settings().taskMarkers.length >= 20) {
      setMarkerError("Cadastre no máximo 20 palavras de marcação.");
      return;
    }
    const next = { ...settings(), taskMarkers: [...settings().taskMarkers, marker] };
    setSettings(next);
    setMarkerDraft("");
    setMarkerError("");
    persist(next, () => props.onTaskMarkersChange?.());
  }

  function removeTaskMarker(marker: string) {
    const next = { ...settings(), taskMarkers: settings().taskMarkers.filter(item => item !== marker) };
    setSettings(next);
    setMarkerError("");
    persist(next, () => props.onTaskMarkersChange?.());
  }

  const sectionTitle = () => {
    switch (section()) {
      case "appearance": return "Aparência";
      case "attachments": return "Anexos";
      case "tasks": return "Tarefas";
      case "semantics": return "Semântica";
      case "limbo": return "Limbo";
      case "export": return "Exportação";
    }
  };

  return (
    <Dialog
      class="settings-dialog"
      labelledBy="settings-title"
      canClose={() => !saving()}
      onClose={props.onClose}
      render={(dialog) => (
      <div class="settings-layout">
        <header class="settings-header">
          <h2 id="settings-title" class="ds-dialog-title">Configurações</h2>
          <IconButton label="Fechar configurações" disabled={saving()} onClick={() => dialog.close()}>
            <Icon name="x" size={18} />
          </IconButton>
        </header>
        <div class="settings-body">
          <nav class="settings-sidebar" aria-label="Categorias de configurações">
            <button type="button" class="settings-tab" aria-current={section() === "appearance" ? "page" : undefined}
              onClick={() => setSection("appearance")}>Aparência</button>
            <button type="button" class="settings-tab" aria-current={section() === "attachments" ? "page" : undefined}
              onClick={() => setSection("attachments")}>Anexos</button>
            <button type="button" class="settings-tab" aria-current={section() === "tasks" ? "page" : undefined}
              onClick={() => { setSection("tasks"); setMarkerError(""); }}>Tarefas</button>
            <button type="button" class="settings-tab" aria-current={section() === "semantics" ? "page" : undefined}
              onClick={() => setSection("semantics")}>Semântica</button>
            <button type="button" class="settings-tab" aria-current={section() === "limbo" ? "page" : undefined}
              onClick={() => { setSection("limbo"); setError(""); }}>Limbo</button>
            <button type="button" class="settings-tab" aria-current={section() === "export" ? "page" : undefined} onClick={() => setSection("export")}>Exportação</button>
          </nav>
          <section class="settings-content" aria-labelledby="settings-section-title">
            <h3 id="settings-section-title">{sectionTitle()}</h3>
            {section() === "appearance" && <>
              <div class="text-size-setting">
                <div class="text-size-heading">
                  <div>
                    <label for="text-note-font-size-value">Tamanho do texto das notas</label>
                    <p>Ajusta somente o texto das notas de texto. Títulos, código, desenhos e planilhas não mudam.</p>
                  </div>
                  <output id="text-note-font-size-value" class="text-size-value" aria-live="polite">
                    {settings().textNoteFontSize} px
                  </output>
                </div>
                <div class="text-size-controls">
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label="Diminuir tamanho da fonte"
                    title="Diminuir tamanho da fonte"
                    disabled={loading() || settings().textNoteFontSize <= TEXT_NOTE_FONT_SIZE_MIN}
                    onClick={() => setTextNoteFontSize(settings().textNoteFontSize - 1)}
                  >
                    <Icon name="minus" size={14} />
                  </Button>
                  <div class="text-size-steps" aria-hidden="true">
                    {Array.from({ length: TEXT_NOTE_FONT_SIZE_MAX - TEXT_NOTE_FONT_SIZE_MIN + 1 }, (_, index) => (
                      <span class={TEXT_NOTE_FONT_SIZE_MIN + index <= settings().textNoteFontSize ? "active" : ""} />
                    ))}
                  </div>
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label="Aumentar tamanho da fonte"
                    title="Aumentar tamanho da fonte"
                    disabled={loading() || settings().textNoteFontSize >= TEXT_NOTE_FONT_SIZE_MAX}
                    onClick={() => setTextNoteFontSize(settings().textNoteFontSize + 1)}
                  >
                    <Icon name="plus" size={14} />
                  </Button>
                </div>
                <div class="text-size-preview" style={{ "font-size": `${settings().textNoteFontSize}px` }}>
                  <strong>Prévia da leitura</strong>
                  <p>Assim fica o texto das suas notas. Escolha um tamanho confortável para ler e escrever.</p>
                </div>
              </div>
            </>}
            {section() === "attachments" && <>
            <label for="attachment-limit">Tamanho máximo por anexo (MiB)</label>
            <input id="attachment-limit" class="ds-input" type="number" min="1" max="1024" step="1" required
              value={value()} disabled={loading()}
              onInput={event => { setValue(event.currentTarget.value); saveLimit(event.currentTarget.value); }} />
            <p>Aplica-se a novos uploads, inclusive imagens inseridas nas notas. Anexos existentes não são afetados.</p>
            </>}
            {section() === "tasks" && <>
              <p>
                As palavras cadastradas são encontradas nas notas de texto e de código quando aparecem em maiúsculas
                seguidas de dois-pontos, por exemplo <code>TODO:</code>. Para adicionar outra palavra, digite-a abaixo;
                os dois-pontos são automáticos.
              </p>
              <form class="task-marker-form" onSubmit={(event) => { event.preventDefault(); addTaskMarker(); }}>
                <label for="task-marker-input">Nova palavra de marcação</label>
                <div class="task-marker-input-row">
                  <input
                    id="task-marker-input"
                    type="text"
                    maxlength="33"
                    placeholder="Ex.: FIXME"
                    value={markerDraft()}
                    disabled={loading()}
                    onInput={(event) => { setMarkerDraft(event.currentTarget.value); setMarkerError(""); }}
                  />
                  <Button type="submit" variant="primary" size="sm" disabled={loading() || !markerDraft().trim()}>
                    <Icon name="plus" size={14} /> Adicionar
                  </Button>
                </div>
              </form>
              <Show when={markerError()}>
                <p role="alert" class="settings-error">{markerError()}</p>
              </Show>
              <div class="task-marker-list" aria-label="Palavras de marcação cadastradas">
                <Show when={settings().taskMarkers.length > 0} fallback={
                  <p class="task-marker-empty">Nenhuma palavra cadastrada. As tarefas não serão encontradas até adicionar uma.</p>
                }>
                  <For each={settings().taskMarkers}>
                    {(marker) => (
                      <span class="task-marker-chip">
                        <code>{marker}:</code>
                        <button
                          type="button"
                          class="task-marker-remove"
                          title={`Remover ${marker}`}
                          aria-label={`Remover marcador ${marker}`}
                          disabled={loading()}
                          onClick={() => removeTaskMarker(marker)}
                        >
                          <Icon name="x" size={12} />
                        </button>
                      </span>
                    )}
                  </For>
                </Show>
              </div>
            </>}
            {section() === "semantics" && <>
              <label for="related-notes-limit">Máximo de notas relacionadas</label>
              <select id="related-notes-limit" class="ds-input" value={String(settings().maxRelatedNotes)} disabled={loading() || saving()}
                onChange={event => saveRelatedNotesLimit(event.currentTarget.value)}>
                <option value="3">3 notas</option>
                <option value="6">6 notas (padrão)</option>
                <option value="9">9 notas</option>
                <option value="12">12 notas</option>
                <option value="15">15 notas</option>
              </select>
              <p>Define quantas notas semelhantes podem aparecer no painel de detalhes. A alteração é aplicada imediatamente.</p>
              <div class="related-similarity-settings">
                <label for="related-min-score-percent">
                  Corte relativo à melhor correspondência: {settings().relatedMinScorePercent}%
                </label>
                <input
                  class="search-weight-slider"
                  id="related-min-score-percent"
                  type="range"
                  min="30"
                  max="100"
                  step="5"
                  value={String(settings().relatedMinScorePercent)}
                  disabled={loading() || saving()}
                  onChange={event => saveRelatedMinScorePercent(event.currentTarget.value)}
                />
                <div class="search-weight-labels">
                  <span>Mais resultados</span>
                  <span>Mais precisão</span>
                </div>
                <p>Uma candidata precisa alcançar esta porcentagem do score da melhor correspondência. O padrão é 70%.</p>
              </div>
              <div class="related-similarity-settings">
                <label for="related-score-floor-percent">
                  Piso absoluto de similaridade: {settings().relatedScoreFloorPercent}%
                </label>
                <input
                  class="search-weight-slider"
                  id="related-score-floor-percent"
                  type="range"
                  min="0"
                  max="100"
                  step="5"
                  value={String(settings().relatedScoreFloorPercent)}
                  disabled={loading() || saving()}
                  onChange={event => saveRelatedScoreFloorPercent(event.currentTarget.value)}
                />
                <div class="search-weight-labels">
                  <span>Mais resultados</span>
                  <span>Mais precisão</span>
                </div>
                <p>Exige que a similaridade de cosseno alcance pelo menos este valor, independentemente do score da melhor candidata. Aplica-se às notas relacionadas, às sugestões de tags e aos destinos de captura. Em 0%, o piso absoluto fica desativado. O padrão é 30%.</p>
              </div>
              <div class="related-similarity-settings">
                <label for="hybrid-search-semantic-floor-percent">
                  Piso absoluto da busca semântica híbrida: {settings().hybridSearchSemanticFloorPercent}%
                </label>
                <input
                  class="search-weight-slider"
                  id="hybrid-search-semantic-floor-percent"
                  type="range"
                  min="0"
                  max="100"
                  step="5"
                  value={String(settings().hybridSearchSemanticFloorPercent)}
                  disabled={loading() || saving()}
                  onChange={event => saveHybridSearchSemanticFloorPercent(event.currentTarget.value)}
                />
                <div class="search-weight-labels">
                  <span>Mais resultados</span>
                  <span>Mais precisão</span>
                </div>
                <p>Define a similaridade mínima de cosseno para candidatos semânticos antes da combinação com a busca textual. O corte relativo de 60% do melhor score continua ativo. Em 0%, apenas o piso absoluto é desativado. O padrão é 20%.</p>
              </div>
              <div class="search-weight-settings">
                <label for="search-text-weight">Peso da busca textual: {settings().searchTextWeight}%</label>
                <input
                  class="search-weight-slider"
                  id="search-text-weight"
                  type="range"
                  min="0"
                  max="100"
                  step="5"
                  value={String(settings().searchTextWeight)}
                  disabled={loading() || saving()}
                  onChange={event => setSearchTextWeight(event.currentTarget.value)}
                />
                <div class="search-weight-labels">
                  <span>Textual {settings().searchTextWeight}%</span>
                  <span>Semântica {settings().searchSemanticWeight}%</span>
                </div>
                <p>Define como os resultados textuais e semanticamente semelhantes são combinados. Os pesos sempre totalizam 100%.</p>
              </div>
              <label class="settings-toggle" for="unload-semantic-worker">
                <input id="unload-semantic-worker" type="checkbox"
                  checked={settings().unloadSemanticWorkerWhenIdle} disabled={loading()}
                  onChange={event => setUnloadWhenIdle(event.currentTarget.checked)} />
                <div>
                  <strong>Descarregar o worker após ociosidade</strong>
                  <p>Ativo por padrão. Depois de 5 minutos sem indexação, o processo Rust é encerrado e libera cerca de 130 MB de RAM. A próxima edição recarrega o modelo, levando cerca de 1 segundo. Desative para manter o modelo sempre em memória.</p>
                </div>
              </label>
            </>}
            {section() === "limbo" && <>
              <label for="limbo-retention-days">Tempo de retenção no Limbo (dias)</label>
              <input
                id="limbo-retention-days"
                class="ds-input"
                type="number"
                min="1"
                max="3650"
                step="1"
                required
                value={String(settings().limboRetentionDays)}
                disabled={loading()}
                onInput={event => saveLimboRetentionDays(event.currentTarget.value)}
              />
              <p>As notas excluídas permanecem no Limbo, com sua hierarquia, por este período antes de serem apagadas definitivamente. O padrão é 7 dias.</p>
            </>}
            {section() === "export" && <>
              <p>Exporte as notas em Markdown e os anexos em um arquivo ZIP.</p>
              <a class="button button-primary" href="/api/export" download>Baixar exportação</a>
            </>}
            {error() && <p role="alert" class="settings-error">{error()}</p>}
          </section>
        </div>
        <footer class="settings-actions">
          <Button variant="ghost" disabled={saving()} onClick={() => dialog.close()}>Fechar</Button>
        </footer>
      </div>
      )}
    />
  );
}
