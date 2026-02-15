# codesearch — Semantic Code Search for Go Microservices

## Problem

In a ~100 microservice Go codebase using event-driven architecture (Kafka, NATS) with
Kustomize-managed Kubernetes configs, understanding cross-service flows is extremely difficult.
Key behaviors are hidden in shared packages, messaging infrastructure abstracts away connections,
and the wiring between services is implicit through env vars and topic names.

LLM agents with ripgrep can find individual files by keyword but fail to discover indirect
connections — e.g. a Kafka ack that happens in a shared bridge package that never mentions the
specific topic name. Engineers waste real time getting wrong answers from AI assistants that
can't find the relevant code.

## Solution

A Go CLI tool that indexes Go source and Kustomize YAML into a local vector database,
enabling semantic search across the entire codebase. Natural language queries return ranked
results from all services simultaneously, surfacing code that's semantically related even
when it shares no keywords.

## Scale

```
Source code:           ~3 GB of Go source + Kustomize YAML
Lines:                 ~60 million (at ~50 bytes/line avg)
Extractable chunks:    ~2.5-3 million (functions, methods, structs, interfaces, YAML docs)

Per chunk:
  Raw code:            ~30 lines avg, ~1.5 KB
  Preamble:            ~200-500 bytes (after enrichment)
  Embedding input:     ~1-2 KB (preamble + code)
  Vector:              384 dims × 4 bytes = 1,536 bytes

Totals:
  Text to embed:       ~3-6 GB
  Vector storage:      3M × 384 × 4 = ~4.6 GB
  Metadata + index:    ~3-4 GB
  Total index on disk: ~8-10 GB

Performance targets:
  Full index:          ~25 min (hugot ORT, ~2000 chunks/sec, batched)
  Incremental re-index: seconds (content-hash skip, only changed files)
  Search (ANN):        ~5-10 ms (LanceDB IVF-PQ index)
  Search + rerank:     ~2-3 s (vector + GPT-4.1 rerank)
```

At this scale, brute-force cosine similarity is not viable (~500ms-1s scanning 4.6 GB
of floats per query). The pure Go hugot backend would take ~2.5 hours for initial index.
Both CGO dependencies (hugot ORT + lancedb-go) are required. A multi-stage Docker build
handles all native deps cleanly — `docker build` produces a single binary + .so files
that can be extracted and run anywhere.

## Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│                         INDEXING PIPELINE                           │
│                                                                     │
│   ┌──────────┐    ┌──────────┐    ┌──────────┐    ┌──────────┐    │
│   │ Extract  │───▶│ Enrich   │───▶│  Embed   │───▶│  Store   │    │
│   │          │    │          │    │          │    │          │    │
│   │ go/ast   │    │ preamble │    │  hugot   │    │ lancedb  │    │
│   │ go/types │    │ builder  │    │ bge-small│    │          │    │
│   │ yaml     │    │          │    │          │    │          │    │
│   └──────────┘    └──────────┘    └──────────┘    └──────────┘    │
│        ▲               ▲                                           │
│        │               │                                           │
│    PLUGGABLE       PLUGGABLE                                       │
│    EXTRACTORS      ENRICHERS                                       │
│                                                                     │
└─────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────┐
│                          SEARCH PIPELINE                            │
│                                                                     │
│   ┌──────────┐    ┌──────────┐    ┌──────────┐    ┌──────────┐    │
│   │  Query   │───▶│ Vector   │───▶│ Re-rank  │───▶│ Present  │    │
│   │  embed   │    │ search   │    │ (LLM)    │    │ results  │    │
│   │          │    │          │    │          │    │          │    │
│   │  hugot   │    │ lancedb  │    │ GPT-4.1  │    │ stdout/  │    │
│   │          │    │ top 50   │    │ top 10   │    │ JSON     │    │
│   └──────────┘    └──────────┘    └──────────┘    └──────────┘    │
│                                        ▲                           │
│                                        │                           │
│                                    OPTIONAL                        │
│                                   (--rerank)                       │
│                                                                     │
└─────────────────────────────────────────────────────────────────────┘
```

### Key Design Decision: Plugin Architecture via Interfaces

Every stage of the indexing pipeline is defined by a Go interface. The initial implementation
is minimal (raw code text, no enrichment). Custom enrichment — preambles, kustomize
cross-referencing, synthetic chunks — is injected by registering additional implementations
of these interfaces. No need to modify core code.

```go
// Extractor pulls chunks from source files
type Extractor interface {
    Name() string
    CanHandle(path string) bool
    Extract(ctx context.Context, path string) ([]Chunk, error)
}

// Enricher adds metadata/preamble to extracted chunks
type Enricher interface {
    Name() string
    Enrich(ctx context.Context, chunk *Chunk, meta *ProjectMeta) error
}

