import { Show, type Accessor, type JSX } from "solid-js";
import { Icon } from "./Icons";

interface AppTopbarProps {
  sidebarCollapsed: Accessor<boolean>;
  searchQuery: Accessor<string>;
  busy: Accessor<boolean>;
  onToggleSidebar: () => void;
  onSearch: JSX.EventHandler<HTMLFormElement, SubmitEvent>;
  onSearchQueryChange: (value: string) => void;
  onClearSearch: () => void;
  setSearchInput: (element: HTMLInputElement) => void;
  onCaptureWeb: () => void;
  onOpenSettings: () => void;
  onNewNote: () => void;
  onLogout?: () => void;
}

export default function AppTopbar(props: AppTopbarProps) {
  return (
    <header class="topbar">
      <button
        class="icon-button sidebar-toggle"
        type="button"
        title={props.sidebarCollapsed() ? "Mostrar barra lateral" : "Recolher barra lateral"}
        aria-label={props.sidebarCollapsed() ? "Mostrar barra lateral" : "Recolher barra lateral"}
        aria-controls="workspace-sidebar"
        aria-expanded={props.sidebarCollapsed() ? "false" : "true"}
        onClick={props.onToggleSidebar}
      >
        <Icon name="panel-left" size={16} />
      </button>
      <div class="brand">
        <img class="brand-mark-img" src="/brand/core-mark.png" alt="" aria-hidden="true" />
        <img class="brand-wordmark" src="/brand/core-wordmark.png" alt="Core" />
      </div>
      <form class="search-form" onSubmit={props.onSearch}>
        <span class="search-icon"><Icon name="search" size={15} /></span>
        <input
          ref={props.setSearchInput}
          aria-label="Pesquisar notas"
          placeholder="Pesquisar notas… label:Tags=programação"
          title="Pesquisa textual ou filtros: title:termo, label:nome=valor, local-label:nome=valor, parent:id, in:id"
          value={props.searchQuery()}
          onInput={(event) => props.onSearchQueryChange(event.currentTarget.value)}
        />
        <Show when={props.searchQuery().length > 0}>
          <button class="search-clear" type="button" title="Limpar pesquisa" aria-label="Limpar pesquisa" onClick={props.onClearSearch}>
            <Icon name="x" size={13} />
          </button>
        </Show>
        <kbd>Enter</kbd>
      </form>
      <div class="topbar-actions">
        <button class="button button-ghost" type="button" onClick={props.onCaptureWeb}>Capturar web</button>
        <button class="button button-ghost" type="button" onClick={props.onOpenSettings}>
          Configurações
        </button>
        <Show when={props.onLogout}>
          <button class="button button-ghost session-logout" type="button" title="Encerrar sessão" onClick={() => void props.onLogout?.()}>
            <Icon name="log-out" size={14} /><span>Sair</span>
          </button>
        </Show>
      </div>
      <div class="mobile-topbar-actions" aria-label="Ações rápidas">
        <button class="mobile-action-button" type="button" aria-label="Nova nota" title="Nova nota" disabled={props.busy()} onClick={props.onNewNote}>
          <Icon name="plus" size={16} /><span>Nova</span>
        </button>
        <button class="mobile-action-button" type="button" aria-label="Capturar web" title="Capturar web" onClick={props.onCaptureWeb}>
          <Icon name="external" size={15} /><span>Capturar</span>
        </button>
        <button class="mobile-action-button" type="button" aria-label="Configurações" title="Configurações" onClick={props.onOpenSettings}>
          <Icon name="more" size={16} /><span>Ajustes</span>
        </button>
        <Show when={props.onLogout}>
          <button class="mobile-action-button mobile-logout" type="button" aria-label="Sair" title="Encerrar sessão" onClick={() => void props.onLogout?.()}>
            <Icon name="log-out" size={15} />
          </button>
        </Show>
      </div>
    </header>
  );
}
