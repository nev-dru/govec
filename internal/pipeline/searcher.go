package pipeline

import (
	"context"
	"fmt"
)

// SearchConfig holds configuration for a search query.
type SearchConfig struct {
	Query     string
	Service   string
	ChunkType string
	Limit     int
	Reranker  string // name of reranker to use, empty for none
}

// Searcher orchestrates the search pipeline.
type Searcher struct {
	registry *Registry
	embedder Embedder
	store    VectorStore
}

// NewSearcher creates a new searcher.
func NewSearcher(registry *Registry, embedder Embedder, store VectorStore) *Searcher {
	return &Searcher{
		registry: registry,
		embedder: embedder,
		store:    store,
	}
}

// Search executes a search query.
func (s *Searcher) Search(ctx context.Context, cfg SearchConfig) ([]SearchResult, error) {
	if cfg.Limit <= 0 {
		cfg.Limit = 10
	}

	// 1. Embed query
	vectors, err := s.embedder.Embed(ctx, []string{cfg.Query})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	queryVec := vectors[0]

	// 2. Build filters
	filters := make(map[string]string)
	if cfg.Service != "" {
		filters["service"] = cfg.Service
	}
	if cfg.ChunkType != "" {
		filters["chunk_type"] = cfg.ChunkType
	}

	// 3. Search — fetch more if we'll rerank
	fetchLimit := cfg.Limit
	reranker := s.registry.Reranker(cfg.Reranker)
	if reranker != nil && cfg.Reranker != "none" {
		fetchLimit = cfg.Limit * 5
		if fetchLimit < 50 {
			fetchLimit = 50
		}
	}

	results, err := s.store.Search(ctx, queryVec, fetchLimit, filters)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}

	// 4. Rerank
	if reranker != nil && cfg.Reranker != "none" {
		results, err = reranker.Rerank(ctx, cfg.Query, results)
		if err != nil {
			return nil, fmt.Errorf("rerank: %w", err)
		}
	}

	// 5. Trim to limit
	if len(results) > cfg.Limit {
		results = results[:cfg.Limit]
	}

	return results, nil
}
