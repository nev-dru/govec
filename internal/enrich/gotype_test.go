package enrich

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"govec/internal/extract"
	"govec/internal/pipeline"
)

func testdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "sample")
}

// extractAllTestdata extracts chunks from all sample files and builds meta.
func extractAllTestdata(t *testing.T) ([]pipeline.Chunk, *pipeline.ProjectMeta) {
	t.Helper()
	ext := extract.NewGoASTExtractor()
	ctx := context.Background()

	files := []string{"handler.go", "types.go", "bridge.go"}
	var allChunks []pipeline.Chunk
	for _, f := range files {
		chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), f))
		if err != nil {
			t.Fatalf("extract %s: %v", f, err)
		}
		for i := range chunks {
			chunks[i].Service = "sample"
		}
		allChunks = append(allChunks, chunks...)
	}

	meta := pipeline.NewProjectMeta()
	for i := range allChunks {
		svc := allChunks[i].Service
		meta.ChunksByService[svc] = append(meta.ChunksByService[svc], &allChunks[i])
	}

	return allChunks, meta
}

func TestInterfaceSatisfaction(t *testing.T) {
	allChunks, meta := extractAllTestdata(t)
	ctx := context.Background()

	enricher := NewGoTypeEnricher()

	// Run BasicEnricher first (sets preambles)
	basic := NewBasicEnricher()
	for i := range allChunks {
		basic.Enrich(ctx, &allChunks[i], meta)
	}

	// Run GoTypeEnricher
	for i := range allChunks {
		enricher.Enrich(ctx, &allChunks[i], meta)
	}

	// Bridge struct should implement KafkaConsumer (has Poll + CommitOffset)
	for _, c := range allChunks {
		if c.Name == "Bridge" && c.ChunkType == "struct" {
			found := false
			for _, impl := range c.Implements {
				if impl == "KafkaConsumer" {
					found = true
				}
			}
			if !found {
				t.Errorf("Bridge.Implements = %v, expected KafkaConsumer", c.Implements)
			}
			return
		}
	}
	t.Error("Bridge struct not found")
}

func TestCalledBy(t *testing.T) {
	allChunks, meta := extractAllTestdata(t)
	ctx := context.Background()

	enricher := NewGoTypeEnricher()
	basic := NewBasicEnricher()
	for i := range allChunks {
		basic.Enrich(ctx, &allChunks[i], meta)
	}
	for i := range allChunks {
		enricher.Enrich(ctx, &allChunks[i], meta)
	}

	// HandleMessage calls b.kafkaConsumer.Poll and b.natsPublisher.Publish
	// These resolve via suffix to the Poll/Publish methods if they exist.
	// Bridge.Poll should have CalledBy including "Bridge.HandleMessage"
	for _, c := range allChunks {
		if c.Name == "Poll" && c.Receiver == "*Bridge" {
			found := false
			for _, cb := range c.CalledBy {
				if strings.Contains(cb, "HandleMessage") {
					found = true
				}
			}
			if !found {
				t.Errorf("Bridge.Poll CalledBy = %v, expected to include HandleMessage", c.CalledBy)
			}
			return
		}
	}
	t.Error("Bridge.Poll method not found")
}

func TestPreambleEnhancement(t *testing.T) {
	allChunks, meta := extractAllTestdata(t)
	ctx := context.Background()

	basic := NewBasicEnricher()
	enricher := NewGoTypeEnricher()
	for i := range allChunks {
		basic.Enrich(ctx, &allChunks[i], meta)
	}
	for i := range allChunks {
		enricher.Enrich(ctx, &allChunks[i], meta)
	}

	for _, c := range allChunks {
		if c.Name == "HandleOrderCreated" {
			if !strings.Contains(c.Preamble, "Parameters:") {
				t.Errorf("HandleOrderCreated preamble missing Parameters line: %s", c.Preamble)
			}
			if !strings.Contains(c.Preamble, "Returns:") {
				t.Errorf("HandleOrderCreated preamble missing Returns line: %s", c.Preamble)
			}
			if !strings.Contains(c.Preamble, "Calls:") {
				t.Errorf("HandleOrderCreated preamble missing Calls line: %s", c.Preamble)
			}
			return
		}
	}
	t.Error("HandleOrderCreated not found")
}

func TestBridgeImplementsPreamble(t *testing.T) {
	allChunks, meta := extractAllTestdata(t)
	ctx := context.Background()

	basic := NewBasicEnricher()
	enricher := NewGoTypeEnricher()
	for i := range allChunks {
		basic.Enrich(ctx, &allChunks[i], meta)
	}
	for i := range allChunks {
		enricher.Enrich(ctx, &allChunks[i], meta)
	}

	for _, c := range allChunks {
		if c.Name == "Bridge" && c.ChunkType == "struct" {
			if !strings.Contains(c.Preamble, "Implements: KafkaConsumer") {
				t.Errorf("Bridge preamble missing Implements line: %s", c.Preamble)
			}
			return
		}
	}
	t.Error("Bridge struct not found")
}

func TestParseMethodSig(t *testing.T) {
	tests := []struct {
		input       string
		wantName    string
		wantParams  int
		wantReturns int
		wantOk      bool
	}{
		{"Save(2)1", "Save", 2, 1, true},
		{"FindByID(2)2", "FindByID", 2, 2, true},
		{"Poll(1)2", "Poll", 1, 2, true},
		{"invalid", "", 0, 0, false},
	}

	for _, tt := range tests {
		sig, ok := parseMethodSig(tt.input)
		if ok != tt.wantOk {
			t.Errorf("parseMethodSig(%q): ok = %v, want %v", tt.input, ok, tt.wantOk)
			continue
		}
		if !ok {
			continue
		}
		if sig.Name != tt.wantName {
			t.Errorf("parseMethodSig(%q): name = %q, want %q", tt.input, sig.Name, tt.wantName)
		}
		if sig.ParamCount != tt.wantParams {
			t.Errorf("parseMethodSig(%q): params = %d, want %d", tt.input, sig.ParamCount, tt.wantParams)
		}
		if sig.ReturnCount != tt.wantReturns {
			t.Errorf("parseMethodSig(%q): returns = %d, want %d", tt.input, sig.ReturnCount, tt.wantReturns)
		}
	}
}
