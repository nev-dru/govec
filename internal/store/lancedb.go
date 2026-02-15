package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/apache/arrow/go/v17/arrow"
	"github.com/apache/arrow/go/v17/arrow/array"
	"github.com/apache/arrow/go/v17/arrow/memory"
	"github.com/lancedb/lancedb-go/pkg/contracts"
	"github.com/lancedb/lancedb-go/pkg/lancedb"

	"govec/internal/pipeline"
)

const EmbeddingDim = 384

// Store wraps LanceDB for vector storage and search.
type Store struct {
	conn   contracts.IConnection
	table  contracts.ITable
	dbDir  string
	schema *arrow.Schema
}

// NewStore creates or opens a LanceDB store at the given directory.
func NewStore(ctx context.Context, dbDir string) (*Store, error) {
	conn, err := lancedb.Connect(ctx, dbDir, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to lancedb at %s: %w", dbDir, err)
	}

	schema := buildSchema()

	s := &Store{
		conn:   conn,
		dbDir:  dbDir,
		schema: schema,
	}

	return s, nil
}

// EnsureTable creates the chunks table if it doesn't exist, or opens it.
func (s *Store) EnsureTable(ctx context.Context) error {
	lanceSchema, err := lancedb.NewSchema(s.schema)
	if err != nil {
		return fmt.Errorf("create lance schema: %w", err)
	}

	table, err := s.conn.CreateTable(ctx, "chunks", lanceSchema)
	if err != nil {
		// Table may already exist — try opening it
		table, err = s.conn.OpenTable(ctx, "chunks")
		if err != nil {
			return fmt.Errorf("open table: %w", err)
		}
	}

	s.table = table
	return nil
}

func buildSchema() *arrow.Schema {
	return arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "file_path", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "line_start", Type: arrow.PrimitiveTypes.Int32, Nullable: false},
		{Name: "line_end", Type: arrow.PrimitiveTypes.Int32, Nullable: false},
		{Name: "chunk_type", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "name", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "package", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "service", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "code", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "preamble", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "receiver", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "params", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "returns", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "implements", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "calls_out", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "called_by", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "imports", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "vector", Type: arrow.FixedSizeListOf(EmbeddingDim, arrow.PrimitiveTypes.Float32), Nullable: false},
	}, nil)
}

// Insert stores chunks into LanceDB.
func (s *Store) Insert(ctx context.Context, chunks []pipeline.Chunk) error {
	if len(chunks) == 0 {
		return nil
	}

	pool := memory.NewGoAllocator()
	record, err := chunksToRecord(pool, s.schema, chunks)
	if err != nil {
		return fmt.Errorf("build record: %w", err)
	}
	defer record.Release()

	return s.table.Add(ctx, record, nil)
}

func chunksToRecord(pool memory.Allocator, schema *arrow.Schema, chunks []pipeline.Chunk) (arrow.Record, error) {
	n := len(chunks)

	idB := array.NewStringBuilder(pool)
	defer idB.Release()
	filePathB := array.NewStringBuilder(pool)
	defer filePathB.Release()
	lineStartB := array.NewInt32Builder(pool)
	defer lineStartB.Release()
	lineEndB := array.NewInt32Builder(pool)
	defer lineEndB.Release()
	chunkTypeB := array.NewStringBuilder(pool)
	defer chunkTypeB.Release()
	nameB := array.NewStringBuilder(pool)
	defer nameB.Release()
	packageB := array.NewStringBuilder(pool)
	defer packageB.Release()
	serviceB := array.NewStringBuilder(pool)
	defer serviceB.Release()
	codeB := array.NewStringBuilder(pool)
	defer codeB.Release()
	preambleB := array.NewStringBuilder(pool)
	defer preambleB.Release()
	receiverB := array.NewStringBuilder(pool)
	defer receiverB.Release()
	paramsB := array.NewStringBuilder(pool)
	defer paramsB.Release()
	returnsB := array.NewStringBuilder(pool)
	defer returnsB.Release()
	implementsB := array.NewStringBuilder(pool)
	defer implementsB.Release()
	callsOutB := array.NewStringBuilder(pool)
	defer callsOutB.Release()
	calledByB := array.NewStringBuilder(pool)
	defer calledByB.Release()
	importsB := array.NewStringBuilder(pool)
	defer importsB.Release()

	// Build vector column
	vecB := array.NewFixedSizeListBuilder(pool, EmbeddingDim, arrow.PrimitiveTypes.Float32)
	defer vecB.Release()
	vecValB := vecB.ValueBuilder().(*array.Float32Builder)

	for _, c := range chunks {
		idB.Append(c.ID)
		filePathB.Append(c.FilePath)
		lineStartB.Append(int32(c.LineStart))
		lineEndB.Append(int32(c.LineEnd))
		chunkTypeB.Append(c.ChunkType)
		nameB.Append(c.Name)
		packageB.Append(c.Package)
		serviceB.Append(c.Service)
		codeB.Append(c.Code)
		preambleB.Append(c.Preamble)
		receiverB.Append(c.Receiver)
		paramsB.Append(sliceToJSON(c.Params))
		returnsB.Append(sliceToJSON(c.Returns))
		implementsB.Append(sliceToJSON(c.Implements))
		callsOutB.Append(sliceToJSON(c.CallsOut))
		calledByB.Append(sliceToJSON(c.CalledBy))
		importsB.Append(sliceToJSON(c.Imports))

		vecB.Append(true)
		if len(c.Vector) != EmbeddingDim {
			return nil, fmt.Errorf("chunk %s has vector dim %d, expected %d", c.ID, len(c.Vector), EmbeddingDim)
		}
		for _, v := range c.Vector {
			vecValB.Append(v)
		}
	}

	columns := []arrow.Array{
		idB.NewArray(),
		filePathB.NewArray(),
		lineStartB.NewArray(),
		lineEndB.NewArray(),
		chunkTypeB.NewArray(),
		nameB.NewArray(),
		packageB.NewArray(),
		serviceB.NewArray(),
		codeB.NewArray(),
		preambleB.NewArray(),
		receiverB.NewArray(),
		paramsB.NewArray(),
		returnsB.NewArray(),
		implementsB.NewArray(),
		callsOutB.NewArray(),
		calledByB.NewArray(),
		importsB.NewArray(),
		vecB.NewArray(),
	}
	for _, col := range columns {
		defer col.Release()
	}

	return array.NewRecord(schema, columns, int64(n)), nil
}

