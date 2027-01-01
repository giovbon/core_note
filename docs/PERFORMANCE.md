# Desempenho e benchmarks

Os benchmarks usam um SQLite temporário criado em testing.B.TempDir(); nunca abrem o banco configurado pela aplicação nem leem os dados do usuário.

## Executar

Na raiz do repositório:

~~~bash
make bench
~~~

Ou diretamente:

~~~bash
cd backend
go test -run '^$' -bench '^BenchmarkSQLiteReadPaths$' -benchmem -benchtime=2s ./internal/database
~~~

Para reduzir a influência de uma execução isolada:

~~~bash
cd backend
go test -run '^$' -bench '^BenchmarkSQLiteReadPaths$' -benchmem -benchtime=2s -count=3 ./internal/database
~~~

## Carga usada

O fixture cria um caderno raiz com 12.000 notas filhas. Dez por cento dos conteúdos contêm o termo needle, produzindo resultados suficientes para medir a pesquisa FTS5 e sua paginação. Os inserts são feitos em uma transação e o tempo de preparação não entra na medição.

O benchmark executa:

- **TreePage:** contagem e primeira página de 100 filhos, incluindo a verificação de existência de filhos usada pela API.
- **SearchPage:** contagem FTS5 e primeira página de 50 resultados com snippet.
- **ConcurrentMixedReads:** carga paralela com 75% de leituras da árvore e 25% de pesquisa. Compara pools de 1, 2, 4 e 8 conexões e informa também pool-waits/op e pool-wait-ns/op, derivados de database/sql.DBStats.

As consultas reproduzem as operações SQL usadas pelos handlers. A preparação do banco e a carga inicial ficam fora do cronômetro.

## Resultado de referência inicial

Uma execução de CI em 24/12/2026, em um runner AMD EPYC 9V45, apresentou estes resultados para a carga mista:

| Pool | Tempo por operação | Espera no pool por operação |
|---:|---:|---:|
| 1 conexão | 7,82 ms | 23,38 ms |
| 2 conexões | 5,39 ms | 10,62 ms |
| 4 conexões | 7,76 ms | 0 ms |
| 8 conexões | 8,07 ms | 0 ms |

Duas conexões foram escolhidas como padrão inicial por apresentarem o melhor tempo nessa execução, sem manter conexões adicionais sem ganho. É uma referência observacional, não um limite de desempenho nem prova de que o mesmo resultado ocorrerá em outro equipamento.

## Como interpretar

Os resultados dependem do processador, armazenamento, versão do Go, versão do driver SQLite e carga do sistema. Compare execuções no mesmo equipamento e com a mesma versão do código; não use um número de CI como meta rígida.

O benchmark concorrente é somente de leitura. Ele ajuda a avaliar contenção do pool em acessos simultâneos, mas não representa uma carga mista de escrita, sincronização ou múltiplos usuários. A configuração de produção deve ser reavaliada caso esse perfil mude. Os testes de conexão também validam as pragmas por conexão e a integridade de escritas concorrentes.

A árvore já carrega filhos sob demanda e a API tem paginação. O benchmark mede o custo no banco, não o tempo de renderização do DOM; a decisão sobre virtualização da interface deve ser feita separadamente com uma biblioteca grande e medição no navegador.


## Carga ponta a ponta do servidor

O benchmark anterior mede caminhos SQL específicos dentro de `go test`. Para observar o processo real do servidor, o comando `perf-scale` sobe o binário `notes-core` com banco temporário e worker semântico desativado, executa requisições HTTP reais e lê RSS e tempo de CPU em `/proc` (Linux). Ele nunca abre o banco configurado da aplicação.

~~~bash
make bench-scale
~~~

O valor padrão mede cadernos com 1.000, 10.000 e 50.000 notas. Os limites podem ser ajustados:

~~~bash
cd backend
go run ./cmd/perf-scale -sizes 1000,10000,50000,100000 -iterations 20 -writes 10 -duration 2s -concurrency 8
~~~

Cada caderno sintético tem uma nota raiz e todas as demais notas como filhas diretas dela (formato plano, o pior caso para a contagem e a paginação da árvore). Os conteúdos têm cerca de 400 bytes e 10% contêm o termo `needle`. O comando mede:

