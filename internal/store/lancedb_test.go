//go:build ORT

package store

import (
	"context"
	"fmt"
	"math/rand"
	"testing"

	"govec/internal/pipeline"
)

func randomVector(dim int) []float32 {
	v := make([]float32, dim)
	for i := range v {
		v[i] = rand.Float32()
	}
	return v
}

func TestLanceDB_InsertAndSearch(t *testing.T) {
	ctx := context.Background()
	dbDir := t.TempDir()

	s, err := NewStore(ctx, dbDir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer s.Close()

	if err := s.EnsureTable(ctx); err != nil {
		t.Fatalf("ensure table: %v", err)
	}

	// Insert 100 chunks with random vectors
	chunks := make([]pipeline.Chunk, 100)
	for i := range chunks {
		chunks[i] = pipeline.Chunk{
			ID:        fmt.Sprintf("chunk-%d", i),
			FilePath:  fmt.Sprintf("file%d.go", i),
			LineStart: i * 10,
			LineEnd:   i*10 + 10,
			ChunkType: "function",
			Name:      fmt.Sprintf("Func%d", i),
			Package:   "testpkg",
			Service:   "test-service",
			Code:      fmt.Sprintf("func Func%d() {}", i),
			Preamble:  fmt.Sprintf("Go function Func%d in package testpkg", i),
			Vector:    randomVector(EmbeddingDim),
		}
	}

	if err := s.Insert(ctx, chunks); err != nil {
		t.Fatalf("insert: %v", err)
	}

	// Verify count
	count, err := s.Count(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 100 {
		t.Errorf("expected 100 rows, got %d", count)
	}

	// Search with chunk[0]'s vector — it should return itself as top result
	results, err := s.Search(ctx, chunks[0].Vector, 5, nil)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(results) == 0 {
		t.Fatal("no search results")
	}

	if results[0].ID != "chunk-0" {
		t.Errorf("expected chunk-0 as top result, got %s (score=%.4f)", results[0].ID, results[0].Score)
	}
}

func TestLanceDB_FilteredSearch(t *testing.T) {
	ctx := context.Background()
	dbDir := t.TempDir()

	s, err := NewStore(ctx, dbDir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer s.Close()

	if err := s.EnsureTable(ctx); err != nil {
		t.Fatalf("ensure table: %v", err)
	}

	// Insert chunks from two services
	chunks := []pipeline.Chunk{
		{
			ID: "a1", FilePath: "a.go", LineStart: 1, LineEnd: 5,
			ChunkType: "function", Name: "FuncA", Package: "pkg",
			Service: "service-a", Code: "func FuncA() {}", Preamble: "A",
			Vector: randomVector(EmbeddingDim),
		},
		{
			ID: "b1", FilePath: "b.go", LineStart: 1, LineEnd: 5,
			ChunkType: "method", Name: "MethodB", Package: "pkg",
			Service: "service-b", Code: "func MethodB() {}", Preamble: "B",
			Vector: randomVector(EmbeddingDim),
		},
	}

	if err := s.Insert(ctx, chunks); err != nil {
		t.Fatalf("insert: %v", err)
	}

	// Search filtered by service
	results, err := s.Search(ctx, chunks[0].Vector, 10, map[string]string{"service": "service-a"})
	if err != nil {
		t.Fatalf("filtered search: %v", err)
	}

	for _, r := range results {
		if r.Service != "service-a" {
			t.Errorf("expected service-a, got %s", r.Service)
		}
	}
}
