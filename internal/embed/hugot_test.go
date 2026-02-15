//go:build ORT

package embed

import (
	"context"
	"math"
	"testing"
)

func TestHugotEmbedder_SingleEmbed(t *testing.T) {
	embedder, err := NewHugotEmbedder(HugotConfig{
		ModelName: "BAAI/bge-small-en-v1.5",
		ModelDir:  t.TempDir(),
		Dim:       384,
	})
	if err != nil {
		t.Fatalf("create embedder: %v", err)
	}
	defer embedder.Close()

	ctx := context.Background()
	result, err := embedder.Embed(ctx, []string{"func main() { fmt.Println(\"hello\") }"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}

	if len(result) != 1 {
		t.Fatalf("expected 1 embedding, got %d", len(result))
	}

	if len(result[0]) != 384 {
		t.Fatalf("expected 384 dims, got %d", len(result[0]))
	}

	// Check non-zero
	allZero := true
	for _, v := range result[0] {
		if v != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		t.Error("embedding is all zeros")
	}
}

func TestHugotEmbedder_BatchEmbed(t *testing.T) {
	embedder, err := NewHugotEmbedder(HugotConfig{
		ModelName: "BAAI/bge-small-en-v1.5",
		ModelDir:  t.TempDir(),
		Dim:       384,
	})
	if err != nil {
		t.Fatalf("create embedder: %v", err)
	}
	defer embedder.Close()

	ctx := context.Background()
	texts := []string{
		"func handleKafkaMessage(ctx context.Context, msg Message) error",
		"type OrderCreatedEvent struct { OrderID string }",
		"func (b *Bridge) CommitOffset(ctx context.Context, offset int64) error",
	}

	result, err := embedder.Embed(ctx, texts)
	if err != nil {
		t.Fatalf("embed: %v", err)
	}

	if len(result) != 3 {
		t.Fatalf("expected 3 embeddings, got %d", len(result))
	}

	for i, emb := range result {
		if len(emb) != 384 {
			t.Errorf("embedding %d: expected 384 dims, got %d", i, len(emb))
		}
	}

	// Log cosine similarities
	sim01 := cosineSim(result[0], result[1])
	sim02 := cosineSim(result[0], result[2])
	sim12 := cosineSim(result[1], result[2])
	t.Logf("Similarity kafka-handler vs order-event: %.4f", sim01)
	t.Logf("Similarity kafka-handler vs commit-offset: %.4f", sim02)
	t.Logf("Similarity order-event vs commit-offset: %.4f", sim12)
}

func cosineSim(a, b []float32) float64 {
	var dot, normA, normB float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