- leitura da primeira página da árvore, leitura da última página (offset profundo), leitura de uma nota, pesquisa FTS ampla, sugestão de títulos, criação, edição e exclusão de nota;
- carga mista de leituras com 8 conexões HTTP concorrentes por 2 segundos (55% árvore, 20% nota, 20% busca FTS e 5% sugestão);
- RSS ocioso e pico de RSS do processo, tempo de CPU da fase sequencial, percentual de CPU da carga mista, tamanho do SQLite em disco e latências p50/p95.

Use `-json` para saída legível por máquina, `-keep` para manter os bancos e logs temporários e `-server` para reutilizar um binário já compilado. Como os demais benchmarks, os números variam com CPU, disco, carga do sistema e versão do Go; compare execuções no mesmo equipamento.

### Execução local de referência

Em 31/12/2026, em um Intel Xeon E5-2630 v4 com 20 threads, Linux, Go 1.27.5, com o comando de 4 tamanhos acima:

| Notas | DB (MiB) | RSS ocioso (MiB) | RSS pico (MiB) | CPU sequencial (s) | Mista req/s | Mista p95 (ms) |
|---:|---:|---:|---:|---:|---:|---:|
| 1.000 | 1,78 | 16,21 | 29,42 | 0,31 | 961,6 | 18,38 |
| 10.000 | 15,89 | 19,30 | 30,67 | 2,55 | 112,7 | 165,70 |
| 50.000 | 78,83 | 19,25 | 30,14 | 12,76 | 21,8 | 636,99 |
| 100.000 | 157,79 | 19,27 | 30,35 | 25,64 | 11,0 | 1270,49 |

Latências sequenciais em milissegundos (p50 / p95):

| Notas | Árvore 1ª pág. | Árvore fim | Ler nota | Busca FTS | Sugestão | Criar | Editar | Excluir |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 1.000 | 2,29 / 2,64 | 6,08 / 7,01 | 0,27 / 0,41 | 2,27 / 2,44 | 2,37 / 2,56 | 0,86 / 1,22 | 2,01 / 3,66 | 0,52 / 0,69 |
| 10.000 | 13,25 / 14,10 | 65,69 / 72,82 | 0,31 / 0,38 | 17,65 / 18,86 | 19,73 / 23,14 | 0,94 / 1,48 | 16,51 / 17,66 | 0,61 / 0,70 |
| 50.000 | 63,91 / 71,60 | 343,79 / 369,08 | 0,30 / 0,41 | 87,62 / 89,42 | 98,43 / 109,16 | 0,88 / 1,47 | 71,14 / 72,57 | 0,64 / 0,75 |
| 100.000 | 127,53 / 133,89 | 702,67 / 725,80 | 0,31 / 0,40 | 176,13 / 191,30 | 193,74 / 210,44 | 0,92 / 1,30 | 140,97 / 142,08 | 0,63 / 0,74 |

O RSS do processo permaneceu praticamente constante (cerca de 16–19 MiB ocioso e 29–31 MiB de pico) de 1.000 a 100.000 notas, e a leitura de uma nota, criação e exclusão ficaram estáveis. O consumo em disco cresceu de forma linear (cerca de 1,6 KiB por nota nesse fixture).

**Atenção: esta tabela é uma referência histórica de 31/12/2026, anterior às correções de indexação das migrações 028 e 029 e à otimização do autosave descrita abaixo.** Seus tempos de edição e sugestão não representam o caminho atual do código e devem ser medidos novamente antes de orientar decisões de desempenho.

Desde então, a manutenção do FTS foi alterada:

- **Exclusão da linha FTS:** a migração `028_fts_rowid_keys.sql` criou `note_fts_keys`, com `note_id` único e um `fts_rowid` estável. O gatilho `notes_fts_update` localiza esse rowid pela chave única e apaga `notes_fts` por `rowid`; não procura mais pela coluna `note_id UNINDEXED` dentro do FTS5.
- **Sugestões de títulos:** a migração `029_title_suggestions_trigram.sql` criou `note_title_fts` com tokenizer trigram para buscas por trecho. A consulta antiga com `LOWER(title) LIKE '%...%'` não descreve mais esse caminho.
- **Autosave de notas:** o backend agora calcula a projeção textual de notas estruturadas e a inclui na mesma instrução `UPDATE` que altera título/conteúdo/tipo. Isso evita uma segunda atualização de `notes` que acionava o gatilho FTS outra vez. Para notas `text` e `code`, o FTS usa diretamente `content`; `search_content` fica nulo, sem duplicar o corpo. Edição apenas do título continua lendo somente `updated_at`, sem carregar o conteúdo inteiro da nota.

