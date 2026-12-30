# Guia completo de consulta e busca de notas

Este documento descreve todas as formas de usar a consulta da busca de notas do Notes Core.

## Endpoint

```http
GET /api/search?q=<consulta>&limit=<1..500>&offset=<0..1000000>
```

- A consulta é enviada na query string no parâmetro `q`.
- O texto é dividido em tokens separados por espaços.
- Uma consulta pode conter:
  - texto livre (buscado no índice FTS5 de título, conteúdo e nomes dos anexos);
  - filtros com operadores (`title:`, `label:`, `parent:`, `in:`);
  - combinação de texto livre e vários filtros.
- Todos os termos e filtros são combinados com **E (AND)**: a nota precisa satisfazer todos eles.

## Regras de sintaxe

### Separação de tokens

- Espaços, tabulações e quebras de linha separam os tokens.
- Os operadores são reconhecidos sem diferenciar maiúsculas/minúsculas: `title:`, `Title:`, `TITLE:` funcionam igual.
- Aspas duplas `"..."` agrupam espaços dentro de um único token e são removidas do valor. Exemplo:
  - `title:"nota importante"` → filtro de título com o valor `nota importante`;
  - `"nota importante"` → busca FTS pela frase `nota importante`;
  - `label:"status=em andamento"` → filtro de label `status` com valor `em andamento`.
- Não há escape com barra invertida para aspas; as aspas são sempre sintaxe.

### Texto livre (FTS5)

Qualquer token que não seja um operador reconhecido é enviado ao índice FTS5.

- Pesquisa nos campos **título** e **conteúdo** (incluindo a projeção textual de notas ricas) e também nos **nomes dos anexos** associados à nota.
- Ao encontrar um nome de arquivo, o resultado é a nota à qual o anexo pertence; o trecho destacado pode mostrar o próprio nome do arquivo.
- Renomear, mover ou excluir um anexo atualiza o índice automaticamente. Arquivos inline (imagens usadas dentro do conteúdo) não entram no índice de anexos.
- Cada termo é tratado como texto literal entre aspas na sintaxe FTS; portanto, operadores FTS5 como `OR`, `AND`, `NOT`, `NEAR` e `*` não funcionam como sintaxe especial.
- Os termos são combinados com AND: `projeto prazo` exige que a nota contenha os dois.
- Uma frase entre aspas é buscada como frase: `"prazo final"`.
- O tokenizer padrão é `unicode61` com `remove_diacritics 2`, ou seja, a busca textual ignora diferenças de maiúsculas/minúsculas e acentuação.
- Um `chave:valor` cujo prefixo não seja `title`, `label`, `parent` ou `in` (por exemplo `unknown:value` ou `http://exemplo`) é tratado como texto livre.

## Operadores

| Operador | Sintaxe | O que faz |
| --- | --- | --- |
| Título | `title:<texto>` | Filtra notas cujo título contém o texto como substring, sem diferenciar maiúsculas/minúsculas. |
| Título com espaços | `title:"<texto com espaços>"` | O mesmo, com o valor entre aspas. |
| Label (presença) | `label:<nome>` | Filtra notas que possuem um atributo do tipo `label` com esse nome (qualquer valor). |
| Label (valor exato) | `label:<nome>=<valor>` | Filtra notas que possuem esse label com valor exatamente igual. |
| Label com espaços no valor | `label:"<nome>=<valor com espaços>"` | O mesmo, com o valor entre aspas. |
| Filhos diretos | `parent:<noteId>` | Filtra notas que têm uma localização (branch) diretamente abaixo da nota indicada. |
| Subárvore | `in:<noteId>` | Filtra a própria nota indicada e todas as suas descendentes, em qualquer profundidade. |

### `title:`

- Busca por substring no título, não apenas pelo título inteiro.
- Exemplo: `title:projeto` encontra “Projeto Principal”, “Novo projeto” etc.
- Os caracteres `%` e `_` são tratados como literais, não como curingas.
- Vários filtros `title:` podem ser usados na mesma consulta; a nota precisa satisfazer todos:
  - `title:projeto title:2026`.

### `label:`

- Considera apenas labels locais da nota (atributos do tipo `label`), não labels herdados de ancestrais.
- **Presença**: `label:status` encontra qualquer nota que tenha um label chamado `status`, independentemente do valor.
- **Valor exato**: `label:status=draft` exige nome `status` e valor `draft`. A comparação de valor é exata (diferencia maiúsculas/minúsculas e espaços).
- `label:status=` também é válido e procura um label `status` com valor vazio.
- Vários labels podem ser combinados (todos precisam existir):
  - `label:status=draft label:prioridade=alta`.
- O `=` só é separador da primeira ocorrência: `label:expressao=a=b` procura nome `expressao` e valor `a=b`.
- O nome do label não pode ser vazio: `label:=draft` é inválido.
- Para valores com espaços, use aspas em volta de todo o valor do operador:
  - `label:"status=em andamento"`.

