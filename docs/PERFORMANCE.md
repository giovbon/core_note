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


## Worker de embeddings (Rust)

O backend mantém um processo `notes-embeddings --serve` vivo e troca uma requisição JSON por linha com ele. O modelo ativo é definido por `EMBEDDING_MODEL` (padrão `altomar-br/pititinga-1`) e é carregado uma única vez. Após a carga, `model2vec-rs` converte a tabela de embeddings para INT8 (`quantize_int8()`); essa tabela passa a ocupar aproximadamente um quarto do espaço de F32, mas os valores não são bit-idênticos. Artefatos já INT8 não são quantizados novamente. Lotes seguintes só tokenizam e agregam os vetores. As medições históricas desta seção foram realizadas com `blink-multilingual-64M-int8` e não representam o consumo nem a latência do Pititinga. O modo antigo de uma execução por lote continua disponível sem `--serve` e é usado pelos testes unitários Rust.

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
