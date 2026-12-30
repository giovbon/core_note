use anyhow::{Context, Result, bail};
use model2vec_rs::model::StaticModel;
use model2vec_rs::sparse::SparseStaticModel;
use serde::{Deserialize, Serialize};
use std::io::{self, BufRead, BufReader, BufWriter, Read, Write};
use std::time::Instant;

const DEFAULT_MODEL_ID: &str = "altomar-br/pititinga-1";
const DEFAULT_SPARSE_MODEL_ID: &str = "altomar-br/ambore-1";
const MAX_INPUT_BYTES: usize = 2 * 1024 * 1024;
const MAX_ITEMS: usize = 32;
const MAX_TEXT_BYTES: usize = 16 * 1024;

#[derive(Deserialize)]
struct Request {
    #[serde(default)]
    mode: Option<String>,
    items: Vec<InputItem>,
}

#[derive(Deserialize)]
struct InputItem {
    id: String,
    text: String,
}

#[derive(Serialize)]
struct Response {
    model_id: String,
    dimensions: usize,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    items: Vec<OutputItem>,
    #[serde(skip_serializing_if = "Option::is_none")]
    sparse_items: Option<Vec<SparseOutputItem>>,
}

#[derive(Serialize)]
struct OutputItem {
    id: String,
    embedding: Vec<f32>,
}

#[derive(Serialize)]
struct SparseOutputItem {
    id: String,
    indices: Vec<u32>,
    weights: Vec<f32>,
}

#[derive(Default)]
struct LoadedModels {
    dense: Option<LoadedDenseModel>,
    sparse: Option<LoadedSparseModel>,
}

struct LoadedDenseModel {
    id: String,
    model: StaticModel,
}

struct LoadedSparseModel {
    id: String,
    model: SparseStaticModel,
}

fn main() {
    if let Err(error) = run() {
        eprintln!("notes-embeddings: {error:#}");
        std::process::exit(1);
    }
}

fn run() -> Result<()> {
    let serve = match std::env::args().skip(1).collect::<Vec<_>>().as_slice() {
        [] => false,
        [arg] if arg == "--serve" => true,
        [arg] if arg == "--probe-sparse" => return probe_sparse_model(),
        [arg] if arg == "--benchmark-sparse" => return benchmark_sparse_model(),
        _ => bail!("usage: notes-embeddings [--serve|--probe-sparse|--benchmark-sparse]"),
    };
    if serve {
        serve_requests()
    } else {
        handle_one_shot()
    }
}

fn handle_one_shot() -> Result<()> {
    let mut input = String::new();
    io::stdin()
        .take((MAX_INPUT_BYTES + 1) as u64)
        .read_to_string(&mut input)
        .context("read worker request from stdin")?;
    if input.len() > MAX_INPUT_BYTES {
        bail!("worker request exceeds the 2 MiB limit");
    }

    let request = parse_request(&input)?;
    let mut models = LoadedModels::default();
    let response = encode_request(request, &mut models)?;
    let mut writer = BufWriter::new(io::stdout().lock());
    write_response(&mut writer, &response)
}

// Persistent mode keeps both models in one process. The existing idle-worker
// policy therefore releases dense and sparse model memory together.
fn serve_requests() -> Result<()> {
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut reader = BufReader::new(stdin.lock());
    let mut writer = BufWriter::new(stdout.lock());
    let mut models = LoadedModels::default();

    while let Some(line) = read_request_line(&mut reader)? {
        if line.trim().is_empty() {
            continue;
        }
        let request = parse_request(&line)?;
        let response = encode_request(request, &mut models)?;
        write_response(&mut writer, &response)?;
    }
    Ok(())
}

fn parse_request(input: &str) -> Result<Request> {
    let request: Request = serde_json::from_str(input).context("decode worker request JSON")?;
    validate_request(&request)?;
    Ok(request)
}

