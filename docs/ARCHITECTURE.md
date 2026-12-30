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
- Exportações e backups são empacotados em ZIP; o backup inclui snapshot SQLite independente e os blobs, enquanto a exportação portátil gera um arquivo Markdown por nota ativa e inclui somente os blobs referenciados por essas notas.

SQLite é a fonte de verdade para notas, relações e referências de anexos. Os bytes dos anexos ficam em arquivos endereçados por SHA-256, fora do banco; o diretório de blobs deve acompanhar o arquivo SQLite em backups. A árvore não é carregada inteira em RAM nem renderizada integralmente no DOM: cada conjunto de irmãos é buscado em páginas de 200 itens, filhos são consultados somente ao expandir um ramo e a interface achata apenas os ramos expandidos. A lista usa janela de altura fixa (32 px por linha) com dez linhas de margem antes/depois da área visível; páginas adicionais são solicitadas quando o fim de um conjunto de irmãos se aproxima da janela de rolagem.

## Pool de conexões SQLite

A aplicação usa até duas conexões SQLite. A decisão foi tomada após benchmarks de leituras da árvore e pesquisa FTS5 em um conjunto sintético de 12 mil notas: no primeiro baseline de CI, duas conexões tiveram menor tempo na carga mista concorrente que uma, quatro ou oito. O valor é conservador; SQLite continua serializando escritores.

As configurações que pertencem a cada conexão (foreign_keys, synchronous, busy_timeout e temp_store) são aplicadas por um connection hook do driver, inclusive quando o pool abre uma conexão posteriormente. WAL é habilitado uma vez para o arquivo do banco. Testes verificam os pragmas nas conexões do pool e executam inserts concorrentes.

Os números do baseline são dependentes da máquina e não devem ser tratados como garantia de latência. Consulte [PERFORMANCE.md](PERFORMANCE.md) para reproduzir e interpretar as medições.

## Conteúdo de notas

Notas simples mantêm o texto original em `notes.content`. Notas ricas armazenam o JSON ProseMirror em `notes.document_json`, identificado por `notes.document_version`. A coluna `content` recebe somente uma projeção textual para manter a pesquisa FTS5 e compatibilidade com clientes antigos.

A versão 1 é um subconjunto de nós e marcas compatível com o StarterKit do TipTap. A validação acontece na API antes da persistência. A especificação está em [DOCUMENT-FORMAT.md](DOCUMENT-FORMAT.md).

## Indexação semântica

O worker Rust de embeddings é mantido como processo persistente pelo backend, com protocolo JSON delimitado por linhas em stdin/stdout. O modelo configurado por `EMBEDDING_MODEL` (padrão `altomar-br/pititinga-1`) é carregado uma vez e os lotes reutilizam o processo; falhas, quedas entre lotes e timeouts são tratados pelo Go, que descarta e recria o worker quando necessário. A dimensão real é reportada pelo worker e gravada junto de cada vetor no SQLite. Após carregar o modelo, o worker chama `quantize_int8()`; a tabela de embeddings ocupa aproximadamente um quarto da memória que ocuparia em F32, com pequenas diferenças nos valores. Artefatos que já são INT8 permanecem inalterados. Por padrão ele é encerrado após 5 minutos sem indexação; a preferência `unload_semantic_worker_when_idle` em `app_settings`, editável em Configurações → Semântica, pode desativar esse descarregamento para manter o modelo residente.

A entrada de cada embedding combina título, tipo, texto extraído de acordo com o tipo da nota e tags locais (nome e valor). Tags herdadas não são incluídas: representam contexto da hierarquia e não alteram o significado próprio da nota. Anexos, dados binários e propriedades de apresentação não são processados. Alterações no nome ou valor das tags locais atualizam a versão semântica da nota e disparam nova indexação.

Na branch experimental `experiment/ambore-sparse-retrieval`, o mesmo worker também carrega sob demanda `altomar-br/ambore-1` como modelo de recuperação esparsa. O indexador mantém um índice invertido separado em `note_sparse_documents` e `note_sparse_terms`, com os pesos dos termos ativados por nota. A busca `/api/search/hybrid/experiment` compara FTS5 + Pititinga, FTS5 + Amborê e a combinação tripla; a busca híbrida normal permanece inalterada. O índice esparso usa modelo e timestamp próprios e é atualizado em segundo plano junto com o índice denso. A opção de descarregamento ocioso termina o processo compartilhado e libera ambos os modelos.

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