// Reranker reorders search results using an LLM or other logic
type Reranker interface {
    Name() string
    Rerank(ctx context.Context, query string, candidates []SearchResult) ([]SearchResult, error)
}
```

New extractors, enrichers, and rerankers are registered in a single place (`cmd/root.go`
or a `registry.go` file). This is the "OUR CODE" injection point — you write an enricher,
register it, done.

## Project Structure

```
codesearch/
├── PROJECT_PLAN.md
├── Dockerfile                          # Multi-stage: build deps → compile → runtime
├── Makefile                            # build, install, docker-build, docker-run, dev, test
├── go.mod
├── go.sum
├── main.go                         # CLI entry point
│
├── cmd/                            # CLI commands (cobra)
│   ├── root.go                     # Global flags, registry setup
│   ├── index.go                    # `codesearch index` command
│   ├── search.go                   # `codesearch search` command
│   ├── status.go                   # `codesearch status` command
│   └── drop.go                     # `codesearch drop` command
│
├── internal/
│   ├── pipeline/                   # Core pipeline types and orchestration
│   │   ├── types.go                # Chunk, ProjectMeta, SearchResult structs
│   │   ├── registry.go             # Extractor/Enricher/Reranker registration
│   │   ├── indexer.go              # Orchestrates: extract → enrich → embed → store
│   │   └── searcher.go             # Orchestrates: embed query → search → rerank
│   │
│   ├── extract/                    # Extractors (pluggable)
│   │   ├── goast.go                # Go AST extractor (go/ast + go/packages)
│   │   └── yaml.go                 # YAML file extractor (kustomize-aware)
│   │
│   ├── enrich/                     # Enrichers (pluggable) — "OUR CODE" goes here
│   │   ├── basic.go                # Default: file path, function name, package
│   │   ├── gotype.go               # Go type info: params, returns, implements
│   │   ├── kustomize.go            # Kustomize cross-reference injection
│   │   └── eventflow.go            # Synthetic event flow chunk generation
│   │
│   ├── embed/                      # Embedding service
│   │   └── hugot.go                # hugot/bge-small-en-v1.5 wrapper
│   │
│   ├── store/                      # Vector storage
│   │   └── lancedb.go              # LanceDB wrapper
│   │
│   └── rerank/                     # Rerankers (pluggable)
│       ├── none.go                 # No-op passthrough (default without --rerank)
│       └── llm.go                  # GPT-4.1 reranker via OpenAI-compatible API
│
├── pkg/                            # Public types if anything needs to be shared
│   └── types.go                    # Exported types for external tools/plugins
│
└── testdata/                       # Sample Go files + kustomize YAML for testing
    ├── order-service/
    ├── gateway-service/
    └── shared/pkg/messaging/
```

## Core Types

```go
// internal/pipeline/types.go

// Chunk is a single indexable unit of code or config.
type Chunk struct {
    // Identity
    ID        string   // deterministic hash of file_path + line range
    FilePath  string   // relative to project root
    LineStart int
    LineEnd   int

    // Classification
    ChunkType string   // "function", "method", "struct", "interface", "yaml_deployment", etc.
    Name      string   // function/struct/type name
    Package   string   // Go package or YAML kind
    Service   string   // derived from repo/directory name

    // Content
    Code     string    // raw source code of the chunk
    Preamble string    // natural language description (built by enrichers)

    // Go-specific metadata (populated by extractors/enrichers)
    Receiver   string            // method receiver type
    Params     []string          // parameter types
    Returns    []string          // return types
    Implements []string          // interfaces this type satisfies
    CallsOut   []string          // functions/methods this chunk calls
    CalledBy   []string          // known callers
    Imports    []string          // imported packages

    // Kustomize metadata (populated by kustomize enricher)
    EnvVars     map[string]string // env vars from kustomize for this service
    TopicHints  []string          // env vars that look like topic names
    ServiceDeps []string          // env vars that look like service URLs

    // Vector (populated by embedder)
    Vector []float32
}

// ProjectMeta holds cross-project metadata built during indexing.
// Enrichers read from this to inject cross-references.
type ProjectMeta struct {
    // Service → kustomize metadata (built by yaml extractor)
    Services map[string]*ServiceMeta

    // Tracks all chunks for cross-referencing during enrichment
    ChunksByService map[string][]*Chunk
}

type ServiceMeta struct {
    Name        string
    EnvVars     map[string]string
    Topics      []string
    ServiceDeps []string
    Replicas    int
}

