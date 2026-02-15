# govec

Semantic code search for Go microservices. Index Go source into a local vector database and search with natural language queries.

govec extracts functions, methods, structs, and interfaces from Go source using `go/ast`, enriches them with type metadata (parameters, return types, interface satisfaction, call graphs), embeds with [BAAI/bge-small-en-v1.5](https://huggingface.co/BAAI/bge-small-en-v1.5), and stores in [LanceDB](https://lancedb.github.io/lancedb/) for fast vector similarity search.

## Quick start

```bash
# Build the Docker image (recommended — handles all native dependencies)
make docker-build

# Index a Go project
docker run --rm --platform linux/amd64 \
  -v /path/to/your/project:/data/project \
  -v ~/.cache/govec:/root/.cache/govec \
  govec:dev index --name myproject --path /data/project

# Search
docker run --rm --platform linux/amd64 \
  -v ~/.cache/govec:/root/.cache/govec \
  govec:dev search "handle order creation"
```

## Commands

| Command | Description |
|---------|-------------|
| `govec index --name <name> --path <path>` | Index a project's Go source files |
| `govec search <query>` | Search across all indexed projects |
| `govec status` | Show indexed projects and chunk counts |
| `govec drop <name>` | Remove a project's index |

### Search flags

```
-s, --service   Filter results to a specific service
-t, --type      Filter by chunk type (function, method, struct, interface)
-n, --limit     Number of results (default 10)
    --json      Output as JSON
-v, --verbose   Show full code snippets, call graph info
```

### Global flags

```
--data-dir    Data directory (default ~/.cache/govec)
--model       Embedding model name (default BAAI/bge-small-en-v1.5)
--batch-size  Embedding batch size (default 32)
```

## What gets indexed

govec extracts these chunk types from `.go` files (excluding `_test.go`):

- **Functions** and **methods** — with parameter types, return types, and outgoing calls
- **Structs** — with detected interface satisfaction (e.g. `Bridge implements KafkaConsumer`)
- **Interfaces** — with method signatures for satisfaction matching

Each chunk is enriched with a preamble that includes type metadata, improving search relevance for queries like "what implements KafkaConsumer" or "functions that return error".

## Architecture

```
Extract (go/ast) → Enrich (type analysis) → Embed (hugot/ORT) → Store (LanceDB)
```

Pipeline components are pluggable via a registry pattern:

| Component | Interface | Implementations |
|-----------|-----------|-----------------|
| Extractor | `pipeline.Extractor` | `GoASTExtractor` |
| Enricher | `pipeline.Enricher` | `BasicEnricher`, `GoTypeEnricher` |
| Embedder | `pipeline.Embedder` | `HugotEmbedder` |
| VectorStore | `pipeline.VectorStore` | `store.Store` (LanceDB) |
| Reranker | `pipeline.Reranker` | `NoOpReranker` |

### Project layout

```
cmd/                    CLI commands (cobra)
internal/
  extract/              AST-based chunk extraction
  enrich/               Preamble building, type enrichment
  embed/                Embedding via hugot (ONNX Runtime)
  store/                LanceDB vector storage
  pipeline/             Core types, registry, indexer, searcher
  rerank/               Search result reranking
testdata/sample/        Sample Go files for testing
```

## Building

### Docker (recommended)

The binary requires native libraries (ONNX Runtime, libtokenizers, LanceDB) that are easiest to get via the multi-stage Docker build:

```bash
make docker-build    # Build runtime image (govec:dev)
make build           # Extract binary + libs to dist/
```

### Local development

Individual packages compile without native libs:

```bash
go build ./internal/...   # Compile check (no linking)
make test                 # Pure Go unit tests
```

Full binary and ORT-dependent tests require Docker:

```bash
make test-all             # Requires native libs (Docker only)
```

## Configuration

Optional config file at `~/.config/govec/config.yaml`:

```yaml
data_dir: ~/.cache/govec
model: BAAI/bge-small-en-v1.5
batch_size: 32
```

## Dependencies

| Dependency | Purpose |
|------------|---------|
| [hugot](https://github.com/knights-analytics/hugot) v0.5.3 | ONNX Runtime embedding inference |
| [lancedb-go](https://github.com/lancedb/lancedb-go) v0.1.2 | Vector storage and search |
| [Apache Arrow](https://github.com/apache/arrow/go) v17 | Columnar data format for LanceDB |
| [cobra](https://github.com/spf13/cobra) | CLI framework |
| [viper](https://github.com/spf13/viper) | Configuration management |
