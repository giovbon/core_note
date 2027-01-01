use anyhow::{Context, Result, bail};
use hf_hub::{Repo, RepoType, api::sync::Api};
use model2vec_rs::model::StaticModel;
use serde::{Deserialize, Serialize};
use std::io::{self, BufRead, BufReader, BufWriter, Read, Write};
use std::path::Path;

const DEFAULT_MODEL_ID: &str = "altomar-br/pititinga-1";
const MAX_INPUT_BYTES: usize = 2 * 1024 * 1024;
const MAX_ITEMS: usize = 32;
const MAX_TEXT_BYTES: usize = 16 * 1024;

#[derive(Deserialize)]
struct Request {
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
    model_revision: String,
    dimensions: usize,
    items: Vec<OutputItem>,
}

#[derive(Serialize)]
struct OutputItem {
    id: String,
    embedding: Vec<f32>,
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
        _ => bail!("usage: notes-embeddings [--serve]"),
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
    let mut model = None;
    let response = encode_request(request, &mut model)?;
    let mut writer = BufWriter::new(io::stdout().lock());
    write_response(&mut writer, &response)
}

// Persistent mode: the parent backend keeps this process alive and exchanges
// one JSON request and one JSON response line per batch. The model is loaded
// once and reused, which avoids paying its startup cost for every batch.
fn serve_requests() -> Result<()> {
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut reader = BufReader::new(stdin.lock());
    let mut writer = BufWriter::new(stdout.lock());
    let mut model = None;

    while let Some(line) = read_request_line(&mut reader)? {
        if line.trim().is_empty() {
            continue;
        }
        let request = parse_request(&line)?;
        let response = encode_request(request, &mut model)?;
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

struct LoadedModel {
    id: String,
    revision: String,
    model: StaticModel,
}

fn configured_model_id(value: Option<String>) -> Result<String> {
    let value = value.unwrap_or_else(|| DEFAULT_MODEL_ID.to_string());
    let value = value.trim();
    if value.is_empty() || value.len() > 256 {
        bail!("EMBEDDING_MODEL must contain between 1 and 256 bytes");
    }
    Ok(value.to_string())
}

fn configured_model_revision(value: Option<String>) -> Result<Option<String>> {
    let Some(value) = value else {
        return Ok(None);
    };
    let value = value.trim();
    if value.is_empty() {
        return Ok(None);
    }
    if !is_valid_model_revision(value) {
        bail!("EMBEDDING_MODEL_REVISION must be a full 40-character hexadecimal commit SHA");
    }
    Ok(Some(value.to_ascii_lowercase()))
}

fn is_valid_model_revision(value: &str) -> bool {
    value.len() == 40 && value.bytes().all(|byte| byte.is_ascii_hexdigit())
}

fn load_model() -> Result<LoadedModel> {
    let model_id = configured_model_id(std::env::var("EMBEDDING_MODEL").ok())?;
    let requested_revision =
        configured_model_revision(std::env::var("EMBEDDING_MODEL_REVISION").ok())?;

    // Local model directories remain supported, but their identity must be
    // supplied explicitly because there is no Hub commit to resolve.
    if Path::new(&model_id).is_dir() {
        let revision = requested_revision.context(
            "local model directories require EMBEDDING_MODEL_REVISION with a stable 40-character SHA",
        )?;
        let model = StaticModel::from_pretrained(&model_id, None, None, None)
            .context("load local Model2Vec model")?
            .quantize_int8();
        if model.dim() == 0 {
            bail!("loaded model reports zero embedding dimensions");
        }
        return Ok(LoadedModel {
            id: model_id,
            revision,
            model,
        });
    }

    // Resolve floating refs such as "main" once, then load only from the
    // immutable snapshot directory named by Hugging Face's resolved commit.
    // On later starts the Go backend supplies that saved SHA as the revision.
    let requested = requested_revision
        .clone()
        .unwrap_or_else(|| "main".to_string());
    let api = Api::new().context("create Hugging Face Hub client")?;
    let repo = api.repo(Repo::with_revision(
        model_id.clone(),
        RepoType::Model,
        requested.clone(),
    ));
    let config_path = repo
        .get("config.json")
        .context("download Model2Vec config.json")?;
    let tokenizer_path = repo
        .get("tokenizer.json")
        .context("download Model2Vec tokenizer.json")?;
    let weights_path = repo
        .get("model.safetensors")
        .context("download Model2Vec weights")?;
    let snapshot_dir = config_path
        .parent()
        .context("config.json has no snapshot directory")?;
    if tokenizer_path.parent() != Some(snapshot_dir) || weights_path.parent() != Some(snapshot_dir)
    {
        bail!("Hugging Face files were not resolved from the same model snapshot");
    }
    let revision = snapshot_dir
        .file_name()
        .and_then(|value| value.to_str())
        .context("Hugging Face cache path does not contain a resolved commit SHA")?
        .to_ascii_lowercase();
    if !is_valid_model_revision(&revision) {
        bail!("Hugging Face returned an invalid model revision {revision:?}");
    }
    if let Some(expected) = requested_revision {
        if revision != expected {
            bail!("Hugging Face resolved revision {revision}, but {expected} was requested");
        }
    }

    let local_snapshot = snapshot_dir
        .to_str()
        .context("Hugging Face snapshot path is not valid UTF-8")?;
    let model = StaticModel::from_pretrained(local_snapshot, None, None, None)
        .context("load Model2Vec model from the pinned Hugging Face snapshot")?
        .quantize_int8();
    if model.dim() == 0 {
        bail!("loaded model reports zero embedding dimensions");
    }
    Ok(LoadedModel {
        id: model_id,
        revision,
        model,
    })
}

fn encode_request(request: Request, model: &mut Option<LoadedModel>) -> Result<Response> {
    if model.is_none() {
        *model = Some(load_model()?);
    }
    let loaded = model
        .as_ref()
        .context("embedding model was not initialized")?;
    let dimensions = loaded.model.dim();
    let texts: Vec<String> = request.items.iter().map(|item| item.text.clone()).collect();
    let embeddings = loaded.model.encode(&texts);

    if embeddings.len() != request.items.len() {
        bail!(
            "model returned {} embeddings for {} inputs",
            embeddings.len(),
            request.items.len()
        );
    }

    let mut items = Vec::with_capacity(request.items.len());
    for (source, embedding) in request.items.into_iter().zip(embeddings) {
        if embedding.len() != dimensions {
            bail!(
                "model returned {} dimensions for note {}",
                embedding.len(),
                source.id
            );
        }
        if embedding.iter().any(|value| !value.is_finite()) {
            bail!(
                "model returned a non-finite embedding for note {}",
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
        model_revision: loaded.revision.clone(),
        dimensions,
        items,
    })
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
        Request { items }
    }

    fn input(id: &str, text: &str) -> InputItem {
        InputItem {
            id: id.to_string(),
            text: text.to_string(),
        }
    }

    #[test]
    fn model_id_uses_pititinga_by_default_and_trims_override() {
        assert_eq!(configured_model_id(None).unwrap(), "altomar-br/pititinga-1");
        assert_eq!(
            configured_model_id(Some("  owner/model  ".to_string())).unwrap(),
            "owner/model"
        );
        assert!(configured_model_id(Some("   ".to_string())).is_err());
    }

    #[test]
    fn model_revision_requires_a_full_commit_sha() {
        let valid = "0123456789abcdef0123456789abcdef01234567";
        assert!(is_valid_model_revision(valid));
        assert!(is_valid_model_revision(&valid.to_ascii_uppercase()));
        assert!(!is_valid_model_revision("main"));
        assert!(!is_valid_model_revision("1234"));
        assert!(!is_valid_model_revision(
            "g123456789abcdef0123456789abcdef01234567"
        ));
        assert_eq!(configured_model_revision(None).unwrap(), None);
        assert_eq!(
            configured_model_revision(Some(format!("  {valid}  "))).unwrap(),
            Some(valid.to_string())
        );
        assert!(configured_model_revision(Some("main".to_string())).is_err());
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
