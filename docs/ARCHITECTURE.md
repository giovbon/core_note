# Arquitetura inicial

## Objetivo

Construir uma aplicação de conhecimento pessoal acessível pelo navegador, com um processo Go que serve a API HTTP, persiste os dados em SQLite e entrega os arquivos estáticos do frontend SolidJS.

## Separação

- `notes`: identidade, metadados e conteúdo lógico da nota.
- `branches`: relações hierárquicas entre notas. A mesma nota pode ter mais de um pai.
- `attributes`: tags (nome, valor opcional e flag de herança) associadas a uma nota.
- `note_attachments`: referências de anexos posicionadas na árvore sob notas ou na raiz.
- `blobs`: metadados de conteúdo imutável endereçado por SHA-256; os bytes ficam no diretório de blobs.
- `notes_fts`: índice derivado para pesquisa, mantido por triggers SQLite.
- `note_video_progress`: progresso de reprodução dos blocos de vídeo, isolado do documento e do autosave.
- Exportações e backups são empacotados em ZIP; o backup inclui snapshot SQLite independente e os blobs, enquanto a exportação portátil gera um arquivo Markdown por nota ativa e inclui somente os blobs referenciados por essas notas.

SQLite é a fonte de verdade para notas, relações e referências de anexos. Os bytes dos anexos ficam em arquivos endereçados por SHA-256, fora do banco; o diretório de blobs deve acompanhar o arquivo SQLite em backups. A árvore não é carregada inteira em RAM nem renderizada integralmente no DOM: cada conjunto de irmãos é buscado em páginas de 200 itens, filhos são consultados somente ao expandir um ramo e a interface achata apenas os ramos expandidos. A lista usa janela de altura fixa (32 px por linha) com dez linhas de margem antes/depois da área visível; páginas adicionais são solicitadas quando o fim de um conjunto de irmãos se aproxima da janela de rolagem.

## Pool de conexões SQLite

A aplicação usa até duas conexões SQLite. A decisão foi tomada após benchmarks de leituras da árvore e pesquisa FTS5 em um conjunto sintético de 12 mil notas: no primeiro baseline de CI, duas conexões tiveram menor tempo na carga mista concorrente que uma, quatro ou oito. O valor é conservador; SQLite continua serializando escritores.

As configurações que pertencem a cada conexão (foreign_keys, synchronous, busy_timeout e temp_store) são aplicadas por um connection hook do driver, inclusive quando o pool abre uma conexão posteriormente. WAL é habilitado uma vez para o arquivo do banco. Testes verificam os pragmas nas conexões do pool e executam inserts concorrentes.

Os números do baseline são dependentes da máquina e não devem ser tratados como garantia de latência. Consulte [PERFORMANCE.md](PERFORMANCE.md) para reproduzir e interpretar as medições.

## Conteúdo de notas

Notas simples mantêm o texto original em `notes.content`. Notas ricas armazenam o JSON ProseMirror em `notes.document_json`, identificado por `notes.document_version`. A coluna `content` recebe somente uma projeção textual para manter a pesquisa FTS5 e compatibilidade com clientes antigos.

A versão atual do schema de documento é **v5**. Ela mantém a compatibilidade de leitura com documentos v1 a v4 e inclui listas de tarefas, tabelas, fórmulas matemáticas e blocos do YouTube com timestamps associados ao vídeo anterior. A validação acontece na API antes da persistência. A especificação está em [DOCUMENT-FORMAT.md](DOCUMENT-FORMAT.md).

## Vídeos incorporados

O editor de texto insere blocos do YouTube pelo comando `/youtube`. O ID do vídeo e o ID estável do bloco pertencem ao JSON da nota; a posição de reprodução pertence à tabela `note_video_progress`. Essa separação evita disparar autosave e atualizações do índice de pesquisa durante a reprodução. Timestamps escritos como `[3:06]` após um bloco tornam-se links que procuram o vídeo naquele ponto, preservando o último ponto salvo para retomada.

## Indexação semântica

