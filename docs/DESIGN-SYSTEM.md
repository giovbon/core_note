# Design system

A interface do Core é intencionalmente minimalista: um tema escuro calmo, com
poucas cores, bordas discretas e movimento curto. O design system existe para
preservar essa identidade e evitar que cada tela resolva espaçamento, foco,
diálogos e animações de um jeito diferente — sem introduzir build extra,
biblioteca de UI ou Storybook.

## Onde ficam as coisas

| Camada | Arquivo |
| --- | --- |
| Tokens (cores, espaço, tipografia, raios, sombras, movimento, z-index) | `frontend/src/styles/tokens.css` |
| Primitivos CSS (botões, foco, campos, diálogos, keyframes) | `frontend/src/styles/ui.css` |
| Estilos específicos do app | `frontend/src/styles.css` e CSS junto dos componentes |
| Componentes reutilizáveis | `frontend/src/ui/` |
| Cabeçalho de título de notas e anexos | `frontend/src/components/NoteTitleBar.tsx` |

`styles.css` importa `tokens.css` e `ui.css` no topo. Os tokens são variáveis
CSS comuns; não há etapa de geração nem dependência externa.

## Tipografia

A interface usa **Source Sans 3** empacotada localmente em
`frontend/public/fonts/source-sans-3-latin-variable.woff2` (licença OFL em
`frontend/public/fonts/SourceSans3-OFL.txt`), com fallback para fontes do
sistema.
O corpo das notas de texto usa `--text-note-font-size` (padrão `16px`, ajustável
em **Configurações → Aparência** entre `12px` e `28px`). O controle altera
apenas `.tiptap-content`; títulos das notas, código, desenhos e planilhas
mantêm seus próprios tamanhos.

## Tokens

Use sempre os tokens em CSS novo. Valores antigos em pixels podem ser migrados
aos poucos, quando o bloco for tocado.

- **Superfícies:** `--bg`, `--bg-elevated`, `--panel`, `--panel-2`, `--panel-3`
- **Texto e bordas:** `--text`, `--text-soft`, `--muted`, `--muted-2`, `--border`, `--border-strong`
- **Acento e estados:** `--accent`, `--accent-strong`, `--accent-soft`, `--accent-border`, `--danger`, `--danger-soft`, `--danger-border`, `--link`, `--warning`, `--info`, `--semantic`
- **Foco e seleção:** `--focus-color`, `--focus-ring`, `--selection`
- **Espaçamento (base 4 px):** `--space-1` (4 px) até `--space-10` (48 px)
- **Tipografia:** `--font-sans`, `--font-mono`, `--text-2xs` (10 px) até `--text-2xl` (28 px)
- **Raios:** `--radius-xs`, `--radius-sm`, `--radius`, `--radius-md`, `--radius-lg`, `--radius-xl`, `--radius-pill`
- **Sombras:** `--shadow-sm`, `--shadow`, `--shadow-lg`
- **Movimento:** `--duration-fast` (120 ms), `--duration-base` (180 ms), `--duration-slow` (240 ms), `--ease-standard`, `--ease-out`
- **Camadas:** `--z-sidebar-resizer`, `--z-inspector`, `--z-inline-toolbar`, `--z-suggestion`, `--z-menu`, `--z-toast`, `--z-expanded-note`

## Componentes

### `Button` e `IconButton`

```tsx
import { Button, IconButton } from "../ui";
import { Icon } from "./Icons";

<Button variant="primary" type="submit">Salvar</Button>
<Button variant="ghost" onClick={cancel}>Cancelar</Button>
<Button variant="danger" onClick={remove}>Excluir</Button>
<Button variant="subtle">+ Linha</Button>

<IconButton label="Fechar" onClick={close}>
  <Icon name="x" size={18} />
</IconButton>
```

- Variantes: `primary` (ação principal), `ghost` (padrão com borda),
  `danger` (destrutiva, em tom suave) e `subtle` (sem borda, para
  ferramentas compactas).
- Tamanhos: `md` (padrão, 32 px) e `sm` (28 px).
- `IconButton` exige `label`; ele vira `aria-label` e, por padrão, `title`.
- Os botões têm resposta de pressionar (`:active`), foco visível e transições
  de 120 ms. Links com aparência de botão continuam usando as classes
  `.button` e `.button-primary`/`.button-ghost`.

### `Dialog`

Todos os diálogos modais usam o primitivo nativo `<dialog>`:

