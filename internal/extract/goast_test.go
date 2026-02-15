package extract

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "sample")
}

func TestGoASTExtractor_CanHandle(t *testing.T) {
	ext := NewGoASTExtractor()

	tests := []struct {
		path string
		want bool
	}{
		{"handler.go", true},
		{"handler_test.go", false},
		{"types.go", true},
		{"main.py", false},
		{"config.yaml", false},
	}

	for _, tt := range tests {
		if got := ext.CanHandle(tt.path); got != tt.want {
			t.Errorf("CanHandle(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestGoASTExtractor_ExtractHandler(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "handler.go"))
	if err != nil {
		t.Fatal(err)
	}

	// Expect: OrderHandler struct, NewOrderHandler function, HandleOrderCreated method
	if len(chunks) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(chunks))
	}

	// Check OrderHandler struct
	found := false
	for _, c := range chunks {
		if c.Name == "OrderHandler" && c.ChunkType == "struct" {
			found = true
			if c.Package != "sample" {
				t.Errorf("OrderHandler: package = %q, want sample", c.Package)
			}
		}
	}
	if !found {
		t.Error("OrderHandler struct not found")
	}

	// Check NewOrderHandler function
	found = false
	for _, c := range chunks {
		if c.Name == "NewOrderHandler" && c.ChunkType == "function" {
			found = true
		}
	}
	if !found {
		t.Error("NewOrderHandler function not found")
	}

	// Check HandleOrderCreated method
	found = false
	for _, c := range chunks {
		if c.Name == "HandleOrderCreated" && c.ChunkType == "method" {
			found = true
			if c.Receiver != "*OrderHandler" {
				t.Errorf("HandleOrderCreated: receiver = %q, want *OrderHandler", c.Receiver)
			}
		}
	}
	if !found {
		t.Error("HandleOrderCreated method not found")
	}
}

func TestGoASTExtractor_ExtractTypes(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "types.go"))
	if err != nil {
		t.Fatal(err)
	}

	// Expect: OrderCreatedEvent, LineItem, Order structs + OrderRepository, BillingClient interfaces
	typeNames := map[string]string{
		"OrderCreatedEvent": "struct",
		"LineItem":          "struct",
		"Order":             "struct",
		"OrderRepository":   "interface",
		"BillingClient":     "interface",
	}

	for _, c := range chunks {
		expected, ok := typeNames[c.Name]
		if !ok {
			t.Errorf("unexpected chunk: %s (%s)", c.Name, c.ChunkType)
			continue
		}
		if c.ChunkType != expected {
			t.Errorf("%s: chunk_type = %q, want %q", c.Name, c.ChunkType, expected)
		}
		delete(typeNames, c.Name)
	}

	for name := range typeNames {
		t.Errorf("missing chunk: %s", name)
	}
}

func TestGoASTExtractor_ExtractBridge(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "bridge.go"))
	if err != nil {
		t.Fatal(err)
	}

	// Check CommitOffset method exists (the kafka ack test case)
	found := false
	for _, c := range chunks {
		if c.Name == "CommitOffset" && c.ChunkType == "method" {
			found = true
			if c.Receiver != "*Bridge" {
				t.Errorf("CommitOffset: receiver = %q, want *Bridge", c.Receiver)
			}
			if c.Code == "" {
				t.Error("CommitOffset: code is empty")
			}
		}
	}
	if !found {
		t.Error("CommitOffset method not found")
	}
}

func TestGoASTExtractor_ChunkIDs(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "handler.go"))
	if err != nil {
		t.Fatal(err)
	}

	ids := make(map[string]bool)
	for _, c := range chunks {
		if c.ID == "" {
			t.Errorf("chunk %s has empty ID", c.Name)
		}
		if ids[c.ID] {
			t.Errorf("duplicate ID: %s", c.ID)
		}
		ids[c.ID] = true
	}
}

func TestExtractParams(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "handler.go"))
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range chunks {
		if c.Name == "HandleOrderCreated" {
			want := []string{"context.Context", "OrderCreatedEvent"}
			if len(c.Params) != len(want) {
				t.Fatalf("HandleOrderCreated params = %v, want %v", c.Params, want)
			}
			for i, p := range c.Params {
				if p != want[i] {
					t.Errorf("HandleOrderCreated param[%d] = %q, want %q", i, p, want[i])
				}
			}

			wantReturns := []string{"error"}
			if len(c.Returns) != len(wantReturns) {
				t.Fatalf("HandleOrderCreated returns = %v, want %v", c.Returns, wantReturns)
			}
			if c.Returns[0] != "error" {
				t.Errorf("HandleOrderCreated return[0] = %q, want error", c.Returns[0])
			}
			return
		}
	}
	t.Error("HandleOrderCreated not found")
}

