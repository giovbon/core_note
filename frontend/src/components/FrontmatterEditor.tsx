import { For, Show, createMemo, createSignal, createEffect } from "solid-js";
import { parse, stringify } from "yaml";

type Props = { noteId: string; value: Record<string, unknown>; onChange: (value: Record<string, unknown>) => void };
const printable = (value: unknown) => value == null ? "" : typeof value === "string" ? value : typeof value === "object" ? Array.isArray(value) ? value.join(", ") : stringify(value).trim() : String(value);

export default function FrontmatterEditor(props: Props) {
  const [collapsed, setCollapsed] = createSignal(false);
  createEffect(
    () => props.noteId,
    (id) => {
      try { setCollapsed(localStorage.getItem("notes-core.frontmatter-collapsed." + id) === "1"); }
      catch { setCollapsed(false); }
    },
  );
  function toggleCollapsed() {
    const next = !collapsed();
    setCollapsed(next);
    try { localStorage.setItem("notes-core.frontmatter-collapsed." + props.noteId, next ? "1" : "0"); }
    catch { /* storage unavailable */ }
  }
  const [rawMode, setRawMode] = createSignal(false);
  const [raw, setRaw] = createSignal("");
  const [error, setError] = createSignal("");
  const [newKey, setNewKey] = createSignal("");
  const [adding, setAdding] = createSignal(false);
  const entries = createMemo(() => Object.entries(props.value));
  const update = (key: string, value: unknown) => props.onChange({ ...props.value, [key]: value });
  const remove = (key: string) => { const next = { ...props.value }; delete next[key]; props.onChange(next); };
  function toggleRaw() {
    if (!rawMode()) { setRaw(stringify(props.value, { lineWidth: 0 })); setError(""); setRawMode(true); return; }
    try {
      const parsed: unknown = parse(raw());
      if (parsed != null && (typeof parsed !== "object" || Array.isArray(parsed))) throw new Error("O frontmatter precisa ser um objeto YAML.");
      props.onChange((parsed ?? {}) as Record<string, unknown>); setRawMode(false); setError("");
    } catch (e) { setError(e instanceof Error ? e.message : "YAML inválido"); }
  }
  function add() {
    const key = newKey().trim();
    if (!key || Object.prototype.hasOwnProperty.call(props.value, key)) return;
    update(key, ""); setNewKey(""); setAdding(false);
  }
  return <section class="frontmatter-panel" aria-label="Propriedades da nota">
    <header class="frontmatter-header">
      <button class="frontmatter-collapse" type="button" onClick={toggleCollapsed} aria-expanded={collapsed() ? "false" : "true"}>
        <span>{collapsed() ? "▸" : "▾"}</span><span>Propriedades</span><span class="frontmatter-count">{entries().length}</span>
      </button>
      <div class="frontmatter-actions">
        <button class="frontmatter-action" type="button" onClick={toggleRaw}>{rawMode() ? "Aplicar YAML" : "YAML"}</button>
        <Show when={!rawMode()}><button class="frontmatter-action" type="button" onClick={() => setAdding(!adding())}>+ Propriedade</button></Show>
      </div>
    </header>
    <Show when={!collapsed()}>
      <Show when={rawMode()} fallback={<>
        <Show when={adding()}>
          <form class="frontmatter-add" onSubmit={e => { e.preventDefault(); add(); }}>
            <input aria-label="Nome da propriedade" placeholder="Nome da propriedade" value={newKey()} onInput={e => setNewKey(e.currentTarget.value)} />
            <button type="submit" disabled={!newKey().trim()}>Adicionar</button><button type="button" onClick={() => setAdding(false)}>Cancelar</button>
          </form>
        </Show>
        <Show when={entries().length} fallback={<div class="frontmatter-empty">Nenhuma propriedade. Adicione tags, status, data, fonte ou outros campos.</div>}>
          <div class="frontmatter-grid"><For each={entries()}>{([key, value]) =>
            <div class="frontmatter-field"><label>{key}</label><div class="frontmatter-value">
              <Show when={typeof value === "boolean"} fallback={
                <Show when={typeof value === "number"} fallback={
                  <Show when={Array.isArray(value)} fallback={
                    <Show when={value !== null && typeof value === "object"} fallback={<input aria-label={key} value={printable(value)} onInput={e => update(key, e.currentTarget.value)} />}>
                      <textarea aria-label={key} rows={2} value={stringify(value).trim()} onInput={e => { try { update(key, parse(e.currentTarget.value)); } catch {} }} />
                    </Show>
                  }>
                    <input aria-label={key + " lista"} value={(value as unknown[]).map(printable).join(", ")} onInput={e => update(key, e.currentTarget.value.split(",").map(v => v.trim()).filter(Boolean))} />
                  </Show>
                }>
                  <input aria-label={key} type="number" value={String(value)} onInput={e => update(key, e.currentTarget.value === "" ? null : Number(e.currentTarget.value))} />
                </Show>
              }>
                <select aria-label={key} value={String(value)} onChange={e => update(key, e.currentTarget.value === "true")}><option value="true">Sim</option><option value="false">Não</option></select>
              </Show>
              <button class="frontmatter-remove" type="button" title={"Remover " + key} aria-label={"Remover " + key} onClick={() => remove(key)}>×</button>
            </div></div>
          }</For></div>
        </Show>
      </>}>
        <textarea class="frontmatter-raw" aria-label="Frontmatter YAML" spellcheck={false} value={raw()} onInput={e => { setRaw(e.currentTarget.value); setError(""); }} />
        <Show when={error()}><p class="frontmatter-error">{error()}</p></Show>
      </Show>
    </Show>
  </section>;
}