```tsx
<Dialog
  labelledBy="meu-titulo"
  onClose={() => setOpen(false)}
  canClose={() => !saving()}
  render={(dialog) => (
    <>
      <h2 id="meu-titulo" class="ds-dialog-title">Título</h2>
      <p class="ds-dialog-subtitle">Descrição curta.</p>
      <Button variant="ghost" onClick={() => dialog.close()}>Fechar</Button>
    </>
  )}
/>
```

Comportamento garantido:

- abre com `showModal()`, mantendo foco preso e `Esc` capturado pelo navegador;
- clique no backdrop e `Esc` fecham, salvo quando `canClose()` retorna falso
  (por exemplo, durante um salvamento);
- a saída é animada (fade + escala para diálogos centrais; fade + deslize
  curto para gavetas laterais) antes de chamar `onClose`;
- o foco volta ao elemento que abriu o diálogo;
- `placement="right"` cria uma gaveta lateral; `--dialog-width` no CSS do
  diálogo define a largura;
- closes programáticos (inclusive após uma ação, como escolher o tipo de nota)
  usam `dialog.close(() => acao())` para respeitar a animação.

Diálogos atuais: `SettingsDialog` (central), `NoteTypeDialog` (gaveta à
direita) e `WebCaptureDialog` (central). Novos diálogos devem usar `Dialog`
em vez de montar `<dialog>` manualmente.

### Campos

Use a classe `.ds-input` em `input`, `select` e `textarea` que tenham borda
própria. Ela adiciona transição de borda e o anel de foco `--focus-ring`.
Checkboxes, radios e ranges usam `accent-color: var(--accent)` globalmente.
Campos sem borda (título e conteúdo da nota, campo de busca) mantêm o foco no
contêiner ou são ajustados no CSS do próprio componente.

### `NoteTitleBar`

Todos os tipos de nota (texto, código, desenho, mapa mental e planilha) e o
espaço de anexos compartilham `NoteTitleBar` para título, metadados,
recolher/expandir e o botão de nota cheia. A barra fica fixa no topo do
conteúdo, com borda inferior e as mesmas ações à direita. Não duplique esse
cabeçalho.

## Movimento

- Microinterações (hover, foco, pressionar): `--duration-fast` com
  `--ease-standard`.
- Entrada de painéis, diálogos, toasts e views: `--duration-base` com
  `--ease-out`.
- Gavetas laterais: `--duration-slow` com `--ease-out`.
- Saídas são mais rápidas que as entradas (`--duration-fast`) para não
  atrasar a próxima ação.
- O bloco global em `ui.css` respeita `prefers-reduced-motion: reduce`:
  animações e transições são reduzidas ao mínimo e o fechamento de diálogo
  acontece imediatamente. Indicadores de carregamento continuam girando, em
  ritmo mais lento.

Diretrizes: evite animar layout (`width`, `height`, `top`); prefira `opacity`
e `transform`. Animações devem ser perceptíveis, mas não chamar mais atenção
que o conteúdo.

## Regressão visual

Os layouts críticos são cobertos por testes visuais do Playwright em
`frontend/e2e/visual.spec.ts`, com dados fixos em um banco temporário e
viewport `1280×800`: árvore com filhos e anexos, editor de texto rico, editor
de código, diálogo de configurações, gaveta de tipo de nota, confirmação
destrutiva e captura web. Os snapshots ficam em
`frontend/e2e/visual.spec.ts-snapshots/` e usam pequena tolerância de pixels
para diferenças de antialiasing.

Atualize snapshots somente quando a mudança visual for intencional e revisada:
`cd frontend && npx playwright test e2e/visual.spec.ts --update-snapshots`.
Mudanças de snapshot devem ser commitadas junto com a alteração de CSS ou
componente que as justifica.

## Acessibilidade e consistência

- Todo controle interativo deve ter foco visível (`:focus-visible` global ou
  regra específica com `outline-offset` interno quando o controle está dentro
  de listas).
- Botões só com ícone precisam de rótulo acessível.
- Estados de carregamento e erro devem usar `role="status"` / `role="alert"`
  como os fluxos existentes.
- Textos de interface e mensagens são em português do Brasil, com frases
  curtas e consistentes (`Não foi possível ...`, `Carregando…`).
- Ao criar um componente novo, primeiro verifique se é uma variação de
  `Button`, `IconButton` ou `Dialog`. Só extraia um primitivo novo quando
  houver reutilização real em pelo menos dois lugares.
