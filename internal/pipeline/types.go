package pipeline

import "context"

// Chunk is a single indexable unit of code.
type Chunk struct {
	ID        string
	FilePath  string
	LineStart int
	LineEnd   int

	ChunkType string // "function", "method", "struct", "interface"
	Name      string
	Package   string
	Service   string

	Code     string
	Preamble string

	// Go-specific metadata
	Receiver   string
	Params     []string
	Returns    []string
	Implements []string
	CallsOut   []string
	CalledBy   []string
	Imports    []string

	Vector []float32
}

// SearchResult is a chunk with relevance info attached.
type SearchResult struct {
	Chunk
	Score       float32
	Explanation string
}

// ProjectMeta holds cross-project metadata built during indexing.
type ProjectMeta struct {
	Services        map[string]*ServiceMeta
	ChunksByService map[string][]*Chunk
}

// ServiceMeta holds service-level metadata from kustomize.
type ServiceMeta struct {
	Name        string
	EnvVars     map[string]string
	Topics      []string
	ServiceDeps []string
	Replicas    int
}

// NewProjectMeta creates an initialized ProjectMeta.
func NewProjectMeta() *ProjectMeta {
	return &ProjectMeta{
		Services:        make(map[string]*ServiceMeta),
		ChunksByService: make(map[string][]*Chunk),
	}
}

// Extractor pulls chunks from source files.
type Extractor interface {
	Name() string
	CanHandle(path string) bool
	Extract(ctx context.Context, path string) ([]Chunk, error)
}

// Enricher adds metadata/preamble to extracted chunks.
type Enricher interface {
	Name() string
	Enrich(ctx context.Context, chunk *Chunk, meta *ProjectMeta) error
}

// Reranker reorders search results.
type Reranker interface {
	Name() string
	Rerank(ctx context.Context, query string, candidates []SearchResult) ([]SearchResult, error)
}

// Embedder generates vector embeddings from text.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Dim() int
	Close() error
}

// VectorStore persists chunks with their vectors and supports similarity search.
type VectorStore interface {
	Insert(ctx context.Context, chunks []Chunk) error
	Search(ctx context.Context, vector []float32, limit int, filters map[string]string) ([]SearchResult, error)
	Count(ctx context.Context) (int64, error)
	Close() error
}
