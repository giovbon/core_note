# Modelo de dados v1

## notes

Representa a nota propriamente dita: identidade, título, tipo, MIME, conteúdo, documento opcional e timestamps. A exclusão é lógica: a nota e todas as suas subnotas recebem `is_deleted = 1` e `deleted_at`, permanecendo no Limbo com branches, atributos, visualizações e anexos intactos para restauração. Após o período configurado em `limbo_retention_days` (padrão 7 dias), as linhas expiradas são removidas fisicamente em cascata, limpando também blobs sem outras referências.

- `content`: texto simples de notas legadas ou projeção textual do documento rico para pesquisa.
- `document_json`: JSON ProseMirror v5 para notas ricas; permanece `NULL` em notas de texto simples.
- `document_version`: versão do schema do documento, atualmente 5 (documentos antigos nas versões 1 a 4 continuam válidos).

A migration de documentos é aditiva. Notas já existentes permanecem com seu texto original e `document_json = NULL`; nenhuma conversão automática é executada.

## branches

Representa a colocação de uma nota na hierarquia. `parent_id IS NULL` indica o nó virtual raiz. A combinação `(parent_id, child_id)` é única. Separar nota e ramificação suporta múltiplos pais e evita duplicar conteúdo.

O conjunto de relações deve permanecer acíclico. A API verifica ciclos ao anexar uma nota existente sob outro pai.

## attributes (tags)

A tabela `attributes` armazena as tags de cada nota: `name`, `value` opcional, ordenação (`position`) e a flag `is_inheritable`. Nome e valor são normalizados com `trim` na API; a migration `021_tags.sql` removeu a coluna legada `kind` (que a migration `005_labels_only.sql` já havia normalizado para `label`) e criou um índice único por nota, nome e valor, comparando sem diferenciar maiúsculas/minúsculas e ignorando espaços nas pontas. Duplicatas legadas foram reduzidas à linha mais antiga durante essa migration.

A herança é calculada na leitura, sem criar cópias na tabela:

- A nota recebe as tags de seus ancestrais cuja própria flag `is_inheritable` é verdadeira.
- A busca percorre todas as relações `branches`, portanto considera todos os caminhos quando uma nota possui múltiplos pais. Um ancestral alcançado por mais de um caminho contribui uma única vez por ID de tag.
- Uma tag herdada continua pertencendo à nota de origem; o resultado da API informa o título dessa origem e a interface a exibe como somente leitura.
- A flag pertence à tag. Uma nota intermediária não precisa repetir ou reexportar a tag para que ela continue chegando aos descendentes.
- Notas no Limbo permanecem excluídas da hierarquia ativa e não transmitem tags; ao restaurar uma nota cujo ancestral continua no Limbo, ela é promovida à raiz para permanecer acessível.
- Tags locais da própria nota não aparecem na coleção herdada. Tags homônimas de ancestrais diferentes permanecem distintas.

O endpoint `GET /api/notes/{id}/inherited-attributes` retorna essa coleção e aceita a mesma paginação das demais listagens. `PATCH /api/attributes/{id}` atualiza nome, valor, `isInheritable` e/ou `position`.

Os filtros de pesquisa `label:nome[=valor]` consideram as tags locais e herdadas ativas (um ancestral contribui apenas quando a tag é herdável). O operador `local-label:nome[=valor]` restringe a busca às tags da própria nota.

## blobs e note_attachments

`blobs` armazena uma única entrada por SHA-256 do conteúdo, com tamanho, MIME detectado e data de criação. Os bytes ficam fora do SQLite, em arquivos endereçados pelo hash e distribuídos em diretórios pelo prefixo do hash: `<blob-dir>/<primeiros-dois-caracteres>/<sha256>`.

`note_attachments` representa a referência de um arquivo em uma nota. O nome do arquivo pertence à referência, não ao blob: o mesmo conteúdo pode aparecer com nomes diferentes em notas distintas sem duplicar bytes. `parent_id` indica a localização atual na árvore (uma nota, ou `NULL` para a raiz) e `note_id` guarda a nota proprietária/origem do anexo. Na interface, cada referência aparece como uma nota de arquivo na árvore (com visualização, download e exclusão próprios), e não dentro do corpo da nota, podendo ser arrastada entre notas ou para a raiz. O endpoint de árvore informa `hasAttachments` para permitir expandir notas que só têm anexos.

