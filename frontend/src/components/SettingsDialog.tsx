import { createSignal, onSettled } from "solid-js";
import { api } from "../api";

export default function SettingsDialog(props: { onClose: () => void }) {
  let dialog!: HTMLDialogElement;
  const [section, setSection] = createSignal<"attachments" | "export">("attachments");
  const [value, setValue] = createSignal("");
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [error, setError] = createSignal("");

  onSettled(() => {
    dialog.showModal();
    void api.settings().then(settings => setValue(String(settings.maxAttachmentMiB)))
      .catch(() => setError("Não foi possível carregar as configurações."))
      .finally(() => setLoading(false));
  });

  let pending: Promise<void> = Promise.resolve();
  let revision = 0;

  function save() {
    const limit = Number(value());
    if (!Number.isInteger(limit) || limit < 1 || limit > 1024) {
      setError("Informe um número inteiro entre 1 e 1024 MiB.");
      return;
    }
    const current = ++revision;
    setSaving(true);
    setError("");
    pending = pending.then(async () => {
      if (current !== revision) return;
      try {
        await api.updateSettings({ maxAttachmentMiB: limit });
      } catch {
        setError("Não foi possível salvar as configurações.");
      } finally {
        if (current === revision) setSaving(false);
      }
    });
  }

  return (
    <dialog ref={dialog} class="settings-dialog" aria-labelledby="settings-title"
      onCancel={(event) => { event.preventDefault(); if (!saving()) props.onClose(); }}>
      <div class="settings-layout">
        <header class="settings-header">
          <h2 id="settings-title">Configurações</h2>
          <button type="button" class="button button-ghost" aria-label="Fechar configurações"
            disabled={saving()} onClick={props.onClose}>×</button>
        </header>
        <div class="settings-body">
          <nav class="settings-sidebar" aria-label="Categorias de configurações">
            <button type="button" class="settings-tab" aria-current={section() === "attachments" ? "page" : undefined}
              onClick={() => setSection("attachments")}>Anexos</button>
            <button type="button" class="settings-tab" aria-current={section() === "export" ? "page" : undefined} onClick={() => setSection("export")}>Exportação</button>
          </nav>
          <section class="settings-content" aria-labelledby="settings-section-title">
            <h3 id="settings-section-title">{section() === "attachments" ? "Anexos" : "Exportação"}</h3>
            {section() === "attachments" && <>
            <label for="attachment-limit">Tamanho máximo por anexo (MiB)</label>
            <input id="attachment-limit" type="number" min="1" max="1024" step="1" required
              value={value()} disabled={loading()}
              onInput={event => { setValue(event.currentTarget.value); save(); }} />
            <p>Aplica-se a novos uploads, inclusive imagens inseridas nas notas. Anexos existentes não são afetados.</p>
            </>}
            {section() === "export" && <>
              <p>Exporte as notas em Markdown e os anexos em um arquivo ZIP.</p>
              <a class="button button-primary" href="/api/export" download>Baixar exportação</a>
            </>}
            {error() && <p role="alert" class="settings-error">{error()}</p>}
          </section>
        </div>
        <footer class="settings-actions">
          <span role="status">{saving() ? "Salvando…" : "Salvamento automático"}</span>
          <button type="button" class="button button-ghost" disabled={saving()} onClick={props.onClose}>Fechar</button>
        </footer>
      </div>
    </dialog>
  );
}