// Search performs a vector similarity search.
func (s *Store) Search(ctx context.Context, vector []float32, limit int, filters map[string]string) ([]pipeline.SearchResult, error) {
	var where string
	for k, v := range filters {
		if where != "" {
			where += " AND "
		}
		where += fmt.Sprintf("%s = '%s'", k, v)
	}

	var results []map[string]interface{}
	var err error

	if where != "" {
		results, err = s.table.VectorSearchWithFilter(ctx, "vector", vector, limit, where)
	} else {
		results, err = s.table.VectorSearch(ctx, "vector", vector, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("vector search: %w", err)
	}

	return mapToSearchResults(results), nil
}

func mapToSearchResults(rows []map[string]interface{}) []pipeline.SearchResult {
	results := make([]pipeline.SearchResult, 0, len(rows))
	for _, row := range rows {
		distance := getFloat32(row, "_distance")
		score := 1.0 - distance

		results = append(results, pipeline.SearchResult{
			Chunk: pipeline.Chunk{
				ID:         getString(row, "id"),
				FilePath:   getString(row, "file_path"),
				LineStart:  getInt(row, "line_start"),
				LineEnd:    getInt(row, "line_end"),
				ChunkType:  getString(row, "chunk_type"),
				Name:       getString(row, "name"),
				Package:    getString(row, "package"),
				Service:    getString(row, "service"),
				Code:       getString(row, "code"),
				Preamble:   getString(row, "preamble"),
				Receiver:   getString(row, "receiver"),
				Params:     jsonToSlice(getString(row, "params")),
				Returns:    jsonToSlice(getString(row, "returns")),
				Implements: jsonToSlice(getString(row, "implements")),
				CallsOut:   jsonToSlice(getString(row, "calls_out")),
				CalledBy:   jsonToSlice(getString(row, "called_by")),
				Imports:    jsonToSlice(getString(row, "imports")),
			},
			Score: float32(score),
		})
	}
	return results
}

func getString(m map[string]interface{}, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func getInt(m map[string]interface{}, key string) int {
	if v, ok := m[key]; ok {
		switch val := v.(type) {
		case int:
			return val
		case int32:
			return int(val)
		case int64:
			return int(val)
		case float64:
			return int(val)
		}
	}
	return 0
}

func getFloat32(m map[string]interface{}, key string) float64 {
	if v, ok := m[key]; ok {
		switch val := v.(type) {
		case float32:
			return float64(val)
		case float64:
			return val
		}
	}
	return 0
}

// Count returns the number of rows in the table.
func (s *Store) Count(ctx context.Context) (int64, error) {
	return s.table.Count(ctx)
}

// Delete removes rows matching the filter expression.
func (s *Store) Delete(ctx context.Context, filter string) error {
	return s.table.Delete(ctx, filter)
}

func sliceToJSON(s []string) string {
	if len(s) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(s)
	return string(b)
}

func jsonToSlice(s string) []string {
	if s == "" || s == "[]" {
		return nil
	}
	var result []string
	json.Unmarshal([]byte(s), &result)
	return result
}

// Close releases database resources.
func (s *Store) Close() error {
	if s.table != nil {
		s.table.Close()
	}
	if s.conn != nil {
		s.conn.Close()
	}
	return nil
}
