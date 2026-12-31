APP=notes-core
DB?=./data/notes.db

.PHONY: dev build test test-backend test-frontend test-rust test-e2e bench bench-scale bench-hybrid-search bench-embeddings tidy check-deps

dev:
	./run.sh

tidy:
	cd backend && go mod tidy
	cd frontend && npm ci --no-audit --no-fund

check-deps:
	node scripts/check-dependency-policy.mjs

build:
	cd frontend && npm ci --no-audit --no-fund && npm run build
	mkdir -p dist
	cd backend && go build -o ../dist/$(APP) ./cmd/server

test-backend:
	mkdir -p backend/internal/web/dist
	touch backend/internal/web/dist/.placeholder
	cd backend && go test ./...

test-frontend:
	cd frontend && npm test

test-rust:
	cargo test --locked --manifest-path embedding-worker/Cargo.toml

test: test-backend test-frontend test-rust

test-e2e:
	cd frontend && npm run test:e2e

bench:
	cd backend && go test -run '^$$' -bench '^BenchmarkSQLiteReadPaths$$' -benchmem -benchtime=2s ./internal/database

bench-scale:
	cd backend && go run ./cmd/perf-scale

bench-hybrid-search:
	cd backend && go test -run '^$$' -bench '^BenchmarkHybridSearchCandidates$$' -benchmem -benchtime=1s ./internal/httpapi

bench-embeddings:
	cd embedding-worker && cargo build --locked --release
	cd backend && go test -run '^$' -bench '^BenchmarkEmbeddingPipeline$' -benchmem -benchtime=1s ./internal/semantic
