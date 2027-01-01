# Formato de documento v5

## Objetivo

O conteúdo rico das notas usa JSON compatível com o modelo de documentos do ProseMirror, formato nativo utilizado pelo TipTap. A aplicação não persiste HTML como fonte de verdade.

O formato fica armazenado em `notes.document_json`. A coluna `notes.document_version` identifica a versão do schema da aplicação. A versão atual é **5**. Documentos ricos já gravados nas versões 1, 2, 3 e 4 continuam válidos e não são regravados automaticamente; uma nova gravação passa a usar v5.

## Compatibilidade com notas existentes

Notas criadas antes deste formato continuam com `document_json = NULL` e preservam integralmente o texto em `notes.content`. Nenhuma conversão automática é executada durante a migration.

Para notas ricas:
- `document_json` contém o documento ProseMirror serializado.
- `document_version` contém a versão do schema.
- `content` contém uma projeção de texto simples derivada do documento, usada pela pesquisa FTS5 e por consumidores legados.
- A projeção não substitui o JSON e não deve ser usada para reconstruir a formatação.

Quando um cliente envia `content` em uma atualização, a nota volta explicitamente ao modo texto simples e `document_json` é limpo. Atualizações que alteram somente título ou tipo preservam o documento rico. Para salvar conteúdo rico, o cliente envia `document`, não `content`.

## Estrutura v5

A raiz segue o JSON de ProseMirror:

```json
{
  "type": "doc",
  "content": [
    {
      "type": "heading",
      "attrs": { "level": 2 },
      "content": [
        { "type": "text", "text": "Título", "marks": [{ "type": "bold" }] }
      ]
    },
    {
      "type": "paragraph",
      "content": [
        { "type": "text", "text": "Texto comum com " },
        { "type": "text", "text": "ênfase", "marks": [{ "type": "italic" }] }
      ]
    },
    {
      "type": "bulletList",
      "content": [
        {
          "type": "listItem",
          "content": [
            { "type": "paragraph", "content": [{ "type": "text", "text": "Item" }] }
          ]
        }
      ]
    },
    {
      "type": "codeBlock",
      "attrs": { "language": "go" },
      "content": [{ "type": "text", "text": "fmt.Println(\"Olá\")" }]
    }
  ]
}
```

## Nós e marcas permitidos

| Categoria | Tipos |
|---|---|
| Raiz | `doc` |
| Blocos | `paragraph`, `heading`, `bulletList`, `orderedList`, `listItem`, `taskList`, `taskItem`, `taskProgress`, `blockquote`, `codeBlock`, `horizontalRule` |
| Inline | `text`, `hardBreak`, `inlineMath` |
| Blocos matemáticos | `blockMath` |
| Marcas de texto | `bold`, `italic`, `strike`, `code`, `internalLink`, `videoTimestamp` |

Atributos permitidos:
- `heading.level`: inteiro entre 1 e 6.
- `orderedList.start`: inteiro positivo.
- `taskItem.checked`: booleano que informa se a tarefa está concluída.
- `codeBlock.language`: string opcional de até 40 bytes.
- `inlineMath.latex` e `blockMath.latex`: expressão LaTeX não vazia de até 16 KiB. `youtubeVideo.blockId` é um ID hexadecimal de 32 caracteres e `youtubeVideo.videoId` é um ID do YouTube de 11 caracteres. Fórmulas em linha só aparecem dentro de parágrafos/títulos; equações em bloco ocupam um bloco independente.

As expressões estruturais seguem o StarterKit do TipTap: o documento contém blocos; parágrafos e títulos contêm nós inline; listas contêm itens; itens e citações contêm blocos; blocos de código contêm somente texto sem marcas.


## Vídeos do YouTube e marcadores de tempo

O comando `/youtube` insere o nó de bloco `youtubeVideo`, com `attrs.blockId` (ID hexadecimal de 32 caracteres) e `attrs.videoId` (ID do YouTube de 11 caracteres). O player e seu progresso não são armazenados como HTML: o bloco faz parte do JSON da nota, enquanto a posição assistida é persistida separadamente em `note_video_progress`.

A marca `videoTimestamp` possui `attrs.blockId` e `attrs.seconds`. O bloco deve corresponder ao vídeo incorporado mais próximo anteriormente no documento. Escrever `[3:06]` ou `[1:03:06]` depois do bloco cria essa marca automaticamente. A projeção de texto mantém o horário visível e não inclui dados técnicos do player.

## Progresso das tarefas

Digite `/progress` no menu de comandos para inserir uma barra visual de progresso. A barra conta todos os nós `taskItem` existentes no documento da nota atual (incluindo listas separadas e listas aninhadas), considera concluídas as tarefas com `checked: true` e atualiza automaticamente ao marcar/desmarcar, adicionar ou remover tarefas. O percentual é calculado como tarefas concluídas dividido pelo total; uma nota sem tarefas mostra 0% e a mensagem de que não há tarefas. O nó `taskProgress` não guarda uma contagem própria: os valores são derivados do documento, evitando progresso desatualizado. Use o botão `×` no cabeçalho do bloco para removê-lo da nota.

