package pipeline

import (
	"context"
	"testing"
)

type mockExtractor struct {
	name    string
	handles bool
}

func (m *mockExtractor) Name() string                                             { return m.name }
func (m *mockExtractor) CanHandle(_ string) bool                                  { return m.handles }
func (m *mockExtractor) Extract(_ context.Context, _ string) ([]Chunk, error)     { return nil, nil }

type mockEnricher struct{ name string }

func (m *mockEnricher) Name() string                                               { return m.name }
func (m *mockEnricher) Enrich(_ context.Context, _ *Chunk, _ *ProjectMeta) error   { return nil }

type mockReranker struct{ name string }

func (m *mockReranker) Name() string { return m.name }
func (m *mockReranker) Rerank(_ context.Context, _ string, c []SearchResult) ([]SearchResult, error) {
	return c, nil
}

func TestRegistry_ExtractorsFor(t *testing.T) {
	r := NewRegistry()
	r.RegisterExtractor(&mockExtractor{name: "go", handles: true})
	r.RegisterExtractor(&mockExtractor{name: "yaml", handles: false})

	extractors := r.ExtractorsFor("test.go")
	if len(extractors) != 1 {
		t.Fatalf("expected 1 extractor, got %d", len(extractors))
	}
	if extractors[0].Name() != "go" {
		t.Errorf("expected 'go' extractor, got %q", extractors[0].Name())
	}
}

func TestRegistry_Enrichers(t *testing.T) {
	r := NewRegistry()
	r.RegisterEnricher(&mockEnricher{name: "basic"})
	r.RegisterEnricher(&mockEnricher{name: "gotype"})

	enrichers := r.Enrichers()
	if len(enrichers) != 2 {
		t.Fatalf("expected 2 enrichers, got %d", len(enrichers))
	}
	if enrichers[0].Name() != "basic" {
		t.Error("enrichers should be ordered by registration")
	}
}

func TestRegistry_Reranker(t *testing.T) {
	r := NewRegistry()
	r.RegisterReranker(&mockReranker{name: "none"})

	rr := r.Reranker("none")
	if rr == nil {
		t.Fatal("expected reranker, got nil")
	}

	rr = r.Reranker("llm")
	if rr != nil {
		t.Fatal("expected nil for unregistered reranker")
	}
}