### `parent:`

- Recebe um ID de nota válido: exatamente 32 caracteres hexadecimais minúsculos (`0-9`, `a-f`).
- Retorna somente os **filhos diretos** da nota indicada.
- Se uma nota filha estiver em vários locais, ela é retornada se tiver o pai indicado em qualquer branch.
- Vários `parent:` na mesma consulta funcionam como interseção: a nota precisa ser filha direta de todos os IDs informados.
- Se o ID não existir, a busca retorna lista vazia (não é erro), desde que o formato do ID seja válido.

Exemplo de ID: `0123456789abcdef0123456789abcdef`.

### `in:`

- Recebe um ID de nota válido no mesmo formato de 32 caracteres hexadecimais minúsculos.
- Inclui a **própria nota indicada** e todas as descendentes pela árvore de branches, em qualquer profundidade.
- A travessia é recursiva e tolera múltiplas localizações; resultados duplicados são eliminados.
- Se a nota indicada não tiver filhos, o resultado contém apenas ela mesma (se existir).
- Se o ID não existir, a busca retorna lista vazia.
- Vários `in:` funcionam como interseção das subárvores.

## Como os resultados são montados

### Com texto livre

- Os termos livres são combinados com AND e com os filtros.
- A ordenação usa a relevância do FTS (`rank`) e depois título/ID como desempate.
- O campo `snippet` é um trecho do conteúdo com marcas `<mark>...</mark>` ao redor dos termos encontrados.

### Apenas filtros

- Quando a consulta contém somente `title:`, `label:`, `parent:` e/ou `in:`, não há busca FTS.
- A ordenação é por `updated_at` decrescente e depois título/ID como desempate.
- O campo `snippet` contém os primeiros 200 caracteres do conteúdo da nota (ou string vazia).

### Consulta vazia

- `q` vazio, ausente ou contendo apenas espaços retorna `200 OK` com `[]` e `X-Total-Count: 0`.

### Notas excluídas

- Notas excluídas permanentemente não existem mais e nunca aparecem nos resultados.

## Combinações e exemplos

### Exemplos básicos

```text
projeto
```

Busca textual por `projeto` em título, conteúdo e nomes dos anexos.

```text
"prazo final"
```

Busca FTS pela frase `prazo final`.

```text
title:projeto
```

Notas cujo título contém `projeto`.

```text
title:"projeto principal"
```

Notas cujo título contém a expressão `projeto principal`.

```text
label:status
```

Notas que possuem o label `status` com qualquer valor.

```text
label:status=draft
```

Notas com o label `status` de valor exato `draft`.

```text
label:"status=em andamento"
```

Notas com o label `status` de valor `em andamento`.

```text
parent:0123456789abcdef0123456789abcdef
```

Filhos diretos da nota `0123456789abcdef0123456789abcdef`.

```text
in:0123456789abcdef0123456789abcdef
```

A nota indicada e todas as suas descendentes.

### Exemplos combinados

```text
label:status=draft prazo
```

Notas com `status=draft` que contenham o termo `prazo` em título ou conteúdo.

```text
title:rascunho label:status=draft
```

Notas cujo título contém `rascunho` e que possuem `status=draft`.

```text
parent:0123456789abcdef0123456789abcdef label:status=draft
```

Filhos diretos da nota indicada que possuem `status=draft`.

```text
in:0123456789abcdef0123456789abcdef label:status=draft reunião
```

Notas da subárvore indicada, com `status=draft`, que contenham `reunião`.

```text
title:projeto label:prioridade=alta label:area=backend "entrega final"
```

Notas que satisfazem simultaneamente todos os filtros e a frase `entrega final`.

```text
label:status=draft label:responsavel=ana
```

Notas que possuem ambos os labels com os valores indicados.

```text
parent:0123456789abcdef0123456789abcdef label:status
```

Filhos diretos da nota indicada que possuem o label `status`.

### Exemplos de interseção

```text
parent:0123456789abcdef0123456789abcdef parent:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
```

Notas que são filhas diretas das duas notas indicadas ao mesmo tempo.

```text
in:0123456789abcdef0123456789abcdef in:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
```

Notas que pertencem simultaneamente às duas subárvores.

```text
title:projeto title:2026
```

Notas cujo título contém tanto `projeto` quanto `2026`.

### Exemplos de consulta só com filtros

```text
label:status=draft
```

Retorna notas com `status=draft`, ordenadas por atualização, com os primeiros 200 caracteres do conteúdo em `snippet`.

```text
parent:0123456789abcdef0123456789abcdef
```

Lista os filhos diretos, sem busca textual.

```text
in:0123456789abcdef0123456789abcdef
```

Lista a subárvore inteira, sem busca textual.

## Usando com `curl`

Lembre-se de codificar a URL (aspas, espaços, `=` e `:` podem ser codificados; `:` e `=` normalmente funcionam sem codificação, mas `%22`, `%20` e `%3D` são seguros).

