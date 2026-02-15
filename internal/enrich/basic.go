package enrich

import (
	"context"
	"fmt"

	"govec/internal/pipeline"
)

// BasicEnricher builds a preamble from chunk metadata.
type BasicEnricher struct{}

func NewBasicEnricher() *BasicEnricher {
	return &BasicEnricher{}
}

func (e *BasicEnricher) Name() string { return "basic" }

func (e *BasicEnricher) Enrich(_ context.Context, chunk *pipeline.Chunk, _ *pipeline.ProjectMeta) error {
	var preamble string

	switch chunk.ChunkType {
	case "method":
		preamble = fmt.Sprintf("Go method %s on %s in package %s (%s:%d-%d)",
			chunk.Name, chunk.Receiver, chunk.Package,
			chunk.FilePath, chunk.LineStart, chunk.LineEnd)
	case "function":
		preamble = fmt.Sprintf("Go function %s in package %s (%s:%d-%d)",
			chunk.Name, chunk.Package,
			chunk.FilePath, chunk.LineStart, chunk.LineEnd)
	case "struct":
		preamble = fmt.Sprintf("Go struct %s in package %s (%s:%d-%d)",
			chunk.Name, chunk.Package,
			chunk.FilePath, chunk.LineStart, chunk.LineEnd)
	case "interface":
		preamble = fmt.Sprintf("Go interface %s in package %s (%s:%d-%d)",
			chunk.Name, chunk.Package,
			chunk.FilePath, chunk.LineStart, chunk.LineEnd)
	default:
		preamble = fmt.Sprintf("Go %s %s in package %s (%s:%d-%d)",
			chunk.ChunkType, chunk.Name, chunk.Package,
			chunk.FilePath, chunk.LineStart, chunk.LineEnd)
	}

	if chunk.Service != "" {
		preamble += fmt.Sprintf(" [service: %s]", chunk.Service)
	}

	chunk.Preamble = preamble
	return nil
}