A melhoria do autosave foi medida em uma comparação A/B no mesmo runner, com 100 atualizações HTTP por tamanho de banco. O cenário `write_update` mede o endpoint real de edição, incluindo transação, gatilhos FTS5 e resposta HTTP. Os resultados estão na seção seguinte.

### Benchmark comparativo do FTS5 e autosave (01/01/2027)

Execução em três revisões no mesmo runner, no workflow [Autosave FTS benchmark #2](https://github.com/giovbon/core_note/actions/runs/53082149248). O workflow executa 100 requisições HTTP PATCH por tamanho em cada revisão e publica os três JSONs no artefato [fts-autosave-benchmark](https://github.com/giovbon/core_note/actions/runs/53082149248).

- **Antes da migration 028:** commit `2684df2`, sem a tabela `note_fts_keys` e com a manutenção do FTS procurando a nota pela coluna `note_id`.
- **Depois da migration 028, antes da otimização de autosave:** commit `c9e537d`.
- **Código atual:** aplicação no commit `d989b03`; o commit `38cdc67` adicionou apenas a comparação automatizada.

Ambiente: GitHub Actions `ubuntu-latest`, AMD EPYC 9V74, 4 vCPUs, Linux 7.0.0-1024-azure, Go 1.26.0. Foram usados bancos sintéticos com 1.000, 10.000, 50.000 e 100.000 notas. Cada amostra de edição é uma requisição PATCH real ao servidor, executada depois da criação de uma nota sintética; a nota é excluída ao final do ciclo. A carga concorrente foi desativada para comparar latências sequenciais.

Latência do endpoint de edição em milissegundos (p50 / p95):

| Notas | Antes da 028 | Após 028, antes do autosave otimizado | Código atual | Ganho da 028 (p50 / p95) | Ganho do autosave (p50 / p95) | Ganho acumulado (p50 / p95) |
|---:|---:|---:|---:|---:|---:|---:|
| 1.000 | 1,210 / 1,528 | 0,665 / 0,984 | 0,501 / 0,723 | 45,1% / 35,6% | 24,6% / 26,6% | 58,6% / 52,7% |
| 10.000 | 9,343 / 9,686 | 0,675 / 0,855 | 0,509 / 0,683 | 92,8% / 91,2% | 24,5% / 20,2% | 94,5% / 93,0% |
| 50.000 | 46,263 / 47,297 | 0,661 / 0,871 | 0,514 / 0,720 | 98,6% / 98,2% | 22,2% / 17,3% | 98,9% / 98,5% |
| 100.000 | 93,474 / 102,500 | 0,663 / 0,814 | 0,513 / 0,642 | 99,3% / 99,2% | 22,6% / 21,2% | 99,5% / 99,4% |

Cada valor representa 100 amostras. Percentuais positivos indicam redução de latência em relação à coluna anterior.

**Interpretação:**

1. A manutenção antiga do FTS apresentava crescimento praticamente linear com a quantidade de notas. Com 100.000 notas, a mediana da edição chegou a 93,47 ms.
2. A migration 028 introduziu uma chave única `note_id → fts_rowid` e passou a excluir o documento pelo `rowid` inteiro. Após essa mudança, a mediana ficou próxima de 0,66 ms mesmo com 100.000 notas.
3. A otimização posterior do autosave removeu a segunda instrução `UPDATE` que reconstruía o documento FTS novamente e evitou carregar o corpo antigo da nota sem necessidade. Isso reduziu mais 22–25% da mediana em todos os tamanhos testados.

A migration 028 foi introduzida no mesmo commit que as migrations 029 e 030; porém, no PATCH medido (alteração apenas do conteúdo), o caminho que muda de forma relevante é o gatilho `notes_fts_update`, que passa a excluir por `rowid`. A migration 029 mantém o índice de sugestões de títulos, cujo gatilho é acionado por alterações de título/estado, não pela alteração de conteúdo isolada deste teste; a 030 é voltada à seleção de candidatos semânticos.

O A/B anterior de duas revisões também mostrou redução do autosave, mas esta execução de três revisões é a referência principal porque separa o comportamento anterior à chave de rowid do ganho adicional do autosave. Os números absolutos dependem do runner e não devem ser tratados como promessa de latência em hardware local; a tendência relativa foi medida sob as mesmas condições.

A busca FTS ampla, a árvore com muitos irmãos e o escaneamento de todos os embeddings na busca semântica ainda merecem medições próprias. O formato plano do fixture exagera o custo da árvore; uma hierarquia com conjuntos de irmãos menores reduz essa parcela. A carga mista histórica com 8 concorrentes também mostrou saturação do pool de duas conexões, mas deve ser repetida no código atual: sua p95 inclui a fila de espera e o resultado depende do equipamento e da distribuição da carga.

Esses resultados não são limites rígidos nem representam o frontend. Use os números históricos apenas como contexto; compare medições atuais feitas no mesmo equipamento e com a mesma versão do código.

### Busca híbrida e sugestões de captura

Os números abaixo são uma referência **histórica anterior** à redução de alocações dos candidatos e à adoção de FP16. Foram medidos na mesma máquina, com `-benchtime=3x` para a busca híbrida e `-benchtime=2x` para sugestões de captura, sem contar o vetor de consulta:

| Notas indexadas | Busca híbrida (ms/op) | Alocação híbrida (MiB/op) | Sugestões (ms/op) | Alocação sugestões (MiB/op) |
|---:|---:|---:|---:|---:|
| 1.000 | 14,86 | 2,64 | 12,93 | 3,13 |
| 10.000 | 90,87 | 15,17 | 84,71 | 31,07 |
| 50.000 | 413,54 | 66,13 | 408,03 | 155,28 |

### Busca híbrida após FP16 e seleção limitada de candidatos

O benchmark atual de CI compara a mesma busca híbrida com vetores FP32 e FP16 no SQLite, em bancos sintéticos equivalentes. Foi executado em 01/01/2027 no workflow [CI do commit 86d87cb](https://github.com/giovbon/core_note/actions/runs/53071488569), com `-benchtime=1x` — uma única amostra por cenário:

| Formato | Notas | Tempo (ms/op) | Alocação (MiB/op) | Alocações |
|---|---:|---:|---:|---:|
| FP32 | 1.000 | 24,63 | 2,71 | 33.726 |
| FP16 | 1.000 | 76,91 | 2,22 | 33.718 |
| FP32 | 10.000 | 42,94 | 14,14 | 130.370 |
| FP16 | 10.000 | 38,60 | 9,25 | 130.373 |
| FP32 | 50.000 | 172,19 | 59,91 | 490.382 |
| FP16 | 50.000 | 162,69 | 35,50 | 490.389 |

Os valores são observacionais, não uma garantia nem uma comparação estatística: em 1.000 notas o resultado FP16 foi claramente mais lento; em 10.000 e 50.000 notas a amostra FP16 foi cerca de 10,1% e 5,5% mais rápida, respectivamente. Em 50.000 notas, os bytes alocados caíram aproximadamente 40,7%. Uma varredura isolada dos BLOBs de 50.000 vetores teve 149,30 ms e 79.200.512 B/op em FP32, contra 86,82 ms e 40.800.624 B/op em FP16.

O ganho do fluxo completo vem principalmente da redução de bytes lidos e manipulados, não de um cálculo FP16 mais rápido: o microbenchmark do scorer mediu aproximadamente 642 ns/op para dot product FP32 e 1.067 ns/op para FP16; para cosseno, 669 ns/op e 1.118 ns/op, respectivamente. O FP16 exige mais conversão aritmética por vetor, mas movimenta metade dos dados persistidos. Repita com várias amostras no mesmo equipamento antes de tomar decisões com base em diferenças pequenas.

## Worker de embeddings (Rust)

O backend mantém um processo `notes-embeddings --serve` vivo e troca uma requisição JSON por linha com ele. O modelo é definido por `EMBEDDING_MODEL` (padrão `altomar-br/pititinga-1`). Na primeira carga, uma referência flutuante como `main` é resolvida pelo Hugging Face para um SHA de commit; o backend salva esse SHA e passa a iniciar o worker com a revisão imutável. `EMBEDDING_MODEL_REVISION` pode fixar explicitamente outro SHA de 40 caracteres. `model2vec-rs` aplica `quantize_int8()` aos pesos do modelo em memória; isso não quantiza os vetores das notas no SQLite. Os embeddings normalizados das notas são persistidos em FP16, com metade dos bytes de FP32. As medições históricas da seção seguinte foram feitas com `blink-multilingual-64M-int8` e não representam o modelo Pititinga.

As medições históricas abaixo descrevem o comportamento de `blink-multilingual-64M-int8`, não o Pititinga. No modelo antigo, cada lote de 12 notas iniciava um novo processo, lia e decodificava cerca de 64 MB de pesos (aproximadamente 200 MB de RSS) e recarregava o tokenizador. No worker persistente, o primeiro lote pagava a carga do modelo e os seguintes custavam apenas a codificação e o IPC.

O backend reinicia o worker automaticamente se o processo morrer entre lotes, encerra e recria o processo em caso de timeout e limita o stderr capturado. `NOTES_EMBEDDING_WORKER=off` desativa a indexação semântica. A decisão mantém o processo do worker ativo para reduzir a latência de indexação; a memória residente e o pico de carga variam conforme o modelo configurado.

Por padrão, o worker é encerrado após 5 minutos sem uso, liberando a memória do modelo; a primeira operação semântica depois disso paga novamente o custo de inicialização e carga, que depende do modelo e do cache. O usuário pode desativar esse comportamento em **Configurações → Semântica** (chave `unload_semantic_worker_when_idle` em `app_settings`), mantendo o modelo sempre em memória.

### Executar o benchmark

O benchmark usa o binário real e o cache local do modelo; ele é ignorado automaticamente se o binário ou o modelo não estiverem presentes, e nunca baixa o modelo. Ele também cria apenas um SQLite temporário em `testing.B.TempDir()`.

~~~bash
make bench-embeddings
~~~

Ou diretamente:

~~~bash
cd backend
go test -run '^$' -bench '^BenchmarkEmbeddingPipeline$' -benchmem -benchtime=3x ./internal/semantic
~~~

O benchmark compara:

- **OneShotProcess:** inicia um processo novo por lote de 12 notas (~2,5 KB por nota).
- **PersistentWorker:** reutiliza o worker já carregado para o mesmo lote.
- **ProcessBatchWithSQLite:** fluxo completo do indexador, incluindo JSON, validação dos vetores e upsert transacional no SQLite.

Em uma execução local com Intel Core i3-5005U (2 núcleos/4 threads), em 28/12/2026, `-benchtime=3x` apresentou aproximadamente:

| Cenário | Tempo por lote de 12 notas |
|---|---:|
| Processo novo por lote | 820 ms |
| Worker persistente | 0,84 ms |
| Indexador completo com SQLite | 4,69 ms |

A primeira requisição ao worker persistente precisa carregar o modelo e pode também baixá-lo do Hugging Face. O tempo varia com CPU, rede, cache de disco e versão do modelo; meça o modelo selecionado no equipamento de destino antes de definir uma referência de desempenho.

Os testes Go usam um worker falso para verificar reutilização do processo, recuperação após queda, timeout e repasse de erro do stderr. Os testes Rust cobrem validação do protocolo e leitura de linhas delimitadas.

## Árvore virtualizada no frontend

A árvore usa uma lista plana dos ramos atualmente expandidos, mas mantém carregamento hierárquico sob demanda. Cada endpoint de filhos retorna uma página de até 200 itens; a interface busca a próxima página quando o último item carregado daquele conjunto se aproxima da região visível. O DOM contém somente a janela de linhas na posição de rolagem atual, mais dez linhas de margem em cada direção. A altura de linha é fixa em 32 px para que a posição virtual seja calculada sem medir cada elemento.

A virtualização limita a quantidade de componentes Solid montados mesmo quando a coleção carregada possui milhares de itens. O benchmark Go não mede layout, pintura ou tempo de interação no navegador; esses valores ainda devem ser observados no equipamento de uso. Não há dependência adicional de virtualização no frontend.


## Limites de leitura HTTP

O servidor aplica timeout de cinco segundos para receber cabeçalhos e um prazo móvel de 60 segundos de inatividade durante a leitura do corpo. O prazo é renovado a cada leitura recebida; não há limite total de duração do corpo. Isso permite uploads de até 1.024 MiB em conexões lentas sem deixar uma conexão completamente ociosa aberta indefinidamente. O tamanho máximo continua limitado por `http.MaxBytesReader` em cada endpoint.