// SearchResult is a chunk with relevance info attached.
type SearchResult struct {
    Chunk
    Score       float32   // vector similarity score
    Explanation string    // from reranker (if used)
}
```

## Phased Build Plan

### Phase 1: Walking Skeleton (2 days)

**Goal:** Index raw Go function text, search it, get results. Validates that
hugot + lancedb-go work together and the basic pipeline produces useful results.

**What gets built:**
- `cmd/` — CLI scaffolding with cobra (index, search, status, drop commands)
- `internal/extract/goast.go` — basic Go extractor using `go/ast` + `go/packages`
  - Extracts: functions, methods, type declarations (structs, interfaces)
  - Metadata: name, package, file path, line range, receiver type
  - Does NOT resolve types across packages yet
- `internal/enrich/basic.go` — minimal enricher
  - Preamble = "Go {function|method|struct} {Name} in package {pkg} ({file_path})"
  - Just the basics so there's something beyond raw code in the embedding
- `internal/embed/hugot.go` — hugot wrapper
  - Loads bge-small-en-v1.5 via hugot FeatureExtractionPipeline
  - Embeds preamble + code as single text blob
  - Handles batching (embed N chunks at once for throughput)
- `internal/store/lancedb.go` — LanceDB wrapper
  - Connect to local DB at `~/.cache/codesearch/{project-hash}/`
  - Create table with schema matching Chunk fields
  - Insert chunks with vectors
  - Vector search with cosine similarity
  - Metadata filtering (by service, chunk_type, language)
- `internal/pipeline/indexer.go` — wires extract → enrich → embed → store
- `internal/pipeline/searcher.go` — wires embed query → search → return
- `internal/rerank/none.go` — no-op reranker (passthrough)

**CLI interface:**
```bash
# Index a project (or multiple)
codesearch index --name order-service --path ./order-service
codesearch index --name gateway --path ./gateway-service

# Search across all indexed projects
codesearch search "kafka message handling"
codesearch search "kafka message handling" --service order-service
codesearch search "kafka message handling" --type function

# Show what's indexed
codesearch status

# Remove a project index
codesearch drop order-service
```

**Test:** Point at the gateway + order-service repos. Search for "kafka acknowledgment."
If it finds the bridge package's CommitOffset function in the results, Phase 1 is a success.

**Risks & mitigations:**
- lancedb-go is relatively new → if the Go SDK has rough edges, fall back to shelling
  out to the LanceDB Python CLI for the storage layer while keeping the Go pipeline.
  Alternatively, swap in Qdrant (run as container, pure Go HTTP client).
- hugot ORT model loading → validate in PoC step 1 before writing pipeline code.
  The knights-analytics Docker image has a known-working setup to reference.
- Index size at scale (~8-10 GB on disk) → verify disk usage early. LanceDB uses
  columnar compression (Lance format) which helps. SSD recommended for ANN index.

---

### Phase 2: Go Type Enrichment (2-3 days)

**Goal:** Preambles include resolved type information from `go/types`. This is the
first big quality jump — searches now match on parameter types, return types,
interface implementations, and outbound calls.

**What gets built:**
- `internal/extract/goast.go` — upgraded to use `go/packages` with full type info
  - `packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo`
  - Resolves: parameter types, return types, receiver types (fully qualified)
  - Detects: interface satisfaction (which interfaces does this struct implement?)
  - Extracts: outbound function/method calls (within same module)
  - Extracts: struct fields with types
- `internal/enrich/gotype.go` — type-aware enricher
  - Builds rich preambles from resolved type info:
    ```
    Go method HandleOrderCreated on *OrderHandler in package handlers
    (order-service/handlers/order.go:45-82).
    Implements EventConsumer interface.
    Receives context.Context and *events.OrderCreatedEvent
    (fields: OrderID string, Items []LineItem, CustomerID string).
    Calls inventory.ReserveStock, billing.CreateInvoice, metrics.RecordEvent.
    ```
  - This enricher reads from Chunk.Params, Chunk.Returns, etc. populated by extractor

**Test:** Search for "what implements EventConsumer" — should find all handler types
that satisfy that interface, even if they don't mention "EventConsumer" in their code.

---

### Phase 3: Kustomize Integration (2-3 days)

**Goal:** YAML is indexed alongside Go code. Service metadata from kustomize is
cross-referenced into Go chunk preambles. The search space now includes deployment
configs, env vars, topic names, and service dependencies.

**What gets built:**
- `internal/extract/yaml.go` — kustomize-aware YAML extractor
  - Uses `sigs.k8s.io/kustomize/api/krusty` to resolve full kustomize builds
    (base + overlays), or falls back to raw YAML parsing if kustomize API is heavy
  - Extracts deployment chunks: service name, env vars, replicas, resource limits
  - Extracts configmap chunks: config values
  - Classifies env vars: topic vars, service URL vars, plain config
    (pattern matching on name/value — see classifier below)
  - Populates ProjectMeta.Services for cross-referencing
- `internal/enrich/kustomize.go` — cross-reference enricher
  - For each Go chunk, looks up its service in ProjectMeta.Services
  - Injects service-level metadata into the Go chunk's preamble:
    ```
    Service: order-service.
    Consumes topics: order.created.v2 (ORDER_CREATED_TOPIC).
    Depends on: inventory-service (INVENTORY_SERVICE_URL), billing-service (BILLING_SERVICE_URL).
    ```
  - This means every Go function in order-service gets these service-level facts in its
    preamble, making it weakly searchable by service dependency even if the function
    itself doesn't mention billing-service.

**Env var classifier:**
```go
func ClassifyEnvVar(name, value string) EnvVarKind {
    nameLower := strings.ToLower(name)

    // Topics: TOPIC, QUEUE, SUBJECT, EVENT, CHANNEL in name
    // or value looks like dot-separated segments (order.created.v2)
    topicKeywords := []string{"topic", "queue", "subject", "event", "channel"}
    for _, kw := range topicKeywords {
        if strings.Contains(nameLower, kw) {
            return TopicVar
        }
    }
    if topicPattern.MatchString(value) { // e.g. "order.created.v2"
        return TopicVar
    }

    // Service deps: value is HTTP(S) URL and name contains SERVICE, URL, ENDPOINT, HOST
    urlKeywords := []string{"service", "_url", "endpoint", "_host", "_addr"}
    if (strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://")) {
        for _, kw := range urlKeywords {
            if strings.Contains(nameLower, kw) {
                return ServiceDepVar
            }
        }
    }

    // NATS/Kafka broker URLs
    brokerKeywords := []string{"broker", "nats", "kafka", "amqp", "redis"}
    for _, kw := range brokerKeywords {
        if strings.Contains(nameLower, kw) {
            return BrokerVar
        }
    }

    return ConfigVar
}
```

**Test:** Search "what services depend on inventory-service" — should find Go handlers
in services whose kustomize YAML has `INVENTORY_SERVICE_URL`, plus the inventory-service
deployment YAML itself.

---

### Phase 4: LLM Re-ranking (1-2 days)

**Goal:** Optional re-ranking step that sends vector search candidates to GPT-4.1
for intelligent filtering and explanation. Accessed via `--rerank` flag or when
searching broad/conceptual queries.

**What gets built:**
- `internal/rerank/llm.go` — LLM reranker
  - Calls OpenAI-compatible API (works with GPT-4.1 via Copilot, or any OpenAI endpoint)
  - Configurable via env vars: `CODESEARCH_RERANK_MODEL`, `CODESEARCH_RERANK_API_URL`,
    `CODESEARCH_RERANK_API_KEY`
  - Default: `openai/gpt-4.1` via GitHub Copilot endpoint
  - Builds XML prompt with candidates, requests JSON response with rankings + explanations
  - Handles: retry on rate limit, timeout, fallback to unreranked results on failure
- CLI flag: `--rerank` (or `--no-rerank` to override default)
- Auto-rerank heuristic: if query looks like a Go identifier (matches `[A-Z][a-zA-Z]+`
  or `[a-z_]+\.[A-Z][a-zA-Z]+`), skip reranking. Otherwise, rerank.

**API configuration:**
```bash
# For GitHub Copilot (0x usage for GPT-4.1)
export CODESEARCH_RERANK_API_URL="https://api.githubcopilot.com/chat/completions"
export CODESEARCH_RERANK_API_KEY="$GITHUB_COPILOT_TOKEN"
export CODESEARCH_RERANK_MODEL="gpt-4.1"

