# AGENTS.md

Instructions for AI agents working on this codebase.

## Build and test

- **Local tests:** `make test` runs pure Go unit tests (no native deps needed)
- **Compile check:** `go build ./internal/...` and `go build ./cmd/...` verify compilation locally
- **Full build:** `make docker-build` produces a Docker image with all native dependencies. Must use `--platform linux/amd64` (dev machine is ARM Mac)
- **Full test suite:** `make test-all` requires native libs and only works in Docker

Always run `make test` before considering work complete. All tests must pass.

## Architecture

The pipeline follows Extract -> Enrich -> Embed -> Store:

- **`internal/extract/`** — AST-based extraction from Go source files. `GoASTExtractor` produces `pipeline.Chunk` values with code, metadata, parameter types, return types, and call sites.
- **`internal/enrich/`** — Enrichers run in registration order. `BasicEnricher` builds the base preamble. `GoTypeEnricher` adds interface satisfaction, CalledBy resolution, and enhanced preamble lines.
- **`internal/embed/`** — `HugotEmbedder` wraps ONNX Runtime inference. Has a stub (`hugot_stub.go`) so the package compiles without the `ORT` build tag.
- **`internal/store/`** — LanceDB wrapper. Schema is defined in `buildSchema()`. Slice fields (params, returns, etc.) are stored as JSON-encoded strings.
- **`internal/pipeline/`** — Core types (`Chunk`, `SearchResult`, `ProjectMeta`), plugin interfaces (`Extractor`, `Enricher`, `Embedder`, `VectorStore`, `Reranker`), registry, indexer, and searcher.
- **`cmd/`** — Cobra CLI commands: `index`, `search`, `status`, `drop`.

## Key conventions

- **Plugin registration order matters.** Enrichers run sequentially in the order registered. `BasicEnricher` must come before `GoTypeEnricher`.
- **`ChunksByService`** in `ProjectMeta` gives enrichers pointer access to all chunks for cross-chunk analysis. It's populated in `indexer.go` after extraction, before enrichment.
- **Interface satisfaction** uses compact method signatures stored in interface chunks' `Params` field. Format: `"MethodName(paramCount)returnCount"`. This avoids re-parsing files during enrichment.
- **`exprString()`** in `goast.go` converts AST type expressions to readable strings. When adding new Go type support, extend this function.
- **LanceDB schema changes** require users to re-index (`govec drop <name> && govec index ...`). There is no migration mechanism.

## Testdata

`testdata/sample/` contains three Go files used by unit tests:

- `handler.go` — OrderHandler struct, NewOrderHandler function, HandleOrderCreated method
- `types.go` — OrderCreatedEvent, LineItem, Order structs; OrderRepository, BillingClient interfaces
- `bridge.go` — Bridge struct (implements KafkaConsumer), KafkaConsumer/NATSPublisher interfaces, HandleMessage/Poll/CommitOffset methods

When modifying extraction or enrichment logic, update testdata and corresponding tests in `internal/extract/goast_test.go` and `internal/enrich/gotype_test.go`.

## Docker considerations

- Base image is Ubuntu 24.04 (glibc 2.39 required by lancedb-go)
- `libtokenizers.a` must be the plain version from hugot releases (NOT the `-linux-amd64.a` variant)
- `--allow-multiple-definition` linker flag is required (two Rust static libs include duplicate symbols)
- `lancedb-go` has no `#cgo LDFLAGS` in its source — the `CGO_LDFLAGS` env var must be set at build time
- ORT dlopen looks for `onnxruntime.so` (not `libonnxruntime.so`) — the Dockerfile creates a symlink
