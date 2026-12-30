# Experimento: recuperação esparsa com Amborê-1

Esta branch testa o modelo `altomar-br/ambore-1` como uma fonte adicional de recuperação esparsa, sem alterar o caminho denso do Pititinga nem a busca atual da branch `main`.

## O que este experimento valida

- Carregamento do Amborê com `SparseStaticModel` do `model2vec-rs 0.6.1`.
- Codificação de consultas com `encode_query` e de notas/documentos com `encode_document`.
- Transporte de linhas esparsas CSR pelo worker Rust.
- Métricas de latência, quantidade de valores não nulos e ranking em uma pequena coleção de teste em português.

O worker mantém os dois modelos em memória sob demanda no mesmo processo. O modo denso continua sendo o padrão quando a requisição não informa `mode`; os modos esparsos são explicitamente selecionados por `sparse_query` e `sparse_document`. A política de descarregamento ocioso do worker continua liberando os modelos carregados juntos.

## Executar localmente

Na raiz do repositório:

```bash
cargo fmt --manifest-path embedding-worker/Cargo.toml -- --check
cargo check --locked --manifest-path embedding-worker/Cargo.toml
cargo test --locked --manifest-path embedding-worker/Cargo.toml

SPARSE_RETRIEVAL_MODEL=altomar-br/ambore-1 \
  cargo run --locked --release --manifest-path embedding-worker/Cargo.toml -- --probe-sparse

SPARSE_RETRIEVAL_MODEL=altomar-br/ambore-1 \
  cargo run --locked --release --manifest-path embedding-worker/Cargo.toml -- --benchmark-sparse
```

A primeira execução baixa os arquivos do modelo para o cache do Hugging Face. O benchmark imprime JSON com tempos de carregamento e codificação, densidade das representações e Recall@5, MRR@5 e nDCG@5.

## Protocolo do worker

A ausência de `mode` mantém o protocolo denso existente:

```json
{"items":[{"id":"n1","text":"texto da nota"}]}
```

Para gerar uma representação de consulta esparsa:

```json
{"mode":"sparse_query","items":[{"id":"q1","text":"termos da pesquisa"}]}
```

Para gerar uma representação de documento esparsa:

```json
{"mode":"sparse_document","items":[{"id":"n1","text":"conteúdo da nota"}]}
```

As respostas esparsas usam `sparse_items`; cada item contém `indices` e `weights`, correspondentes aos termos ativados no vocabulário do modelo.

## Limitações atuais

Este é um teste de compatibilidade e ranking isolado. Ainda não cria índice invertido no SQLite, não grava representações esparsas das notas e não acrescenta o Amborê ao endpoint de busca híbrida. O benchmark embutido usa uma coleção pequena, construída manualmente para smoke test; seus resultados não devem ser tratados como uma avaliação representativa da qualidade geral do modelo.

A integração completa só deve avançar depois de confirmar o artefato publicado, analisar a qualidade com consultas/notas reais e comparar latência, RAM e tamanho do índice. O Pititinga e a busca FTS5 permanecem inalterados.