fn validate_request(request: &Request) -> Result<()> {
    if request.items.is_empty() || request.items.len() > MAX_ITEMS {
        bail!("worker request must contain between 1 and {MAX_ITEMS} items");
    }
    if let Some(mode) = request.mode.as_deref() {
        if !matches!(mode, "dense" | "sparse_query" | "sparse_document") {
            bail!("unsupported worker mode: {mode}");
        }
    }
    for item in &request.items {
        if item.id.is_empty() || item.id.len() > 128 {
            bail!("each item requires a valid note ID");
        }
        if item.text.is_empty() || item.text.len() > MAX_TEXT_BYTES {
            bail!("each item text must contain between 1 and {MAX_TEXT_BYTES} bytes");
        }
    }
    Ok(())
}

fn configured_model_id(value: Option<String>, default: &str, variable: &str) -> Result<String> {
    let value = value.unwrap_or_else(|| default.to_string());
    let value = value.trim();
    if value.is_empty() || value.len() > 256 {
        bail!("{variable} must contain between 1 and 256 bytes");
    }
    Ok(value.to_string())
}

fn load_dense_model() -> Result<LoadedDenseModel> {
    let model_id = configured_model_id(
        std::env::var("EMBEDDING_MODEL").ok(),
        DEFAULT_MODEL_ID,
        "EMBEDDING_MODEL",
    )?;
    let model = StaticModel::from_pretrained(&model_id, None, None, None)
        .context("load dense Model2Vec model from Hugging Face cache or Hub")?
        .quantize_int8();
    if model.dim() == 0 {
        bail!("loaded dense model reports zero embedding dimensions");
    }
    Ok(LoadedDenseModel {
        id: model_id,
        model,
    })
}

fn load_sparse_model() -> Result<LoadedSparseModel> {
    let model_id = configured_model_id(
        std::env::var("SPARSE_RETRIEVAL_MODEL").ok(),
        DEFAULT_SPARSE_MODEL_ID,
        "SPARSE_RETRIEVAL_MODEL",
    )?;
    let model = SparseStaticModel::from_pretrained(&model_id, None, None)
        .context("load sparse Model2Vec model from Hugging Face cache or Hub")?;
    if model.dim() == 0 {
        bail!("loaded sparse model reports zero vocabulary dimensions");
    }
    if model.config().is_none() {
        bail!("loaded sparse model has no encoding configuration");
    }
    Ok(LoadedSparseModel {
        id: model_id,
        model,
    })
}

fn encode_request(request: Request, models: &mut LoadedModels) -> Result<Response> {
    match request.mode.as_deref().unwrap_or("dense") {
        "dense" => encode_dense_request(request, models),
        "sparse_query" => encode_sparse_request(request, models, SparseMode::Query),
        "sparse_document" => encode_sparse_request(request, models, SparseMode::Document),
        mode => bail!("unsupported worker mode: {mode}"),
    }
}

fn encode_dense_request(request: Request, models: &mut LoadedModels) -> Result<Response> {
    if models.dense.is_none() {
        models.dense = Some(load_dense_model()?);
    }
    let loaded = models
        .dense
        .as_ref()
        .context("dense model was not initialized")?;
    let dimensions = loaded.model.dim();
    let texts: Vec<String> = request.items.iter().map(|item| item.text.clone()).collect();
    let embeddings = loaded.model.encode(&texts);

    if embeddings.len() != request.items.len() {
        bail!(
            "dense model returned {} embeddings for {} inputs",
            embeddings.len(),
            request.items.len()
        );
    }

    let mut items = Vec::with_capacity(request.items.len());
    for (source, embedding) in request.items.into_iter().zip(embeddings) {
        if embedding.len() != dimensions {
            bail!(
                "dense model returned {} dimensions for note {}",
                embedding.len(),
                source.id
            );
        }
        if embedding.iter().any(|value| !value.is_finite()) {
            bail!(
                "dense model returned a non-finite embedding for note {}",
                source.id
            );
        }
        items.push(OutputItem {
            id: source.id,
            embedding,
        });
    }

    Ok(Response {
        model_id: loaded.id.clone(),
        dimensions,
        items,
        sparse_items: None,
    })
}

