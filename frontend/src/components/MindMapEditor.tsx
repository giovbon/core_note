import { onSettled, onCleanup, createSignal } from "solid-js";
import "./MindMapEditor.css";

const shortcuts = [
  ["Criar ramificação", "Tab"],
  ["Criar nó irmão", "Enter"],
  ["Criar nó pai", "Ctrl + Enter"],
  ["Editar nó", "F2"],
  ["Excluir nó", "Delete"],
  ["Abrir menu de operações", "Botão direito"],
  ["Centralizar mapa", "F1"],
] as const;

export default function MindMapEditor(props: { value: string; title: string; onChange: (value: string) => void; onError: (message: string) => void }) {
  let host!: HTMLDivElement;
  let disposed = false;
  let instance: InstanceType<typeof import("mind-elixir").default> | undefined;
  let timer: number | undefined;
  const [helpOpen, setHelpOpen] = createSignal(false);

  function save() {
    if (!instance || disposed) return;
    try { props.onChange(JSON.stringify(instance.getData())); }
    catch (error) { props.onError("Não foi possível salvar o mapa mental: " + String(error)); }
  }
  function changed() {
    // Capture after the library has finished applying the operation.
    if (timer !== undefined) window.clearTimeout(timer);
    timer = window.setTimeout(() => { timer = undefined; save(); }, 0);
  }
  async function initialize() {
    try {
      const [{ default: MindElixir }, { pt }] = await Promise.all([
        import("mind-elixir"), import("mind-elixir/i18n"),
      ]);
      await import("mind-elixir/style.css");
      if (disposed) return;
      const data = props.value.trim() ? JSON.parse(props.value) : MindElixir.new(props.title || "Mapa mental");
      if (!data || !data.nodeData || typeof data.nodeData.topic !== "string") throw new Error("Dados do mapa mental inválidos");
      instance = new MindElixir({
        el: host,
        direction: MindElixir.SIDE,
        editable: true,
        keypress: true,
        allowUndo: true,
        toolBar: true,
        contextMenu: { locale: pt },
        theme: {
          name: "Dark",
          palette: ["#7aa2f7", "#9ece6a", "#e0af68", "#bb9af7", "#7dcfff", "#f7768e"],
          cssVar: { "--main-color": "#ffffff", "--main-bgcolor": "#39435c", "--color": "#d5d9e2", "--bgcolor": "#171a21" },
        },
      });
      const initError = await instance.init(data);
      if (disposed) return;
      if (initError) throw initError;
      instance.bus.addListener("operation", changed);
      if (!props.value.trim()) save();
    } catch (error) {
      console.error("Falha ao carregar mapa mental", error);
      if (!disposed) {
        host.textContent = "Não foi possível carregar o mapa mental. Os dados existentes não foram alterados.";
        props.onError("Falha ao carregar mapa mental: " + String(error));
      }
    }
  }
  onSettled(() => { void initialize(); });
  onCleanup(() => {
    if (timer !== undefined) { window.clearTimeout(timer); save(); }
    disposed = true;
    instance?.destroy();
    instance = undefined;
  });
  return <section class="mindmap-editor">
    <div class="mindmap-toolbar">
      <div class="mindmap-help-wrap">
        <button
          class="button button-ghost button-sm mindmap-help-trigger"
          type="button"
          aria-label="Dicas do mapa mental"
          aria-expanded={helpOpen() ? "true" : "false"}
          aria-controls="mindmap-help-panel"
          onClick={() => { setHelpOpen(!helpOpen()); }}
        >
          <span class="mindmap-help-icon" aria-hidden="true">?</span>
          <span>Dicas</span>
        </button>
        {helpOpen() && (
          <aside class="mindmap-help-popover" id="mindmap-help-panel" aria-label="Dicas do mapa mental">
            <div class="mindmap-help-header">
              <div>
                <div class="mindmap-help-heading">Ajuda do mapa mental</div>
                <p>Use os atalhos abaixo para criar e organizar os nós do mapa.</p>
              </div>
              <button class="icon-button mindmap-help-close" type="button" aria-label="Fechar dicas" onClick={() => setHelpOpen(false)}>×</button>
            </div>
            <div class="mindmap-help-section">
              <span class="mindmap-help-label">Atalhos e ações</span>
              <div class="mindmap-shortcut-list">
                {shortcuts.map(([action, command]) => (
                  <div>
                    <span>{action}</span>
                    <code>{command}</code>
                  </div>
                ))}
              </div>
            </div>
            <div class="mindmap-help-foot">Selecione um nó antes de usar os atalhos. O menu de operações também abre pelo botão direito sobre o nó.</div>
          </aside>
        )}
      </div>
    </div>
    <div class="mindmap-canvas" ref={host} />
  </section>;
}
