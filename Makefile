APP=notes-core
DB?=./data/notes.db

.PHONY: dev build test test-backend test-frontend test-rust test-e2e bench bench-embeddings tidy

dev:
	./run.sh

tidy:
	cd backend && go mod tidy
	cd frontend && npm install

build:
	cd frontend && npm install && npm run build
	mkdir -p dist
	cd backend && go build -o ../dist/$(APP) ./cmd/server

test-backend:
	cd backend && go test ./...

test-frontend:
	cd frontend && npm test

test-rust:
	cargo test --manifest-path embedding-worker/Cargo.toml

test: test-backend test-frontend test-rust

test-e2e:
	cd frontend && npm run test:e2e

bench:
	cd backend && go test -run '^$$' -bench '^BenchmarkSQLiteReadPaths$$' -benchmem -benchtime=2s ./internal/database

bench-embeddings:
	cd embedding-worker && cargo build --release
	cd backend && go test -run '^$$' -bench '^BenchmarkEmbeddingPipeline$$' -benchmem -benchtime=1s ./internal/semantic
