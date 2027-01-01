# Roadmap

## Marco 0 — Fundação (este pacote)

- [x] Projeto Go + SolidJS + Vite.
- [x] SQLite e migrations.
- [x] Notes, branches e attributes básicos.
- [x] FTS5.
- [x] Árvore com carregamento sob demanda.
- [x] Edição simples no navegador.

## Marco 1 — Núcleo consistente

- [x] Testes de integração HTTP + SQLite para notas, branches e proteção contra ciclos.
- [x] Transação para mover e reordenar branches, com verificação de ciclos.
- [x] Política de órfãos: impedir a remoção da última localização de uma nota.
- [x] Reordenação de branches e movimentação entre pais pela API e interface.
- [x] Desvincular uma localização de nota clonada sem apagar a nota; a última localização é protegida pela API e a ação só aparece para notas com múltiplas localizações.
- [x] Exclusão em cascata para o Limbo com hierarquia preservada, restauração da nota ou da hierarquia completa, retenção configurável (padrão 7 dias) e limpeza definitiva transacional de dados e blobs órfãos.
- [x] Autossalvamento com debounce (800 ms), gravação antes de trocar/excluir nota e controle otimista de concorrência (updatedAt).
- [x] Paginação e limites explícitos nas APIs, com limit/offset e metadados de página.
- [x] Erros JSON padronizados com ID de requisição, limites de entrada, recuperação de panic e logging HTTP estruturado em JSON.

## Marco 2 — Conteúdo e edição

- [x] Definir schema de documento persistido v4 compatível com ProseMirror, com validação e projeção textual para pesquisa.
- [x] TipTap/ProseMirror integrado sem dependência React, com toolbar e autosave de documentos v4.
- [x] CodeMirror 6 para notas de código, com seleção/detecção de linguagem e texto simples no armazenamento.
- [x] Links internos e backlinks, com criação de nota a partir de `[[título]]` inexistente e lista de links de saída no painel de detalhes.
- [x] Renderização de conteúdo pelo schema, com colagem em texto simples e sem importação de HTML por arraste.

## Extensão v5 — Vídeos de estudo

- [x] Blocos do YouTube no editor rico, com progresso independente persistido no SQLite.
- [x] Timestamps `[3:06]` clicáveis associados ao vídeo anterior, sem sobrescrever o último ponto salvo.
- [x] Exportação Markdown preserva o endereço original do vídeo.

## Marco 3 — Recursos de conhecimento

- [x] Herança de atributos calculada pelos ancestrais ativos, deduplicada em DAGs e coberta por testes.
- [x] Anexos com blobs SHA-256, deduplicação entre notas e remoção após a última referência.
- [x] Exportação portátil versionada (Markdown por nota + blobs referenciados) e backup ZIP restaurável (snapshot SQLite + blobs), com verificação SHA-256.
- [x] Filtros de pesquisa por operadores (`title:`, `label:nome=valor`, `parent:`, `in:`), combináveis com a busca FTS5.

## Fora do escopo (decisão explícita)

Os recursos abaixo não devem ser implementados neste projeto, salvo se o usuário mudar essa decisão explicitamente:

- Histórico de revisões.
- Importador do banco Trilium e relatório de incompatibilidades.

## Marco 4 — Estabilidade e escala

- [x] Benchmarks reproduzíveis dos caminhos SQL da árvore e da pesquisa FTS5, incluindo leituras concorrentes com pools de 1, 2, 4 e 8 conexões.
- [x] Pool SQLite ajustado para duas conexões após medição, com pragmas por conexão e testes de escritas concorrentes.
- [x] Virtualização da árvore em uma lista única de linhas visíveis, com paginação incremental por conjunto de irmãos.
- [x] Drag and drop para mover ramificações e controles para reordenar irmãos.
- [ ] Atalhos de teclado.
- [x] Autenticação por senha única, cookie de sessão, proteção CSRF, rate limit e bloqueio de listener não local sem senha.
- [x] E2E críticos de criação/edição/exclusão, anexos, conflitos, backup restaurável, migração de schema, reinício do servidor e regressão visual de árvore, editores e diálogos.
- [x] Política de compatibilidade e pinagem rigorosa de dependências, com lockfiles, `npm ci`, `cargo --locked` e verificação no CI.
- [ ] Sincronização somente se houver necessidade real.

O procedimento e as limitações dos benchmarks estão em PERFORMANCE.md.
