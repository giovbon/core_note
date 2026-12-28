use anyhow::{Context, Result, bail};
use model2vec_rs::model::StaticModel;
use serde::{Deserialize, Serialize};
use std::io::{self, Read};

const MODEL_ID: &str = "minishlab/blink-multilingual-64M-int8";
const EXPECTED_DIMENSIONS: usize = 256;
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
    model_id: &'static str,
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
    let mut input = String::new();
    io::stdin()
        .take((MAX_INPUT_BYTES + 1) as u64)
        .read_to_string(&mut input)
        .context("read worker request from stdin")?;
    if input.len() > MAX_INPUT_BYTES {
        bail!("worker request exceeds the 2 MiB limit");
    }

    let request: Request = serde_json::from_str(&input).context("decode worker request JSON")?;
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

    // Load the model only for this batch. The Hub cache avoids downloading
    // its files again on subsequent invocations.
    let model = StaticModel::from_pretrained(MODEL_ID, None, None, None)
        .context("load Model2Vec model from Hugging Face cache or Hub")?;
    let texts: Vec<String> = request.items.iter().map(|item| item.text.clone()).collect();
    let embeddings = model.encode(&texts);

    if model.dim() != EXPECTED_DIMENSIONS {
        bail!(
            "unexpected model dimensions: got {}, expected {}",
            model.dim(),
            EXPECTED_DIMENSIONS
        );
    }
    if embeddings.len() != request.items.len() {
        bail!(
            "model returned {} embeddings for {} inputs",
            embeddings.len(),
            request.items.len()
        );
    }

    let mut items = Vec::with_capacity(request.items.len());
    for (source, embedding) in request.items.into_iter().zip(embeddings) {
        if embedding.len() != EXPECTED_DIMENSIONS {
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

    serde_json::to_writer(
        io::stdout().lock(),
        &Response {
            model_id: MODEL_ID,
            dimensions: EXPECTED_DIMENSIONS,
            items,
        },
    )
    .context("write embedding response JSON")?;
    println!();
    Ok(())
}