#[derive(Clone, Copy)]
enum SparseMode {
    Query,
    Document,
}

fn encode_sparse_request(
    request: Request,
    models: &mut LoadedModels,
    mode: SparseMode,
) -> Result<Response> {
    if models.sparse.is_none() {
        models.sparse = Some(load_sparse_model()?);
    }
    let loaded = models
        .sparse
        .as_ref()
        .context("sparse model was not initialized")?;
    let config = *loaded
        .model
        .config()
        .context("sparse model config is unavailable")?;
    let dimensions = loaded.model.dim();
    let texts: Vec<String> = request.items.iter().map(|item| item.text.clone()).collect();

    let rows = match mode {
        SparseMode::Query => loaded
            .model
            .encode_query(&texts, config.max_length, config.norm_coefficient)
            .context("encode sparse queries")?,
        SparseMode::Document => loaded
            .model
            .encode_document(
                &texts,
                config.max_length,
                config.k1,
                config.length_exponent,
                config.pool_exponent,
            )
            .context("encode sparse documents")?,
    };

    if rows.indptr.len() != request.items.len() + 1 || rows.indices.len() != rows.data.len() {
        bail!("sparse model returned an invalid CSR structure");
    }

    let mut items = Vec::with_capacity(request.items.len());
    for (index, source) in request.items.into_iter().enumerate() {
        let start = rows.indptr[index];
        let end = rows.indptr[index + 1];
        if start > end || end > rows.indices.len() {
            bail!(
                "sparse model returned invalid row offsets for {}",
                source.id
            );
        }
        let indices = rows.indices[start..end].to_vec();
        let weights = rows.data[start..end].to_vec();
        if indices.iter().any(|&column| column as usize >= dimensions)
            || weights
                .iter()
                .any(|value| !value.is_finite() || *value < 0.0)
        {
            bail!("sparse model returned invalid values for {}", source.id);
        }
        items.push(SparseOutputItem {
            id: source.id,
            indices,
            weights,
        });
    }

    Ok(Response {
        model_id: loaded.id.clone(),
        dimensions,
        items: Vec::new(),
        sparse_items: Some(items),
    })
}

fn probe_sparse_model() -> Result<()> {
    let loaded = load_sparse_model()?;
    let config = *loaded
        .model
        .config()
        .context("sparse model config is unavailable")?;
    let query = loaded
        .model
        .encode_query(
            &["busca semântica em português brasileiro"],
            config.max_length,
            config.norm_coefficient,
        )
        .context("probe sparse query encoding")?;
    let documents = loaded
        .model
        .encode_document(
            &[
                "O Notes Core organiza notas e pesquisa informações em português.",
                "Uma receita simples de bolo de chocolate.",
            ],
            config.max_length,
            config.k1,
            config.length_exponent,
            config.pool_exponent,
        )
        .context("probe sparse document encoding")?;
    if query.indptr.len() != 2 || documents.indptr.len() != 3 {
        bail!("sparse probe returned unexpected CSR row counts");
    }
    println!(
        "{{\"model_id\":\"{}\",\"dimensions\":{},\"query_nonzeros\":{},\"document_nonzeros\":{}}}",
        loaded.id,
        loaded.model.dim(),
        query.indices.len(),
        documents.indices.len()
    );
    Ok(())
}

