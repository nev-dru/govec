//go:build !ORT

package embed

import (
	"context"
	"fmt"
)

// HugotEmbedder is a stub when ORT is not available.
type HugotEmbedder struct {
	dim int
}

// HugotConfig holds configuration for the hugot embedder.
type HugotConfig struct {
	ModelName string
	ModelDir  string
	Dim       int
}

// NewHugotEmbedder returns an error when ORT is not available.
func NewHugotEmbedder(cfg HugotConfig) (*HugotEmbedder, error) {
	return nil, fmt.Errorf("ORT backend not available: rebuild with -tags ORT")
}

// Embed is a stub.
func (e *HugotEmbedder) Embed(_ context.Context, _ []string) ([][]float32, error) {
	return nil, fmt.Errorf("ORT backend not available")
}

// Dim returns the embedding dimension.
func (e *HugotEmbedder) Dim() int { return e.dim }

// Close is a no-op stub.
func (e *HugotEmbedder) Close() error { return nil }
