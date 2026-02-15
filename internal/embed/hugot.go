//go:build ORT

package embed

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/options"
	"github.com/knights-analytics/hugot/pipelines"
)

// HugotEmbedder wraps hugot's FeatureExtractionPipeline for generating embeddings.
type HugotEmbedder struct {
	session  *hugot.Session
	pipeline *pipelines.FeatureExtractionPipeline
	dim      int
	modelDir string
	mu       sync.Mutex
}

// HugotConfig holds configuration for the hugot embedder.
type HugotConfig struct {
	ModelName string // e.g. "BAAI/bge-small-en-v1.5"
	ModelDir  string // directory to cache downloaded models
	Dim       int    // embedding dimension (384 for bge-small)
}

// NewHugotEmbedder creates a new embedder using hugot with ORT backend.
func NewHugotEmbedder(cfg HugotConfig) (*HugotEmbedder, error) {
	var sessionOpts []options.WithOption

	// Try common ORT library paths
	for _, path := range []string{
		"/usr/lib/libonnxruntime.so",
		"/usr/local/lib/libonnxruntime.so",
	} {
		if _, err := os.Stat(path); err == nil {
			sessionOpts = append(sessionOpts, options.WithOnnxLibraryPath(path))
			break
		}
	}

	session, err := hugot.NewORTSession(sessionOpts...)
	if err != nil {
		return nil, fmt.Errorf("create ORT session: %w", err)
	}

	downloadOpts := hugot.NewDownloadOptions()
	modelPath, err := hugot.DownloadModel(cfg.ModelName, cfg.ModelDir, downloadOpts)
	if err != nil {
		session.Destroy()
		return nil, fmt.Errorf("download model %s: %w", cfg.ModelName, err)
	}

	pipelineCfg := hugot.FeatureExtractionConfig{
		ModelPath: modelPath,
		Name:      "govec-embedder",
		Options: []hugot.FeatureExtractionOption{
			pipelines.WithNormalization(),
		},
	}

	pipe, err := hugot.NewPipeline(session, pipelineCfg)
	if err != nil {
		session.Destroy()
		return nil, fmt.Errorf("create pipeline: %w", err)
	}

	return &HugotEmbedder{
		session:  session,
		pipeline: pipe,
		dim:      cfg.Dim,
		modelDir: cfg.ModelDir,
	}, nil
}

// Embed generates embeddings for the given texts.
func (e *HugotEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	result, err := e.pipeline.RunPipeline(texts)
	if err != nil {
		return nil, fmt.Errorf("run pipeline: %w", err)
	}

	return result.Embeddings, nil
}

// Dim returns the embedding dimension.
func (e *HugotEmbedder) Dim() int {
	return e.dim
}

// Close destroys the ORT session and releases resources.
func (e *HugotEmbedder) Close() error {
	if e.session != nil {
		e.session.Destroy()
	}
	return nil
}
