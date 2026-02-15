package rerank

import (
	"context"

	"govec/internal/pipeline"
)

// NoOpReranker returns candidates unchanged.
type NoOpReranker struct{}

func NewNoOpReranker() *NoOpReranker {
	return &NoOpReranker{}
}

func (r *NoOpReranker) Name() string { return "none" }

func (r *NoOpReranker) Rerank(_ context.Context, _ string, candidates []pipeline.SearchResult) ([]pipeline.SearchResult, error) {
	return candidates, nil
}