O worker Rust de embeddings é mantido como processo persistente pelo backend, com protocolo JSON delimitado por linhas em stdin/stdout. O modelo configurado por `EMBEDDING_MODEL` (padrão `altomar-br/pititinga-1`) é carregado uma vez e os lotes reutilizam o processo; falhas, quedas entre lotes e timeouts são tratados pelo Go, que descarta e recria o worker quando necessário. Na primeira carga, o worker resolve a referência flutuante do Hugging Face (por padrão `main`) para um SHA de commit de 40 caracteres. Esse SHA é salvo em `semantic_model_state`; os vetores são identificados por `repositório@SHA` em `note_embeddings.model_id`, e as próximas inicializações carregam exatamente essa revisão. `EMBEDDING_MODEL_REVISION` permite fixar explicitamente outro SHA; mudar o modelo ou a revisão causa reindexação em segundo plano. Vetores existentes sem revisão conhecida são isolados pela migration 033 e regenerados a partir das notas, sem alterar o conteúdo delas. O worker aplica `quantize_int8()` aos **pesos do modelo em memória**; isso não define o formato de armazenamento dos embeddings das notas. Os vetores normalizados das notas são persistidos no SQLite em FP16 (dois bytes por dimensão, metade do tamanho de FP32), com leitura compatível com vetores FP32 legados. Por padrão o worker é encerrado após 5 minutos sem indexação; `unload_semantic_worker_when_idle`, em Configurações → Semântica, pode desativar esse descarregamento.

A entrada de cada embedding combina título, tags locais (nome e valor) e o início do texto extraído de acordo com o tipo da nota. Como o Model2Vec faz média de tokens, o corpo é compactado (cerca de 600 bytes) e passa por limpeza para remover frontmatter YAML, imagens, legendas e linhas de link isoladas; isso evita que páginas longas se percam no vetor médio. Tags herdadas não são incluídas: representam contexto da hierarquia e não alteram o significado próprio da nota. Anexos, dados binários e propriedades de apresentação não são processados. Alterações no nome ou valor das tags locais atualizam a versão semântica da nota e disparam nova indexação.

## Processo de desenvolvimento

No WSL, Vite funciona como servidor de desenvolvimento e encaminha `/api` ao Go. Na build, Vite escreve diretamente em `backend/internal/web/dist`; `go:embed` inclui esses assets no executável.

A interface segue os tokens, primitivos e regras de movimento descritos em [DESIGN-SYSTEM.md](DESIGN-SYSTEM.md).

## Autenticação

O processo recebe a senha por `NOTES_AUTH_PASSWORD`, deriva um verificador PBKDF2-HMAC-SHA256 com salt aleatório e mantém apenas o hash em memória. O navegador recebe cookie de sessão `HttpOnly` e `SameSite=Strict`; sessões têm validade deslizante de 12 horas e são revogadas ao encerrar a sessão ou reiniciar o processo. O middleware protege todos os endpoints de dados, incluindo anexos, exportação e backup; apenas health check, status/login e assets estáticos ficam públicos. Tentativas de login são limitadas por IP e mutações validam a origem da requisição. Cabeçalhos `X-Forwarded-*` só são aceitos quando a conexão direta vem de um proxy confiável: loopback por padrão, configurável por `NOTES_TRUSTED_PROXIES`.

A autenticação não substitui TLS: para acesso remoto, mantenha o backend local e use proxy reverso/túnel com HTTPS, encaminhando `X-Forwarded-Proto: https` e o host original.

## Limites da primeira versão

- Single-user; o listener padrão é `127.0.0.1`.
- Autenticação por senha única opcional no modo local e obrigatória em listeners não locais; sessões opacas ficam em memória e protegem todas as rotas de dados. A publicação web deve ocorrer por HTTPS.
- A interface usa um painel de detalhes à direita para tags, tags herdadas e backlinks; a barra lateral de notas é redimensionável.
- Sem sincronização ou colaboração.
- Sem execução de scripts de notas.
- Sem importação automática da base Trilium.
