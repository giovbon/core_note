# Experimento: recuperação esparsa com Amborê-1

Esta branch testa `altomar-br/ambore-1` como uma terceira fonte de recuperação para a busca do Notes Core. A branch `main` permanece inalterada.

## Implementação experimental

- O worker Rust usa `SparseStaticModel` do `model2vec-rs 0.6.1` para gerar representações esparsas de consulta (`encode_query`) e documento (`encode_document`).
- O Pititinga continua sendo o modelo denso usado para notas relacionadas, sugestões de tags, destinos de captura e similaridade semântica.
- Um único processo persistente carrega os dois modelos sob demanda. A configuração existente de descarregamento após inatividade encerra o processo e libera ambos.
- O indexador gera representações densas e esparsas para cada nota indexável. Edições e alterações em tags locais invalidam a versão anterior e atualizam os dois índices.
- O SQLite guarda os metadados por nota em `note_sparse_documents` e os pares termo/peso em `note_sparse_terms`, com índice por `term_id` para consulta invertida.
- O índice esparso usa seu próprio `model_id` e timestamp de atualização; não mistura pesos do Amborê com os vetores densos do Pititinga.

## Comparar os métodos com suas notas

Depois de compilar/subir esta branch e entrar no Notes Core, abra:

```text
/api/search/hybrid/experiment?q=seu+termo
```

O endpoint autenticado retorna três conjuntos de resultados com paginação:

- `baseline`: FTS5 + Pititinga, comportamento da busca híbrida atual.
- `sparseOnly`: FTS5 + Amborê.
- `triple`: FTS5 + Pititinga + Amborê.

Os pesos semânticos configurados são divididos igualmente entre Pititinga e Amborê no conjunto triplo. Se um dos modelos estiver indisponível, a comparação continua retornando os métodos que conseguiram executar. A resposta também informa os estados dos modelos e as contagens de notas indexadas/pendentes do índice esparso.

O endpoint é separado de `/api/search/hybrid`: a busca normal e a interface não mudam nesta fase experimental.

A resposta inclui quatro rankings:

- `textOnly`: FTS5 sem modelos.
- `baseline`: FTS5 + Pititinga.
- `sparseOnly`: FTS5 + Amborê.
- `triple`: FTS5 + Pititinga + Amborê, dividindo igualmente o peso semântico entre os dois modelos.

Também inclui `timings` com o tempo das consultas aos modelos e de cada caminho no SQLite. Eles permitem estimar o custo de cada caminho sem confundir a medição com o trabalho dos outros modelos no mesmo endpoint.

## Configuração Docker

O `compose.yaml` desta branch define:

```yaml
EMBEDDING_MODEL: ${EMBEDDING_MODEL:-altomar-br/pititinga-1}
SPARSE_RETRIEVAL_MODEL: ${SPARSE_RETRIEVAL_MODEL:-altomar-br/ambore-1}
```

Para testar uma alteração local desta branch:

```bash
docker compose up -d --build --force-recreate
```

A primeira indexação esparsa acontece em segundo plano. A resposta do endpoint indica quantas notas já foram indexadas e quantas ainda precisam ser atualizadas. A primeira carga baixa o modelo para o cache persistente do Hugging Face em `/data/.cache/huggingface`.

## Compatibilidade e microbenchmark

O CI desta branch executa três validações adicionais no worker:

```bash
cargo fmt --manifest-path embedding-worker/Cargo.toml -- --check
cargo check --locked --manifest-path embedding-worker/Cargo.toml
cargo test --locked --manifest-path embedding-worker/Cargo.toml

SPARSE_RETRIEVAL_MODEL=altomar-br/ambore-1 \
  cargo run --locked --release --manifest-path embedding-worker/Cargo.toml -- --probe-sparse

SPARSE_RETRIEVAL_MODEL=altomar-br/ambore-1 \
  cargo run --locked --release --manifest-path embedding-worker/Cargo.toml -- --benchmark-sparse
```

O benchmark usa uma pequena fixture em português (oito documentos e sete consultas rotuladas manualmente). Ele mede carregamento, codificação, quantidade de valores não nulos, Recall@5, MRR@5 e nDCG@5. Serve para verificar o pipeline e mudanças de implementação, não para concluir a qualidade geral do modelo.

## Avaliação reproduzível com bases públicas em PT-BR

A avaliação completa pode ser executada pela workflow **MTEB-BR retrieval evaluation** (também disponível manualmente em Actions). Ela baixa snapshots fixados de duas bases com consultas e julgamentos humanos, importa os documentos para um SQLite descartável, usa o indexador real do Notes Core e avalia os quatro rankings do endpoint experimental.

| Base | Conteúdo | Tamanho usado |
|---|---|---:|
| Quati-50k | Passagens da web brasileira; perguntas feitas por falantes nativos | cerca de 52 mil documentos e 50 consultas |
| FAQ-BACEN | Respostas oficiais do Banco Central e perguntas de cidadãos | cerca de 1,7 mil respostas e 373 consultas |

As fontes são [MTEB-BR/quati-50k](https://huggingface.co/datasets/MTEB-BR/quati-50k) (CC-BY-4.0) e [MTEB-BR/faq-bacen](https://huggingface.co/datasets/MTEB-BR/faq-bacen) (Apache-2.0). Os identificadores de revisão estão fixados em `scripts/prepare_mteb_retrieval.py`; isso torna a execução repetível mesmo se o conjunto remoto receber novas versões.

Para cada base, o teste mede nDCG@10, MRR@10, Recall@10 e Precision@10. Também registra o tempo de indexação, latências estimadas por caminho (p50/p95/média), latência completa do endpoint, RSS do processo, bytes dos vetores densos, quantidade de termos esparsos e páginas ocupadas pelo SQLite. Consultas acima do limite de 256 bytes da API e consultas sem julgamentos positivos são contadas e reportadas, não truncadas silenciosamente.

O relatório JSON é publicado como artefato da execução com o nome `mteb-br-retrieval-results`. Para executar localmente, instale `datasets==3.3.2`, rode `python scripts/prepare_mteb_retrieval.py --output-dir /tmp/mteb-br` e então, dentro de `backend/`, execute:

```bash
EMBEDDING_MODEL=altomar-br/pititinga-1 \
SPARSE_RETRIEVAL_MODEL=altomar-br/ambore-1 \
NOTES_EMBEDDING_WORKER=../embedding-worker/target/release/notes-embeddings \
MTEB_DATA_DIR=/tmp/mteb-br \
MTEB_RESULT_PATH=/tmp/mteb-br-results.json \
go test -v -count=1 -run '^TestMTEBRetrievalBenchmark

Não promova o Amborê como substituto do Pititinga: as representações são diferentes e têm funções complementares. O FTS5 permanece como caminho textual e fonte dos destaques literais.
 -timeout 95m ./internal/httpapi
```

O teste não faz parte da suíte rápida do CI comum; ele roda em uma workflow separada porque indexa dezenas de milhares de documentos e pode levar vários minutos.

## O que ainda precisa ser avaliado

A integração permanece experimental. O benchmark público ajuda a avaliar recuperação em domínios da web e de serviços financeiros, mas não substitui um teste com suas próprias notas. A decisão de incorporar o Amborê à `main` deve considerar os resultados de relevância, latência, RSS, tempo de indexação e espaço SQLite — e verificar se os ganhos se repetem em mais de um domínio.

Não promova o Amborê como substituto do Pititinga: as representações são diferentes e têm funções complementares. O FTS5 permanece como caminho textual e fonte dos destaques literais.