func TestExtractCallsOut(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "handler.go"))
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range chunks {
		if c.Name == "HandleOrderCreated" {
			// Should call h.repo.Save and h.billing.CreateInvoice
			wantCalls := map[string]bool{
				"h.repo.Save":              true,
				"h.billing.CreateInvoice":  true,
			}
			for _, call := range c.CallsOut {
				delete(wantCalls, call)
			}
			for missing := range wantCalls {
				t.Errorf("HandleOrderCreated missing call: %s (got %v)", missing, c.CallsOut)
			}
			return
		}
	}
	t.Error("HandleOrderCreated not found")
}

func TestExtractImports(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "handler.go"))
	if err != nil {
		t.Fatal(err)
	}

	// handler.go imports "context"
	for _, c := range chunks {
		found := false
		for _, imp := range c.Imports {
			if imp == "context" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("chunk %s: expected 'context' in imports, got %v", c.Name, c.Imports)
		}
	}
}

func TestInterfaceMethodSigs(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "types.go"))
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range chunks {
		if c.Name == "OrderRepository" && c.ChunkType == "interface" {
			// Save(ctx interface{}, order Order) error → Save(2)1
			// FindByID(ctx interface{}, id string) (Order, error) → FindByID(2)2
			wantSigs := map[string]bool{
				"Save(2)1":     true,
				"FindByID(2)2": true,
			}
			for _, sig := range c.Params {
				delete(wantSigs, sig)
			}
			for missing := range wantSigs {
				t.Errorf("OrderRepository missing sig: %s (got %v)", missing, c.Params)
			}
			return
		}
	}
	t.Error("OrderRepository interface not found")
}

func TestExprString_AdditionalTypes(t *testing.T) {
	// Test the exprString function with various AST node types via extraction
	// We test indirectly through the extraction of types.go which has []LineItem (ArrayType)
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "handler.go"))
	if err != nil {
		t.Fatal(err)
	}

	// NewOrderHandler should have params: OrderRepository, BillingClient
	for _, c := range chunks {
		if c.Name == "NewOrderHandler" {
			want := []string{"OrderRepository", "BillingClient"}
			if len(c.Params) != len(want) {
				t.Fatalf("NewOrderHandler params = %v, want %v", c.Params, want)
			}
			for i, p := range c.Params {
				if p != want[i] {
					t.Errorf("NewOrderHandler param[%d] = %q, want %q", i, p, want[i])
				}
			}
			// Returns: *OrderHandler
			if len(c.Returns) != 1 || c.Returns[0] != "*OrderHandler" {
				t.Errorf("NewOrderHandler returns = %v, want [*OrderHandler]", c.Returns)
			}
			return
		}
	}
	t.Error("NewOrderHandler not found")
}

func TestExtractBridge_PollMethod(t *testing.T) {
	ext := NewGoASTExtractor()
	ctx := context.Background()

	chunks, err := ext.Extract(ctx, filepath.Join(testdataDir(), "bridge.go"))
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, c := range chunks {
		if c.Name == "Poll" && c.ChunkType == "method" {
			found = true
			if c.Receiver != "*Bridge" {
				t.Errorf("Poll: receiver = %q, want *Bridge", c.Receiver)
			}
			if len(c.Params) != 1 || c.Params[0] != "context.Context" {
				t.Errorf("Poll: params = %v, want [context.Context]", c.Params)
			}
			if len(c.Returns) != 2 {
				t.Errorf("Poll: returns = %v, want 2 returns", c.Returns)
			}
			// Should call b.kafkaConsumer.Poll
			callFound := false
			for _, call := range c.CallsOut {
				if strings.Contains(call, "Poll") {
					callFound = true
				}
			}
			if !callFound {
				t.Errorf("Poll: expected call to kafkaConsumer.Poll in %v", c.CallsOut)
			}
		}
	}
	if !found {
		t.Error("Poll method not found")
	}
}
