#!/usr/bin/env python3
"""Prepare pinned MTEB-BR retrieval datasets as newline-delimited JSON.

This is evaluation tooling only; it is not part of the Notes Core runtime.
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path
from typing import Any

from datasets import load_dataset

DATASETS = {
    "quati": {
        "repo": "MTEB-BR/quati-50k",
        "revision": "5cb87d9561d8ace807305f50e59a4b0af352da2e",
        "license": "CC-BY-4.0",
        "citation": "Bueno et al. (2024), Quati: A Brazilian Portuguese Information Retrieval Dataset from Native Speakers",
    },
    "faq_bacen": {
        "repo": "MTEB-BR/faq-bacen",
        "revision": "076d89a68a8b8d2f14e3161631c416ffe29b8463",
        "license": "Apache-2.0",
        "citation": "Itau-Unibanco FAQ_BACEN, reformulated as a retrieval task by MTEB-BR",
    },
}


def write_jsonl(path: Path, rows: Any, convert) -> int:
    count = 0
    with path.open("w", encoding="utf-8") as output:
        for row in rows:
            output.write(json.dumps(convert(row), ensure_ascii=False, separators=(",", ":")))
            output.write("\n")
            count += 1
    return count


def prepare(name: str, config: dict[str, str], output_dir: Path) -> dict[str, Any]:
    destination = output_dir / name
    destination.mkdir(parents=True, exist_ok=True)
    repo, revision = config["repo"], config["revision"]

    print(f"[{name}] loading pinned corpus {repo}@{revision}", flush=True)
    corpus = load_dataset(repo, "corpus", split="test", revision=revision)
    queries = load_dataset(repo, "queries", split="test", revision=revision)
    qrels = load_dataset(repo, "qrels", split="test", revision=revision)

    corpus_count = write_jsonl(
        destination / "corpus.jsonl",
        corpus,
        lambda row: {
            "id": str(row["_id"]),
            "title": str(row.get("title") or ""),
            "text": str(row.get("text") or ""),
        },
    )
    query_count = write_jsonl(
        destination / "queries.jsonl",
        queries,
        lambda row: {
            "id": str(row["_id"]),
            "text": str(row.get("text") or ""),
        },
    )
    qrel_count = write_jsonl(
        destination / "qrels.jsonl",
        qrels,
        lambda row: {
            "query_id": str(row["query-id"]),
            "corpus_id": str(row["corpus-id"]),
            "score": float(row["score"]),
        },
    )

    metadata = {
        "name": name,
        "repository": repo,
        "revision": revision,
        "license": config["license"],
        "citation": config["citation"],
        "corpus_documents": corpus_count,
        "queries": query_count,
        "qrels": qrel_count,
    }
    (destination / "metadata.json").write_text(
        json.dumps(metadata, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    print(json.dumps(metadata, ensure_ascii=False), flush=True)
    return metadata


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--output-dir", type=Path, required=True)
    parser.add_argument(
        "--datasets",
        nargs="+",
        choices=sorted(DATASETS),
        default=sorted(DATASETS),
    )
    args = parser.parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)

    summaries = [
        prepare(name, DATASETS[name], args.output_dir)
        for name in args.datasets
    ]
    (args.output_dir / "summary.json").write_text(
        json.dumps(summaries, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )


if __name__ == "__main__":
    main()
