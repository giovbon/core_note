import type { Accessor } from "solid-js";
import { Show } from "solid-js";
import type { TreeMenuAnchor } from "./TreeItem";
import { Icon } from "./Icons";

interface TreeContextMenuProps {
  menu: Accessor<TreeMenuAnchor | null>;
  selectedId: Accessor<string | null>;
  attachmentBusy: Accessor<boolean>;
  onClose: () => void;
  onCreateChild: (noteId: string, branchId: string) => void;
  onUpload: (noteId: string) => void;
  onOrganize?: (branchId: string, noteId: string, title: string) => void;
  onIsolate: (anchor: TreeMenuAnchor) => void;
  onCloneSelected: (noteId: string, title: string) => void;
  onUnlink: (branchId: string) => void;
  onDelete: (noteId: string, title: string) => void;
}

export default function TreeContextMenu(props: TreeContextMenuProps) {
  return (
    <Show when={props.menu()}>
      {(menu) => (
        <div class="menu-layer" onPointerDown={props.onClose}>
          <div class="context-menu" role="menu" aria-label={`Ações de ${menu().node.title}`}
            style={{
              left: `${Math.max(8, Math.min(menu().x - 212, window.innerWidth - 224))}px`,
              top: `${Math.max(8, Math.min(menu().y, window.innerHeight - 330))}px`,
            }}
            onPointerDown={(event) => event.stopPropagation()}>
            <div class="context-menu-title">{menu().node.title}</div>
            <button class="context-menu-item" type="button" role="menuitem" onClick={() => props.onCreateChild(menu().node.noteId, menu().node.branchId)}>
              <Icon name="plus" size={14} /><span>Nova subnota</span>
            </button>
            <button class="context-menu-item" type="button" role="menuitem" title="Anexar um arquivo a esta nota" disabled={props.attachmentBusy()} onClick={() => props.onUpload(menu().node.noteId)}>
              <Icon name="upload" size={14} /><span>Anexar arquivo</span>
            </button>
            <button class="context-menu-item" type="button" role="menuitem" onClick={() => props.onOrganize?.(menu().node.branchId, menu().node.noteId, menu().node.title)}>
              <Icon name="restore-tree" size={14} /><span>Auto-organizar</span>
            </button>
            <button class="context-menu-item" type="button" role="menuitem" title="Mostrar apenas esta nota e suas subnotas na árvore" onClick={() => props.onIsolate(menu())}>
              <Icon name="isolate" size={14} /><span>Isolar</span>
            </button>
            <Show when={props.selectedId() && props.selectedId() !== menu().node.noteId}>
              <div class="context-menu-divider" />
              <button class="context-menu-item" type="button" role="menuitem" title="Cria outra localização para a nota selecionada sem duplicar o conteúdo" onClick={() => props.onCloneSelected(menu().node.noteId, menu().node.title)}>
                <Icon name="link" size={14} /><span>Clonar nota selecionada aqui</span>
              </button>
            </Show>
            <Show when={menu().node.isCloned}>
              <div class="context-menu-divider" />
              <button class="context-menu-item" type="button" role="menuitem" onClick={() => props.onUnlink(menu().node.branchId)}>
                <Icon name="unlink" size={14} /><span>Desvincular desta localização</span>
              </button>
            </Show>
            <div class="context-menu-divider" />
            <button class="context-menu-item danger" type="button" role="menuitem" title="Mover a nota e suas subnotas para o Limbo" onClick={() => props.onDelete(menu().node.noteId, menu().node.title)}>
              <Icon name="trash" size={14} /><span>Excluir nota e subnotas</span>
            </button>
          </div>
        </div>
      )}
    </Show>
  );
}
