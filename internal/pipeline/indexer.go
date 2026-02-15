package pipeline

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/schollz/progressbar/v3"
)

// IndexConfig holds configuration for an indexing run.
type IndexConfig struct {
	Name      string // project name
	Path      string // absolute path to project root
	Service   string // service name (defaults to Name)
	BatchSize int    // embedding batch size
}

// Indexer orchestrates the indexing pipeline.
type Indexer struct {
	registry *Registry
	embedder Embedder
	store    VectorStore
}

// NewIndexer creates a new indexer.
func NewIndexer(registry *Registry, embedder Embedder, store VectorStore) *Indexer {
	return &Indexer{
		registry: registry,
		embedder: embedder,
		store:    store,
	}
}

// Index runs the full indexing pipeline.
func (idx *Indexer) Index(ctx context.Context, cfg IndexConfig) error {
	if cfg.Service == "" {
		cfg.Service = cfg.Name
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 32
	}

	// 1. Walk directory and extract chunks
	var allChunks []Chunk
	err := filepath.WalkDir(cfg.Path, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == "vendor" || name == ".git" || name == "node_modules" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}

		extractors := idx.registry.ExtractorsFor(path)
		if len(extractors) == 0 {
			return nil
		}

		for _, ext := range extractors {
			chunks, err := ext.Extract(ctx, path)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: %s failed on %s: %v\n", ext.Name(), path, err)
				continue
			}

			// Set service and make paths relative
			for i := range chunks {
				chunks[i].Service = cfg.Service
				relPath, err := filepath.Rel(cfg.Path, chunks[i].FilePath)
				if err == nil {
					chunks[i].FilePath = relPath
				}
			}

			allChunks = append(allChunks, chunks...)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("walk %s: %w", cfg.Path, err)
	}

	if len(allChunks) == 0 {
		return fmt.Errorf("no chunks extracted from %s", cfg.Path)
	}

	fmt.Printf("Extracted %d chunks from %s\n", len(allChunks), cfg.Name)

	// 2. Enrich
	meta := NewProjectMeta()
	for i := range allChunks {
		svc := allChunks[i].Service
		meta.ChunksByService[svc] = append(meta.ChunksByService[svc], &allChunks[i])
	}
	for _, enricher := range idx.registry.Enrichers() {
		for i := range allChunks {
			if err := enricher.Enrich(ctx, &allChunks[i], meta); err != nil {
				fmt.Fprintf(os.Stderr, "warning: enricher %s failed on %s: %v\n",
					enricher.Name(), allChunks[i].ID, err)
			}
		}
	}

	// 3. Embed in batches
	bar := progressbar.NewOptions(len(allChunks),
		progressbar.OptionSetDescription("Embedding"),
		progressbar.OptionShowCount(),
		progressbar.OptionSetWidth(40),
	)

	for i := 0; i < len(allChunks); i += cfg.BatchSize {
		end := i + cfg.BatchSize
		if end > len(allChunks) {
			end = len(allChunks)
		}
		batch := allChunks[i:end]

		texts := make([]string, len(batch))
		for j, c := range batch {
			texts[j] = c.Preamble + "\n" + c.Code
		}

		vectors, err := idx.embedder.Embed(ctx, texts)
		if err != nil {
			return fmt.Errorf("embed batch %d-%d: %w", i, end, err)
		}

		for j := range batch {
			allChunks[i+j].Vector = vectors[j]
		}

		bar.Add(len(batch))
	}
	fmt.Println()

	// 4. Store in batches
	storeBatchSize := 1000
	for i := 0; i < len(allChunks); i += storeBatchSize {
		end := i + storeBatchSize
		if end > len(allChunks) {
			end = len(allChunks)
		}
		if err := idx.store.Insert(ctx, allChunks[i:end]); err != nil {
			return fmt.Errorf("store batch %d-%d: %w", i, end, err)
		}
	}

	fmt.Printf("Indexed %d chunks for %s\n", len(allChunks), cfg.Name)
	return nil
}