- O upload é limitado a 16 MiB por arquivo; nome, MIME e tamanho são validados no servidor.
- O nome recebido é reduzido a um nome de arquivo simples; o download usa `Content-Disposition: attachment` e `X-Content-Type-Options: nosniff`. Para PDFs, `?inline=1` usa `Content-Disposition: inline` e permite a visualização em iframe same-origin dentro da interface.
- Ao mover um anexo para outra nota, `parent_id` e `note_id` passam a apontar para o novo destino; ao movê-lo para a raiz, apenas `parent_id` fica `NULL` e `note_id` mantém a última nota de origem.
- Ao remover uma referência, o blob só é apagado quando não restar nenhuma outra referência.
- A exclusão permanente da nota remove as referências de anexo cujo `note_id` ou `parent_id` apontam para ela; o blob só é removido se nenhuma outra referência permanecer. Como `note_id` continua apontando para a última nota proprietária de um anexo movido para a raiz, excluir essa nota também remove o anexo.
- O diretório de blobs é independente do banco e precisa ser copiado junto com o SQLite para um backup completo.

A migration `003_attachment_blobs.sql` só acrescenta as tabelas e índices; não altera notas ou atributos existentes. A migration `004_attachment_parent.sql` adiciona `parent_id`, preenche as referências existentes com sua `note_id` original e cria o índice de posicionamento na árvore.

## Exportação e backup

O backup completo inclui um snapshot SQLite independente, criado por VACUUM INTO, e todos os blobs referenciados, com manifesto de SHA-256 e tamanho. O endpoint mantém o bloqueio usado por uploads e remoções de anexos durante a captura e cópia dos blobs, evitando misturar referências de uma operação com arquivos de outra.

A exportação portátil é um ZIP com `manifest.json`, um arquivo Markdown para cada nota ativa em `notes/note-000001.md` (nomes sequenciais, sem refletir a hierarquia) e os blobs referenciados em `blobs/<prefixo>/<sha256>`. O manifesto identifica o formato `notes-core-export`, versão 1, e registra caminho, tamanho e SHA-256 dos arquivos. O conversor preserva o conteúdo textual compatível, links internos e externos, tabelas, listas e links para anexos; não é um snapshot completo do modelo de dados e não transporta a hierarquia, as tags ou os registros do Limbo como entidades separadas. O backup completo, por outro lado, inclui `database.sqlite` e os blobs, permitindo restauração fiel. Ainda não existe importador automático da exportação Markdown.

## note_code_settings

Armazena a linguagem escolhida no seletor do CodeMirror para cada nota de código. A preferência fica separada do conteúdo e do `updated_at`, portanto alternar a linguagem não modifica o texto nem interfere no autosave. A chave primária é `note_id`, com chave estrangeira `ON DELETE CASCADE`; a API só permite salvar preferências em notas do tipo `code` e valida a linguagem contra as opções suportadas pelo editor. Notas existentes sem preferência continuam usando a detecção automática pela extensão do título. O backup completo inclui a tabela por meio do snapshot SQLite; a exportação Markdown portátil não transporta preferências da interface.

## note_video_progress

Armazena a posição assistida dos blocos nativos do YouTube, separada do conteúdo da nota. A chave primária combina `note_id` e `block_id`, permitindo vários vídeos independentes na mesma nota. `video_id` identifica o vídeo atualmente associado ao bloco; posição, duração e `updated_at` são atualizados pelo player. A chave estrangeira remove o progresso em cascata quando a nota é excluída permanentemente.

A reprodução salva a posição periodicamente e ao pausar/terminar. Cliques em timestamps como `[3:06]` fazem uma busca temporária; o último ponto assistido é preservado e pode ser retomado pelo controle do player. Esse estado não altera `notes.document_json`, o autosave, o FTS5 ou os backlinks. O backup completo inclui a tabela; a exportação Markdown portátil mantém somente a representação de conteúdo suportada pelo exportador.

## notes_fts

Índice FTS5 de título e texto de conteúdo. É um dado derivado: triggers atualizam o índice quando uma nota é criada, alterada ou fisicamente removida. Para documentos ricos, `notes.content` contém uma projeção textual derivada de `document_json`, sem marcas ou formatação.

## Próximos campos a considerar

Antes de importar bancos Trilium, precisamos mapear com cuidado: `blobId`, `isProtected`, `deleteId`, datas UTC, IDs nativos, atributos especiais, revisions, blobs, e semântica exata de branch prefix/expanded/hoisted. Não assumir compatibilidade binária com o esquema original.