# Or for direct OpenAI
export CODESEARCH_RERANK_API_URL="https://api.openai.com/v1/chat/completions"
export CODESEARCH_RERANK_API_KEY="$OPENAI_API_KEY"
export CODESEARCH_RERANK_MODEL="gpt-4.1"
```

**Test:** Search "how does the Kafka to NATS bridge work end to end" with reranking.
Should return the bridge package, gateway consumer, NATS publisher, NATS subscriber,
and Kafka ack — with explanations tying them together as a flow.

---

### Phase 5: Event Flow Detection (2-3 days)

**Goal:** Detect publish/subscribe patterns in Go code and generate synthetic chunks
that describe event flows. This is the highest-value enricher for your architecture.

**What gets built:**
- `internal/enrich/eventflow.go` — event flow enricher
  - Scans all extracted chunks looking for publish/subscribe patterns:
    ```go
    // Patterns to detect (configurable):
    // Producers:
    //   .Publish(topic, ...)
    //   .Send(topic, ...)
    //   .Emit(eventType, ...)
    //   .ProduceMessage(...)
    //
    // Consumers:
    //   .Subscribe(topic, handler)
    //   .Consume(topic, handler)
    //   .Handle(eventType, handler)
    //   consumer.Register(topic, ...)
    ```
  - Correlates producers and consumers by:
    1. String literal topic names (easiest case)
    2. Constant references (resolve via go/types)
    3. Env var names that match between producer and consumer services
       (both reference ORDER_CREATED_TOPIC in their kustomize)
    4. Type matching (both use *events.OrderCreatedEvent)
  - Generates synthetic chunks:
    ```
    Event flow: order.created.v2
    Publisher: checkout-service (publisher/events.go:EmitOrderCreated)
    Consumers:
      - order-service (handlers/order.go:HandleOrderCreated)
      - inventory-service (handlers/reserve.go:HandleOrderEvent)
    Payload type: events.OrderCreatedEvent
    Topic config: ORDER_CREATED_TOPIC in kustomize overlays
    Transport: Kafka → Gateway → NATS (bridge pattern in pkg/messaging)
    ```
  - These synthetic chunks are embedded and stored alongside real code chunks.
    They have no real file location but are extremely searchable.

**Pattern config:** The publish/subscribe function signatures should be configurable
(YAML config file) since every codebase uses different libraries:

```yaml
# ~/.config/codesearch/patterns.yaml
producers:
  - receiver: "*kafka.Producer"
    method: "Produce"
    topic_arg: 0            # first argument is topic
  - receiver: "*nats.Conn"
    method: "Publish"
    topic_arg: 0
  - receiver: "*messaging.Bridge"
    method: "Send"
    topic_arg: 0