// A tiny labelled Portuguese fixture is a smoke benchmark, not a substitute
// for evaluation on the user's own notes. It measures load/encoding costs and
// whether sparse scores retrieve the hand-labelled documents for each query.
fn benchmark_sparse_model() -> Result<()> {
    const REPEATS: usize = 30;
    const TOP_K: usize = 5;

    let load_started = Instant::now();
    let loaded = load_sparse_model()?;
    let load_ms = load_started.elapsed().as_secs_f64() * 1000.0;
    let config = *loaded
        .model
        .config()
        .context("sparse model config is unavailable")?;

    let documents = vec![
        "Docker usa volumes para persistir dados mesmo depois que o container é removido.",
        "Containers executam aplicações isoladas a partir de imagens e dependências.",
        "SQLite usa WAL para melhorar a concorrência entre leitores e escritores.",
        "Embeddings densos ajudam a encontrar notas semanticamente relacionadas pelo significado.",
        "A recuperação esparsa expande termos e melhora a busca lexical em português brasileiro.",
        "Git organiza versões de arquivos usando commits, branches e merges.",
        "GitHub Actions executa integração contínua, testes automatizados e publicação de imagens.",
        "Uma API em Go recebe requisições HTTP e persiste dados em um banco de dados.",
    ];
    let queries = vec![
        ("armazenamento persistente de dados em containers", vec![0]),
        ("concorrência entre leitura e escrita no SQLite", vec![2]),
        ("encontrar notas com significado parecido", vec![3]),
        (
            "pesquisa lexical por palavras relacionadas em português",
            vec![4],
        ),
        ("histórico de versões com commits e ramificações", vec![5]),
        ("pipeline automatizado de integração contínua", vec![6]),
        ("serviço HTTP escrito em Go com persistência", vec![7]),
    ];

    let document_started = Instant::now();
    let encoded_documents = loaded
        .model
        .encode_document(
            &documents,
            config.max_length,
            config.k1,
            config.length_exponent,
            config.pool_exponent,
        )
        .context("encode benchmark documents")?;
    let document_encode_ms = document_started.elapsed().as_secs_f64() * 1000.0;

    let query_texts: Vec<&str> = queries.iter().map(|(query, _)| *query).collect();
    let query_started = Instant::now();
    let encoded_queries = loaded
        .model
        .encode_query(&query_texts, config.max_length, config.norm_coefficient)
        .context("encode benchmark queries")?;
    let query_encode_ms = query_started.elapsed().as_secs_f64() * 1000.0;

    let mut reciprocal_rank = 0.0;
    let mut recall = 0.0;
    let mut ndcg = 0.0;
    let mut evaluated_queries = 0usize;
    for (query_index, (_, relevant_documents)) in queries.iter().enumerate() {
        let mut ranked: Vec<(usize, f32)> = (0..documents.len())
            .map(|document_index| {
                (
                    document_index,
                    sparse_row_dot(
                        &encoded_queries,
                        query_index,
                        &encoded_documents,
                        document_index,
                    ),
                )
            })
            .filter(|(_, score)| *score > 0.0)
            .collect();
        ranked.sort_by(|left, right| {
            right
                .1
                .total_cmp(&left.1)
                .then_with(|| left.0.cmp(&right.0))
        });

        let top: Vec<usize> = ranked.iter().take(TOP_K).map(|(index, _)| *index).collect();
        let hits = top
            .iter()
            .filter(|index| relevant_documents.contains(index))
            .count();
        recall += hits as f64 / relevant_documents.len() as f64;

        let first_relevant = top
            .iter()
            .position(|index| relevant_documents.contains(index));
        if let Some(rank) = first_relevant {
            reciprocal_rank += 1.0 / (rank + 1) as f64;
            ndcg += 1.0 / ((rank + 2) as f64).log2();
        }
        evaluated_queries += 1;
    }

    let repeat_started = Instant::now();
    for _ in 0..REPEATS {
        let _ = loaded
            .model
            .encode_document(
                &documents,
                config.max_length,
                config.k1,
                config.length_exponent,
                config.pool_exponent,
            )
            .context("repeat document encoding benchmark")?;
    }
    let repeated_document_time = repeat_started.elapsed().as_secs_f64() * 1000.0 / REPEATS as f64;

    let repeat_query_started = Instant::now();
    for _ in 0..REPEATS {
        let _ = loaded
            .model
            .encode_query(&query_texts, config.max_length, config.norm_coefficient)
            .context("repeat query encoding benchmark")?;
    }
    let repeated_query_time =
        repeat_query_started.elapsed().as_secs_f64() * 1000.0 / REPEATS as f64;

    let document_nonzeros = encoded_documents.indices.len();
    let query_nonzeros = encoded_queries.indices.len();
    let result = serde_json::json!({
        "model_id": loaded.id,
        "vocabulary_dimensions": loaded.model.dim(),
        "documents": documents.len(),
        "queries": evaluated_queries,
        "load_ms": load_ms,
        "document_encode_batch_ms": document_encode_ms,
        "query_encode_batch_ms": query_encode_ms,
        "document_encode_mean_ms": repeated_document_time,
        "query_encode_mean_ms": repeated_query_time,
        "document_nonzeros": document_nonzeros,
        "query_nonzeros": query_nonzeros,
        "average_document_nonzeros": document_nonzeros as f64 / documents.len() as f64,
        "average_query_nonzeros": query_nonzeros as f64 / query_texts.len() as f64,
        "recall_at_5": recall / evaluated_queries as f64,
        "mrr_at_5": reciprocal_rank / evaluated_queries as f64,
        "ndcg_at_5": ndcg / evaluated_queries as f64,
        "fixture_note": "small hand-labelled smoke fixture; not a general quality benchmark"
    });
    println!("{result}");
    Ok(())
}

