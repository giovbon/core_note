import type { Accessor } from "solid-js";
import { Icon } from "./Icons";
type SidebarMode = "notes" | "search" | "tasks" | "limbo";
interface MobileBottomNavProps { mode: Accessor<SidebarMode>; onNavigate: (mode: SidebarMode) => void; }
export default function MobileBottomNav(props: MobileBottomNavProps) {
  return (
    <nav class="mobile-bottom-nav" aria-label="Navegação principal">
      <button type="button" aria-current={props.mode() === "notes" ? "page" : undefined} onClick={() => props.onNavigate("notes")}><Icon name="file-text" size={18} /><span>Notas</span></button>
      <button type="button" aria-current={props.mode() === "search" ? "page" : undefined} onClick={() => props.onNavigate("search")}><Icon name="search" size={18} /><span>Pesquisar</span></button>
      <button type="button" aria-current={props.mode() === "tasks" ? "page" : undefined} onClick={() => props.onNavigate("tasks")}><Icon name="check" size={18} /><span>Tarefas</span></button>
      <button type="button" aria-current={props.mode() === "limbo" ? "page" : undefined} onClick={() => props.onNavigate("limbo")}><Icon name="archive" size={18} /><span>Limbo</span></button>
    </nav>
  );
}