consumers:
  - receiver: "*kafka.Consumer"
    method: "Subscribe"
    topic_arg: 0
    handler_arg: 1
  - receiver: "*nats.Conn"
    method: "Subscribe"
    topic_arg: 0
    handler_arg: 1

# Patterns for matching reply/ack flows
reply_patterns:
  - receiver: "*messaging.Bridge"
    method: "handleNATSReply"
    correlates_via: "X-Kafka-Offset header"
```

**Test:** Search "order creation flow end to end" — should return the synthetic flow
chunk as the top result, with all the participating services and their roles.

---

### Phase 6: Incremental Indexing & File Watching (1-2 days)

**Goal:** Re-indexing after code changes is fast. Only changed files are re-processed.

**What gets built:**
- Content-hash based change detection
  - On index, store SHA256 of each file alongside its chunks
  - On re-index, compare hashes. Only re-extract/re-embed changed files.
  - Delete old chunks for changed/deleted files, insert new ones
- Optional file watcher mode (`codesearch watch`)
  - Uses `fsnotify` to watch indexed directories
  - On file change, triggers incremental re-index for that file
  - Debounces rapid changes (e.g. during git pull)
- Index versioning
  - Store index metadata: when indexed, which commit hash, file count, chunk count
  - `codesearch status` shows staleness: "order-service: indexed 2 hours ago, 3 files changed since"
- ANN index management
  - Incremental inserts work without rebuilding the ANN index (LanceDB appends)
  - Index quality degrades as inserts accumulate without rebuild
  - Auto-rebuild ANN index when >10% of vectors are new since last index build
  - Manual rebuild: `codesearch index --rebuild-ann`
  - Index rebuild runs in background (~2-5 min), queries use old index until done

---

## Configuration

```yaml
# ~/.config/codesearch/config.yaml

# Where to store the vector database
data_dir: ~/.cache/codesearch

# Embedding model (hugot-compatible)
embedding:
  model: BAAI/bge-small-en-v1.5
  backend: ort          # ORT backend required at scale (~3M chunks)
  batch_size: 64        # ORT handles this well, tune for available RAM

# Projects to index
projects:
  - name: order-service
    path: ~/code/order-service
    service_name: order-service            # used for kustomize cross-reference
    kustomize_path: kustomize/overlays/production

  - name: gateway
    path: ~/code/gateway-service
    service_name: gateway-service
    kustomize_path: kustomize/overlays/production

  - name: shared-libs
    path: ~/code/shared
    service_name: shared                   # shared packages, no kustomize

  # Or index everything under a parent directory
  # - name: all
  #   path: ~/code/
  #   auto_discover: true                  # find all Go modules recursively

# Re-ranking
rerank:
  enabled: true
  auto: true                              # auto-decide based on query type
  api_url: ${CODESEARCH_RERANK_API_URL}
  api_key: ${CODESEARCH_RERANK_API_KEY}
  model: gpt-4.1
  max_candidates: 50                      # send top N to reranker
  max_results: 10                         # return top N from reranker

# Search defaults
search:
  default_limit: 10
  default_rerank: auto                    # "auto", "always", "never"

# Enricher pipeline (order matters — later enrichers can read earlier enrichments)
enrichers:
  - basic                                 # always first: name, package, file
  - gotype                                # resolved type info from go/types
  - kustomize                             # cross-reference service metadata
  - eventflow                             # synthetic event flow chunks

# Event flow patterns (for eventflow enricher)
event_patterns:
  producers:
    - receiver: "*kafka.Producer"
      method: "Produce"
      topic_arg: 0
    # ... add your patterns
  consumers:
    - receiver: "*kafka.Consumer"
      method: "Subscribe"
      topic_arg: 0
      handler_arg: 1
    # ... add your patterns
```

## Dependencies

```
# Core
go/ast, go/types, go/packages         — stdlib, Go AST + type analysis
golang.org/x/tools/go/packages         — multi-package loading