## Fórmulas matemáticas

O editor usa os nós `inlineMath` e `blockMath` para armazenar somente a expressão LaTeX, nunca o HTML renderizado. KaTeX desenha a fórmula no editor e o usuário pode clicar nela para abrir novamente o editor da expressão.

- Digite `/math` para inserir uma fórmula no fluxo do parágrafo.
- Digite `/equation` para inserir uma equação em bloco, destacada em sua própria linha.
- No diálogo, edite o LaTeX e confira a prévia antes de confirmar.
- A expressão é preservada no JSON e também entra na projeção textual de `content` para pesquisa e compatibilidade.

Exemplo:

```json
{
  "type": "doc",
  "content": [
    {
      "type": "paragraph",
      "content": [
        { "type": "text", "text": "A energia é " },
        { "type": "inlineMath", "attrs": { "latex": "E=mc^2" } },
        { "type": "text", "text": "." }
      ]
    },
    {
      "type": "blockMath",
      "attrs": { "latex": "\\int_0^1 x^2 \\, dx = \\frac{1}{3}" }
    }
  ]
}
```

## Limites e validação

A API valida o documento antes de persistir:
- JSON de até 4 MiB.
- Profundidade máxima de 32 níveis.
- Máximo de 10.000 nós.
- Apenas tipos, campos e atributos explicitamente permitidos.
- Nível de título, início de lista e linguagem de código são validados.
- HTML arbitrário, nós desconhecidos, marcas desconhecidas e atributos não reconhecidos são rejeitados.

O frontend renderiza e edita a estrutura por meio do schema do TipTap 3, nunca inserindo HTML arbitrário vindo do banco. O StarterKit é configurado com `link` e `underline` desativados para manter a saída dentro do subconjunto aceito pela API v1. Links internos usam a marca `internalLink` com `attrs.noteId` (ID hexadecimal de 32 caracteres). Links externos, tabelas, imagens e anexos permanecem fora do escopo.

## Contrato HTTP

`GET /api/notes/{id}` retorna os campos legados `content` e `documentVersion`, e inclui `document` quando a nota usa o formato rico.

Para criar ou atualizar uma nota rica, envie `document` como objeto JSON. Não envie `content` junto com `document` na mesma operação. O campo `content` retornado pela API será a projeção textual para pesquisa e compatibilidade.

Exemplo de atualização:

```json
{
  "document": {
    "type": "doc",
    "content": [
      { "type": "paragraph", "content": [{ "type": "text", "text": "Primeira nota rica" }] }
    ]
  },
  "expectedUpdatedAt": "2026-12-21T12:00:00Z"
}
```

## Links internos

Digite `[[` no editor para abrir o seletor de notas; o texto digitado após `[[` filtra pelo título via `GET /api/notes/suggest`. Setas navegam, Enter/Tab confirmam e Esc fecha. O trecho `[[consulta` é substituído pelo título do destino com a marca `internalLink`. O seletor abre logo abaixo do cursor e se ajusta à altura real da lista. Quando há um trecho de texto selecionado, o editor mostra uma barra de formatação inline flutuante; o botão de link aplica a marca a esse texto usando o mesmo seletor. Ctrl/Cmd + clique ou clique simples abre o destino. Backlinks são calculados a partir dos documentos salvos pelo endpoint paginado `GET /api/notes/{id}/backlinks`; o painel pode ser atualizado manualmente. Links para notas excluídas podem permanecer no documento. Ao renomear uma nota, o serviço reescreve o texto dos trechos com marca `internalLink` que apontam para o novo ID e atualiza a projeção `content` das notas afetadas.

## Entrada e renderização de conteúdo

O editor renderiza documentos pelo schema do ProseMirror, não como HTML arbitrário. A colagem aceita somente texto simples (quebras de linha viram parágrafos); HTML e arquivos da área de transferência não são importados. Fórmulas são inseridas pelo comando `/math` (em linha) ou `/equation` (em bloco), usando LaTeX. Clique em uma fórmula existente para editar sua expressão. Listas de tarefas são inseridas por `/tasks` ou reconhecidas a partir de Markdown `- [ ]` e `- [x]`. Barras de progresso são inseridas por `/progress` e contam somente tarefas da nota atual. O arraste de conteúdo externo para o editor é ignorado. Links internos são marcas com ID validado, não URLs fornecidas pelo documento. Notas de código são exibidas como texto pelo CodeMirror.

A API valida a estrutura antes de salvar. Conteúdo antigo em texto simples permanece texto; caracteres como `<` e `>` não são interpretados como HTML. O título e os resultados de busca são exibidos como texto pela interface. Este comportamento não substitui autenticação antes de expor o serviço à rede.