```bash
# Texto livre
curl -G "http://127.0.0.1:8080/api/search" \
  --data-urlencode "q=projeto prazo"

# Título com espaços
curl -G "http://127.0.0.1:8080/api/search" \
  --data-urlencode 'q=title:"projeto principal"'

# Label com valor
curl -G "http://127.0.0.1:8080/api/search" \
  --data-urlencode "q=label:status=draft"

# Label com espaços no valor
curl -G "http://127.0.0.1:8080/api/search" \
  --data-urlencode 'q=label:"status=em andamento"'

# Subárvore com texto livre e paginação
curl -G "http://127.0.0.1:8080/api/search" \
  --data-urlencode "q=in:0123456789abcdef0123456789abcdef label:status=draft reunião" \
  --data-urlencode "limit=20" \
  --data-urlencode "offset=0"
```

Na interface web, digite a mesma consulta no campo de pesquisa e pressione Enter. O placeholder da barra de busca lembra os operadores disponíveis.

## Paginação

Parâmetros opcionais de query string:

- `limit`: quantidade de resultados por página. Padrão `50`. Valores permitidos: `1` a `500`.
- `offset`: quantidade de resultados a pular. Padrão `0`. Valores permitidos: `0` a `1000000`.

Cabeçalhos de resposta:

- `X-Total-Count`: total de notas que satisfazem a consulta.
- `X-Limit`: limite aplicado.
- `X-Offset`: offset aplicado.
- `X-Has-More`: `true` se houver mais resultados após a página atual; caso contrário, `false`.

## Formato da resposta

Em sucesso (`200 OK`), a resposta é um array JSON:

```json
[
  {
    "noteId": "0123456789abcdef0123456789abcdef",
    "title": "Projeto Principal",
    "type": "text",
    "updatedAt": "2026-12-26T12:00:00Z",
    "snippet": "Trecho com <mark>projeto</mark> encontrado no conteúdo."
  }
]
```

Campos:

- `noteId`: ID da nota.
- `title`: título atual.
- `type`: tipo da nota (`text`, `code`, etc.).
- `updatedAt`: timestamp da última atualização.
- `snippet`: trecho do conteúdo; pode ser vazio se o conteúdo for vazio.

## Erros e limites

| Situação | Status | Código |
| --- | --- | --- |
| Consulta com mais de 256 bytes | `400` | `search_query_too_long` |
| Filtro sem valor (`title:`) | `400` | `invalid_search` |
| `label:` sem nome ou `label:=valor` | `400` | `invalid_search` |
| `parent:` ou `in:` com ID ausente ou formato inválido | `400` | `invalid_search` |
| `limit` fora de `1..500`, `offset` fora de `0..1000000` ou valores não inteiros | `400` | `invalid_pagination` |
| Consulta com sintaxe que o FTS não consiga interpretar | `400` | `invalid_search` |
| Falha interna ao ler resultados | `500` | `database_error` |

Observações sobre os erros:

- O tamanho máximo é medido em bytes UTF-8, não em caracteres.
- `unknown:value` não é filtro inválido: é tratado como texto livre e retorna resultados apenas se essa expressão existir no índice.
- IDs inexistentes, porém com formato válido, não geram erro; geram lista vazia.
- `parent:` e `in:` não aceitam IDs com letras maiúsculas, hífens ou qualquer formato diferente de 32 hexadecimais minúsculos.

## Resumo das possibilidades

1. Busca textual simples: `termo`.
2. Busca textual com vários termos (AND): `termo1 termo2`.
3. Busca por frase: `"frase exata"`.
4. Filtro por substring de título: `title:texto`.
5. Filtro por título com espaços: `title:"texto composto"`.
6. Filtro por presença de label: `label:nome`.
7. Filtro por label e valor exato: `label:nome=valor`.
8. Filtro por label com espaços no valor: `label:"nome=valor composto"`.
9. Filtro por filhos diretos: `parent:<id>`.
10. Filtro por subárvore recursiva: `in:<id>`.
11. Combinação de qualquer quantidade de operadores entre si e com texto livre, sempre em AND.
12. Consulta somente com filtros (ordenação por atualização e snippet inicial do conteúdo).
13. Consulta vazia (retorna array vazio).
14. Paginação com `limit` e `offset`, com total em `X-Total-Count`.

## O que não existe nesta consulta

- Não há operadores `type:`, `kind:`, `created:`, `updated:` ou `tag:`.
- Não há operador de exclusão/negação (`-termo`, `NOT`) nem `OR` entre filtros ou termos; tudo é combinado com AND.
- Não há curingas como `*`, `%` ou `_`; no filtro de título eles são literais e no texto livre são tratados como parte do termo citado.
- Não há busca por labels herdados no operador `label:`; apenas labels locais da nota.
- Não há ordenação configurável pela consulta: com texto livre usa-se relevância FTS; somente com filtros usa-se atualização decrescente.
- Não há busca dentro de anexos ou conteúdo binário.