# Embeddings
github.com/knights-analytics/hugot      — ONNX transformer pipelines in Go
  Backend: ORT (requires libonnxruntime.so + libtokenizers.a, handled by Docker)
  Model: BAAI/bge-small-en-v1.5 (~33MB, 384 dims, ~2000 chunks/sec on CPU)

# Vector storage
github.com/lancedb/lancedb-go           — LanceDB Go bindings (CGO to Rust core)
  IVF-PQ index auto-created for tables >50K vectors
  ANN search ~5-10ms at 3M vectors

# CLI
github.com/spf13/cobra                  — CLI framework
github.com/spf13/viper                  — configuration management

# YAML parsing
gopkg.in/yaml.v3                        — YAML parsing
sigs.k8s.io/kustomize/api               — kustomize build resolution (optional)

# Utilities
github.com/fsnotify/fsnotify            — file watching (Phase 6)
github.com/schollz/progressbar/v3       — progress bars for indexing
```

## Build

Both hugot (ORT backend) and lancedb-go require CGO with native libraries.
A multi-stage Docker build handles all of this — `make build` produces a release
tarball with the binary + shared libraries that runs on any Linux x86_64.

### Dockerfile

```dockerfile
# ──────────────────────────────────────────────────────────────
# Stage 1: Native dependency setup
# ──────────────────────────────────────────────────────────────
FROM golang:1.23-bookworm AS builder

ARG ONNXRUNTIME_VERSION=1.23.2
ARG HUGOT_VERSION=0.5.3

