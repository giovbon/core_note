import { onMount, onCleanup, createSignal } from "solid-js";
import "./MindMapEditor.css";

export default function MindMapEditor(props: { value: string; title: string; onChange: (value: string) => void; onError: (message: string) => void }) {
  let host!: HTMLDivElement;
  const [ready, setReady] = createSignal(false);
  let disposed = false;
  let instance: InstanceType<typeof import("mind-elixir").default> | undefined;
  let timer: number | undefined;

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
        import("mind-elixir"), import("mind-elixir/style.css"), import("mind-elixir/i18n"),
      ]);
      if (disposed) return;
      const data = props.value.trim() ? JSON.parse(props.value) : MindElixir.new(props.title || "Mapa mental");
      if (!data || !data.nodeData || typeof data.nodeData.topic !== "string") throw new Error("Dados do mapa mental inválidos");
      instance = new MindElixir({
        el: host,
        direction: MindElixir.SIDE,
        draggable: true,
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
      setReady(true);
      instance.bus.addListener("operation", changed);
      instance.bus.addListener("expandNode", changed);
      if (!props.value.trim()) save();
    } catch (error) {
      console.error("Falha ao carregar mapa mental", error);
      if (!disposed) {
        host.textContent = "Não foi possível carregar o mapa mental. Os dados existentes não foram alterados.";
        props.onError("Falha ao carregar mapa mental: " + String(error));
      }
    }
  }
  async function addBranch() {
    if (!instance || !ready()) return;
    try {
      const target = instance.currentNode ?? instance.findEle(instance.nodeData.id);
      if (!target) return;
      await instance.addChild(target);
      changed();
    } catch (error) {
      props.onError("Não foi possível criar a ramificação: " + String(error));
    }
  }
  onMount(() => { void initialize(); });
  onCleanup(() => {
    if (timer !== undefined) { window.clearTimeout(timer); save(); }
    disposed = true;
    instance?.destroy();
    instance = undefined;
  });
  return <section class="mindmap-editor"><div class="mindmap-toolbar"><button type="button" disabled={!ready()} onMouseDown={(e) => e.preventDefault()} onClick={() => void addBranch()}>+ Ramificação</button><small>Selecione um nó para adicionar um filho · Tab</small></div><div class="mindmap-canvas" ref={host} /></section>;
}
