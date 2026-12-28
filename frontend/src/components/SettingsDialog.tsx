import { createSignal, onSettled } from "solid-js";
import { api, type AppSettings } from "../api";
import { Button, Dialog, IconButton } from "../ui";
import { Icon } from "./Icons";

export default function SettingsDialog(props: { onClose: () => void; onRelatedNotesLimitChange?: () => void }) {
  const [section, setSection] = createSignal<"attachments" | "semantics" | "export">("attachments");
  const [value, setValue] = createSignal("");
  const [settings, setSettings] = createSignal<AppSettings>({
    maxAttachmentMiB: 16,
    maxRelatedNotes: 6,
    unloadSemanticWorkerWhenIdle: true,
    searchTextWeight: 60,
    searchSemanticWeight: 40,
  });
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [error, setError] = createSignal("");

  onSettled(() => {
    void api.settings().then(loaded => {
      setSettings({ ...loaded, maxRelatedNotes: loaded.maxRelatedNotes ?? 6 });
      setValue(String(loaded.maxAttachmentMiB));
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
    persist(next, () => props.onRelatedNotesLimitChange?.());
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

  const sectionTitle = () => {
    switch (section()) {
      case "attachments": return "Anexos";
      case "semantics": return "Semântica";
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
            <button type="button" class="settings-tab" aria-current={section() === "attachments" ? "page" : undefined}
              onClick={() => setSection("attachments")}>Anexos</button>
            <button type="button" class="settings-tab" aria-current={section() === "semantics" ? "page" : undefined}
              onClick={() => setSection("semantics")}>Semântica</button>
            <button type="button" class="settings-tab" aria-current={section() === "export" ? "page" : undefined} onClick={() => setSection("export")}>Exportação</button>
          </nav>
          <section class="settings-content" aria-labelledby="settings-section-title">
            <h3 id="settings-section-title">{sectionTitle()}</h3>
            {section() === "attachments" && <>
            <label for="attachment-limit">Tamanho máximo por anexo (MiB)</label>
            <input id="attachment-limit" class="ds-input" type="number" min="1" max="1024" step="1" required
              value={value()} disabled={loading()}
              onInput={event => { setValue(event.currentTarget.value); saveLimit(event.currentTarget.value); }} />
            <p>Aplica-se a novos uploads, inclusive imagens inseridas nas notas. Anexos existentes não são afetados.</p>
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