# System deps for CGO
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential \
    ca-certificates \
    curl \
    && rm -rf /var/lib/apt/lists/*

# Hugot: download prebuilt libtokenizers.a (Rust-based HF tokenizer)
RUN curl -sSL \
    "https://github.com/knights-analytics/hugot/releases/download/v${HUGOT_VERSION}/libtokenizers-linux-amd64.a" \
    -o /usr/lib/libtokenizers.a

# ONNX Runtime: download and install shared library
RUN curl -sSL \
    "https://github.com/microsoft/onnxruntime/releases/download/v${ONNXRUNTIME_VERSION}/onnxruntime-linux-x64-${ONNXRUNTIME_VERSION}.tgz" \
    | tar xz --strip-components=1 -C /tmp/ && \
    cp /tmp/lib/libonnxruntime.so.${ONNXRUNTIME_VERSION} /usr/lib/libonnxruntime.so && \
    ldconfig

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=1 go build -tags ORT -ldflags="-s -w" -o /out/codesearch .

# ──────────────────────────────────────────────────────────────
# Stage 2: Minimal runtime image
# ──────────────────────────────────────────────────────────────
FROM debian:bookworm-slim AS runtime

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Copy ONNX Runtime shared library (needed at runtime)
COPY --from=builder /usr/lib/libonnxruntime.so /usr/lib/libonnxruntime.so
RUN ldconfig

# Copy binary
COPY --from=builder /out/codesearch /usr/local/bin/codesearch

# Model cache directory
RUN mkdir -p /root/hugot /root/.cache/codesearch
VOLUME ["/data", "/root/.cache/codesearch"]

ENTRYPOINT ["codesearch"]

# ──────────────────────────────────────────────────────────────
# Stage 3: Extract artifacts for local use (no Docker needed at runtime)
# ──────────────────────────────────────────────────────────────
FROM scratch AS artifacts
COPY --from=builder /out/codesearch /codesearch
COPY --from=builder /usr/lib/libonnxruntime.so /lib/libonnxruntime.so
```

### Makefile

```makefile
.PHONY: build install docker-build docker-run test clean

VERSION    := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
IMAGE      := codesearch:$(VERSION)
INSTALL_DIR := $(HOME)/.local

# ── Docker build (recommended) ────────────────────────────────
build:
	docker build --target artifacts --output type=local,dest=dist/ .
	@echo ""
	@echo "Built: dist/codesearch + dist/lib/libonnxruntime.so"
	@echo "Run:   LD_LIBRARY_PATH=dist/lib dist/codesearch --help"

# Install binary + .so to ~/.local/{bin,lib}
install: build
	mkdir -p $(INSTALL_DIR)/bin $(INSTALL_DIR)/lib
	cp dist/codesearch $(INSTALL_DIR)/bin/
	cp dist/lib/libonnxruntime.so $(INSTALL_DIR)/lib/
	@echo ""
	@echo "Installed to $(INSTALL_DIR)/bin/codesearch"
	@echo "Ensure LD_LIBRARY_PATH includes $(INSTALL_DIR)/lib"
	@echo "  export LD_LIBRARY_PATH=$(INSTALL_DIR)/lib:\$$LD_LIBRARY_PATH"

# Full Docker image (for running codesearch in a container)
docker-build:
	docker build --target runtime -t $(IMAGE) .

# Run via Docker, mounting code and index cache
docker-run:
	docker run --rm -it \
		-v $(HOME)/code:/data:ro \
		-v $(HOME)/.cache/codesearch:/root/.cache/codesearch \
		-v $(HOME)/.config/codesearch:/root/.config/codesearch:ro \
		$(IMAGE) $(ARGS)

# ── Local dev (requires native deps installed) ────────────────
dev:
	CGO_ENABLED=1 go build -tags ORT -o codesearch .

test:
	CGO_ENABLED=1 go test -tags ORT -v ./...

clean:
	rm -rf dist/ codesearch
```

### Usage

```bash
# One-time: build binary from Docker (no local deps needed)
make build

# Install to ~/.local/bin
make install
echo 'export LD_LIBRARY_PATH=$HOME/.local/lib:$LD_LIBRARY_PATH' >> ~/.bashrc

# Or run entirely in Docker
make docker-build
make docker-run ARGS="index --all"
make docker-run ARGS='search "kafka acknowledgment"'

# Or for local dev iteration (if you installed the native deps):
make dev
./codesearch search "kafka acknowledgment"
```

### ANN Index Creation

At ~3M vectors, LanceDB needs an IVF-PQ index for fast search. This is created
automatically after the first full index completes:

```go
// internal/store/lancedb.go — called after bulk insert
func (s *Store) CreateANNIndex(ctx context.Context) error {
    // LanceDB auto-creates IVF-PQ for vector columns when you call CreateIndex
    // Params: nprobes=20 (search quality), npartitions=sqrt(N)
    return s.table.CreateIndex(ctx, "vector", &contracts.IndexOptions{
        IndexType:   contracts.IVF_PQ,
        NumPartitions: 1732,  // sqrt(3M) ≈ 1732
        NumSubVectors: 48,    // 384 dims / 8
    })
}
```

Index creation takes ~2-5 minutes on 3M vectors. It runs once after initial indexing
and is incrementally updated. Without the index, queries fall back to brute-force
(~500ms) which still works but is noticeably slower.

## CLI Reference

```
codesearch — Semantic code search for Go microservices

COMMANDS:
  index     Index a project's source code and config
  search    Search across indexed projects
  status    Show indexed projects and stats
  drop      Remove a project's index
  watch     Watch for changes and re-index incrementally
  config    Show/edit configuration

INDEX:
  codesearch index --name <name> --path <path>
  codesearch index --all                        # index all projects in config
  codesearch index --name <name> --reindex      # force full re-index

  Flags:
    --name          Project name
    --path          Path to project root
    --service       Service name (for kustomize cross-ref, default: --name)
    --kustomize     Path to kustomize dir relative to project root
    --reindex       Force full re-index (ignore content hashes)

SEARCH:
  codesearch search "how does order creation work"
  codesearch search "kafka acknowledgment" --service gateway
  codesearch search "OrderCreatedEvent" --type struct --no-rerank

  Flags:
    --service, -s   Filter results to a specific service
    --type, -t      Filter by chunk type (function, method, struct, interface, yaml)
    --limit, -n     Number of results (default: 10)
    --rerank        Force LLM re-ranking
    --no-rerank     Skip LLM re-ranking
    --json          Output as JSON (for piping to other tools)
    --verbose, -v   Show full code snippets (default: signature + preamble only)

STATUS:
  codesearch status

  Output:
    PROJECT          FILES   CHUNKS   SIZE     LAST INDEXED        STALE
    order-service    342     8,450    28MB     2026-02-14 10:30    2 files changed
    gateway          215     5,230    18MB     2026-02-14 10:30    up to date
    shared-libs      128     3,180    11MB     2026-02-14 10:28    up to date
    ... (97 more services)
    TOTAL            12,450  287,000  8.2GB    (ANN index: built)

DROP:
  codesearch drop order-service
  codesearch drop --all

WATCH:
  codesearch watch                    # watch all indexed projects
  codesearch watch --name gateway     # watch specific project
```

## Output Format

**Default (human-readable):**
```
$ codesearch search "kafka acknowledgment flow"

 1. [0.94] pkg/messaging/bridge.go:45-62  (shared-libs)
    method handleNATSReply on *Bridge
    Correlates NATS replies to Kafka messages, commits Kafka offset (ack).
    ──────
    func (b *Bridge) handleNATSReply(msg *nats.Msg) {
        kafkaOffset := msg.Header.Get("X-Kafka-Offset")
        b.kafka.CommitOffset(kafkaOffset)
    }

 2. [0.91] gateway/consumer/kafka.go:23-58  (gateway)
    method ConsumeMessages on *KafkaConsumer
    Consumes Kafka messages and forwards to NATS with correlation headers.
    ──────
    func (c *KafkaConsumer) ConsumeMessages(ctx context.Context) error {
        ...

 3. [0.87] gateway/kustomize/overlays/production/deployment.yaml  (gateway)
    deployment gateway-service (production)
    Env: KAFKA_BROKER_URL, NATS_URL, KAFKA_CONSUMER_GROUP=gateway-cg
    ──────
    ...

Found 10 results across 3 services in 2.4s (ANN: 8ms, rerank: 2.1s)
```

**JSON (for tooling/piping):**
```bash
$ codesearch search "kafka acknowledgment" --json | jq '.[0]'
{
  "score": 0.94,
  "file_path": "pkg/messaging/bridge.go",
  "line_start": 45,
  "line_end": 62,
  "service": "shared-libs",
  "chunk_type": "method",
  "name": "handleNATSReply",
  "receiver": "*Bridge",
  "package": "messaging",
  "preamble": "Correlates NATS replies to Kafka messages...",
  "code": "func (b *Bridge) handleNATSReply...",
  "explanation": "This is where Kafka acknowledgment happens..."
}
```

## On Dagu / Workflow Orchestration

Considered using Dagu for the indexing pipeline. Decision: **not needed for now.**

The indexing pipeline is fundamentally sequential per project (extract → enrich → embed → store)
with potential parallelism across projects. Go's goroutines + errgroup handle this natively:

```go
// Index all projects in parallel, each project's pipeline is sequential
g, ctx := errgroup.WithContext(ctx)
for _, project := range projects {
    g.Go(func() error {
        chunks := extract(ctx, project)     // sequential within project
        enrich(ctx, chunks, projectMeta)
        embed(ctx, chunks)
        store(ctx, chunks)
        return nil
    })
}
g.Wait()
```

Dagu would make sense if:
- The pipeline had complex dependencies (DAG structure)
- We needed retry/resume on failure for long-running jobs
- Different stages needed different compute resources
- We wanted a web UI for monitoring pipeline runs

None of these apply yet. If the indexing pipeline grows more complex (e.g. multi-pass
enrichment, cross-project dependency resolution, async model downloads), Dagu could be
added later without changing the core code — just orchestrate the same Go binary with
different flags:

```yaml
# dagu DAG (hypothetical future)
steps:
  - name: extract-all
    command: codesearch index --all --stage extract
  - name: cross-reference
    command: codesearch index --all --stage enrich
    depends: [extract-all]
  - name: embed-and-store
    command: codesearch index --all --stage embed
    depends: [cross-reference]
```

## Build & Test Strategy

### PoC Validation (Phase 1)

Before writing all the infrastructure, validate assumptions with minimal code.
Run these inside the Docker build environment (or use `make dev` if deps installed locally):

1. **Can hugot ORT load bge-small-en-v1.5 and produce embeddings?**
   Write a 20-line Go program that embeds a few strings and prints vectors.
   Build with `-tags ORT`. Verify vectors are 384 dims and non-zero.

2. **Can lancedb-go store and search those vectors?**
   Write a 30-line Go program that stores 100 vectors and does a similarity search.
   Verify results are ranked by cosine similarity.

3. **Does the quality work for code at scale?**
   Embed 50 Go functions from your actual codebase (raw text, no preambles).
   Search for "kafka acknowledgment" and see if handleNATSReply shows up.

4. **Does ANN indexing work?**
   Insert 100K dummy vectors, create IVF-PQ index, verify search returns in <20ms.
   This validates the scale path before committing to the full pipeline.

If step 3 works even with raw text, the approach is validated and preambles will only
improve it. If step 4 (ANN at 100K) fails, we need an alternative vector store —
but LanceDB handles this scale routinely.

### Testing Strategy

```
Unit tests:
  - Extractor: given a Go file, produces expected chunks with correct metadata
  - Enricher: given a chunk + project meta, produces expected preamble
  - Env var classifier: given name/value pairs, classifies correctly
  - Reranker: given mock LLM response, parses and returns correct ranking

Integration tests:
  - Index testdata/ directory, search for known queries, verify expected results
  - Test incremental indexing: change a file, re-index, verify only that file updated

Benchmark tests:
  - Embedding throughput: chunks/second for different batch sizes (target: >1500/sec ORT)
  - Search latency: query time at different index sizes (10k, 100k, 1M, 3M chunks)
  - ANN index build time: at 100k, 1M, 3M vectors
  - Index size: bytes per chunk at different preamble lengths
  - Memory usage: peak RSS during indexing (batch size tuning)
```

## Success Criteria

Phase 1 is successful if:
- `codesearch search "kafka acknowledgment"` finds the bridge package's CommitOffset
- `codesearch search "order event handler"` finds handlers across multiple services
- Indexing 2-3 services completes in under 2 minutes
- Search returns in under 100ms with ANN index (without reranking)
- Docker build produces a working binary + .so tarball

Full tool is successful if (all ~100 services indexed):
- Full index completes in under 30 minutes
- ANN index creation completes in under 5 minutes
- Index on disk is under 12 GB
- An engineer can ask "how does X work" and get a useful answer in one query
- Cross-service event flows are discoverable without knowing where to look
- The tool catches the Kafka ack pattern that Opus missed with ripgrep
- Token cost for agent codebase exploration drops significantly