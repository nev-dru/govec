package enrich

import (
	"context"
	"strings"
	"testing"

	"govec/internal/pipeline"
)

func TestBasicEnricher_Function(t *testing.T) {
	e := NewBasicEnricher()
	chunk := &pipeline.Chunk{
		ChunkType: "function",
		Name:      "NewOrderHandler",
		Package:   "handlers",
		FilePath:  "handlers/order.go",
		LineStart: 15,
		LineEnd:   20,
	}

	err := e.Enrich(context.Background(), chunk, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(chunk.Preamble, "function") {
		t.Error("preamble should contain 'function'")
	}
	if !strings.Contains(chunk.Preamble, "NewOrderHandler") {
		t.Error("preamble should contain function name")
	}
	if !strings.Contains(chunk.Preamble, "handlers") {
		t.Error("preamble should contain package name")
	}
}

func TestBasicEnricher_Method(t *testing.T) {
	e := NewBasicEnricher()
	chunk := &pipeline.Chunk{
		ChunkType: "method",
		Name:      "HandleOrderCreated",
		Package:   "handlers",
		Receiver:  "*OrderHandler",
		FilePath:  "handlers/order.go",
		LineStart: 25,
		LineEnd:   45,
		Service:   "order-service",
	}

	err := e.Enrich(context.Background(), chunk, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(chunk.Preamble, "method") {
		t.Error("preamble should contain 'method'")
	}
	if !strings.Contains(chunk.Preamble, "*OrderHandler") {
		t.Error("preamble should contain receiver")
	}
	if !strings.Contains(chunk.Preamble, "order-service") {
		t.Error("preamble should contain service name")
	}
}

func TestBasicEnricher_Struct(t *testing.T) {
	e := NewBasicEnricher()
	chunk := &pipeline.Chunk{
		ChunkType: "struct",
		Name:      "OrderCreatedEvent",
		Package:   "events",
		FilePath:  "events/order.go",
		LineStart: 5,
		LineEnd:   12,
	}

	err := e.Enrich(context.Background(), chunk, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(chunk.Preamble, "struct") {
		t.Error("preamble should contain 'struct'")
	}
	if !strings.Contains(chunk.Preamble, "OrderCreatedEvent") {
		t.Error("preamble should contain type name")
	}
}

func TestBasicEnricher_Interface(t *testing.T) {
	e := NewBasicEnricher()
	chunk := &pipeline.Chunk{
		ChunkType: "interface",
		Name:      "EventConsumer",
		Package:   "messaging",
		FilePath:  "messaging/consumer.go",
		LineStart: 10,
		LineEnd:   15,
	}

	err := e.Enrich(context.Background(), chunk, nil)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(chunk.Preamble, "interface") {
		t.Error("preamble should contain 'interface'")
	}
}