fn sparse_row_dot(
    queries: &model2vec_rs::sparse::SparseRows,
    query_index: usize,
    documents: &model2vec_rs::sparse::SparseRows,
    document_index: usize,
) -> f32 {
    let mut query_position = queries.indptr[query_index];
    let query_end = queries.indptr[query_index + 1];
    let mut document_position = documents.indptr[document_index];
    let document_end = documents.indptr[document_index + 1];
    let mut score = 0.0;

    while query_position < query_end && document_position < document_end {
        let query_term = queries.indices[query_position];
        let document_term = documents.indices[document_position];
        if query_term == document_term {
            score += queries.data[query_position] * documents.data[document_position];
            query_position += 1;
            document_position += 1;
        } else if query_term < document_term {
            query_position += 1;
        } else {
            document_position += 1;
        }
    }
    score
}

fn write_response<W: Write>(writer: &mut W, response: &Response) -> Result<()> {
    serde_json::to_writer(&mut *writer, response).context("write embedding response JSON")?;
    writer
        .write_all(b"\n")
        .context("write embedding response terminator")?;
    writer.flush().context("flush embedding response")?;
    Ok(())
}

fn read_request_line<R: BufRead>(reader: &mut R) -> Result<Option<String>> {
    let mut bytes = Vec::new();
    loop {
        let available = reader
            .fill_buf()
            .context("read worker request from stdin")?;
        if available.is_empty() {
            if bytes.is_empty() {
                return Ok(None);
            }
            break;
        }
        if let Some(position) = available.iter().position(|&byte| byte == b'\n') {
            if bytes.len() + position > MAX_INPUT_BYTES {
                bail!("worker request exceeds the 2 MiB limit");
            }
            bytes.extend_from_slice(&available[..position]);
            reader.consume(position + 1);
            break;
        }
        let length = available.len();
        if bytes.len() + length > MAX_INPUT_BYTES {
            bail!("worker request exceeds the 2 MiB limit");
        }
        bytes.extend_from_slice(available);
        reader.consume(length);
    }
    if bytes.last() == Some(&b'\r') {
        bytes.pop();
    }
    if bytes.len() > MAX_INPUT_BYTES {
        bail!("worker request exceeds the 2 MiB limit");
    }
    let line = String::from_utf8(bytes).context("worker request is not valid UTF-8")?;
    Ok(Some(line))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Cursor;

    fn request_with(items: Vec<InputItem>) -> Request {
        Request { mode: None, items }
    }

    fn input(id: &str, text: &str) -> InputItem {
        InputItem {
            id: id.to_string(),
            text: text.to_string(),
        }
    }

    #[test]
    fn model_ids_use_expected_defaults_and_trim_overrides() {
        assert_eq!(
            configured_model_id(None, DEFAULT_MODEL_ID, "EMBEDDING_MODEL").unwrap(),
            "altomar-br/pititinga-1"
        );
        assert_eq!(
            configured_model_id(None, DEFAULT_SPARSE_MODEL_ID, "SPARSE_RETRIEVAL_MODEL").unwrap(),
            "altomar-br/ambore-1"
        );
        assert_eq!(
            configured_model_id(
                Some("  owner/model  ".to_string()),
                DEFAULT_MODEL_ID,
                "EMBEDDING_MODEL"
            )
            .unwrap(),
            "owner/model"
        );
        assert!(
            configured_model_id(Some("   ".to_string()), DEFAULT_MODEL_ID, "EMBEDDING_MODEL")
                .is_err()
        );
    }

    #[test]
    fn request_mode_defaults_to_dense_and_accepts_sparse_modes() {
        let dense =
            parse_request(r#"{"items":[{"id":"n1","text":"ola"}]}"#).expect("valid dense request");
        assert_eq!(dense.mode, None);
        assert!(
            parse_request(r#"{"mode":"sparse_query","items":[{"id":"q","text":"ola"}]}"#).is_ok()
        );
        assert!(
            parse_request(r#"{"mode":"sparse_document","items":[{"id":"n","text":"ola"}]}"#)
                .is_ok()
        );
        assert!(parse_request(r#"{"mode":"unknown","items":[{"id":"n","text":"ola"}]}"#).is_err());
    }

    #[test]
    fn validates_request_limits() {
        let valid = request_with(vec![input("note-1", "conteudo")]);
        assert!(validate_request(&valid).is_ok());
        assert!(validate_request(&request_with(Vec::new())).is_err());
        let too_many = (0..=MAX_ITEMS)
            .map(|index| input(&format!("note-{index}"), "texto"))
            .collect();
        assert!(validate_request(&request_with(too_many)).is_err());
        assert!(validate_request(&request_with(vec![input("", "texto")])).is_err());
        assert!(validate_request(&request_with(vec![input(&"x".repeat(129), "texto")])).is_err());
        assert!(validate_request(&request_with(vec![input("note-1", "")])).is_err());
        let oversized = "x".repeat(MAX_TEXT_BYTES + 1);
        assert!(validate_request(&request_with(vec![input("note-1", &oversized)])).is_err());
    }

    #[test]
    fn parses_and_rejects_invalid_json() {
        let request =
            parse_request(r#"{"items":[{"id":"n1","text":"ola"}]}"#).expect("valid request");
        assert_eq!(request.items.len(), 1);
        assert_eq!(request.items[0].id, "n1");
        assert!(parse_request("not json").is_err());
        assert!(parse_request(r#"{"items":[]}"#).is_err());
    }

    #[test]
    fn reads_line_delimited_requests_until_eof() {
        let mut reader = Cursor::new(b"{\"a\":1}\r\n\n{\"b\":2}\n{\"c\":3}".to_vec());
        assert_eq!(
            read_request_line(&mut reader).unwrap().as_deref(),
            Some("{\"a\":1}")
        );
        assert_eq!(read_request_line(&mut reader).unwrap().as_deref(), Some(""));
        assert_eq!(
            read_request_line(&mut reader).unwrap().as_deref(),
            Some("{\"b\":2}")
        );
        assert_eq!(
            read_request_line(&mut reader).unwrap().as_deref(),
            Some("{\"c\":3}")
        );
        assert_eq!(read_request_line(&mut reader).unwrap(), None);
    }

    #[test]
    fn rejects_oversized_line_and_invalid_utf8() {
        let mut oversized = Cursor::new(vec![b'a'; MAX_INPUT_BYTES + 1]);
        assert!(read_request_line(&mut oversized).is_err());
        let mut invalid = Cursor::new(vec![0xff, 0xfe, b'\n']);
        assert!(read_request_line(&mut invalid).is_err());
    }
}
