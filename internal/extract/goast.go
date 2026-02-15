package extract

import (
	"context"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"

	"govec/internal/pipeline"
)

// GoASTExtractor extracts chunks from Go source files using go/ast.
type GoASTExtractor struct{}

func NewGoASTExtractor() *GoASTExtractor {
	return &GoASTExtractor{}
}

func (e *GoASTExtractor) Name() string { return "goast" }

func (e *GoASTExtractor) CanHandle(path string) bool {
	return strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
}

func (e *GoASTExtractor) Extract(_ context.Context, path string) ([]pipeline.Chunk, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	pkgName := file.Name.Name

	// Collect file-level imports
	var imports []string
	for _, imp := range file.Imports {
		impPath := strings.Trim(imp.Path.Value, `"`)
		imports = append(imports, impPath)
	}

	var chunks []pipeline.Chunk

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			chunk := extractFunc(fset, src, path, pkgName, d)
			chunks = append(chunks, chunk)

		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				chunk := extractType(fset, src, path, pkgName, d, ts)
				chunks = append(chunks, chunk)
			}
		}
	}

	// Attach file-level imports to every chunk
	for i := range chunks {
		chunks[i].Imports = imports
	}

	return chunks, nil
}

func extractFunc(fset *token.FileSet, src []byte, path, pkg string, fn *ast.FuncDecl) pipeline.Chunk {
	startPos := fset.Position(fn.Pos())
	endPos := fset.Position(fn.End())

	chunkType := "function"
	var receiver string
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		chunkType = "method"
		receiver = exprString(fn.Recv.List[0].Type)
	}

	code := string(src[startPos.Offset:endPos.Offset])

	return pipeline.Chunk{
		ID:        chunkID(path, startPos.Line, endPos.Line),
		FilePath:  path,
		LineStart: startPos.Line,
		LineEnd:   endPos.Line,
		ChunkType: chunkType,
		Name:      fn.Name.Name,
		Package:   pkg,
		Receiver:  receiver,
		Params:    extractParamTypes(fn.Type.Params),
		Returns:   extractParamTypes(fn.Type.Results),
		CallsOut:  extractCallsOut(fn.Body),
		Code:      code,
	}
}

func extractType(fset *token.FileSet, src []byte, path, pkg string, gd *ast.GenDecl, ts *ast.TypeSpec) pipeline.Chunk {
	// Use the GenDecl position if it has doc comments (covers the whole block),
	// otherwise use the TypeSpec position.
	startPos := fset.Position(gd.Pos())
	endPos := fset.Position(ts.End())

	var chunkType string
	var params []string
	switch t := ts.Type.(type) {
	case *ast.StructType:
		chunkType = "struct"
	case *ast.InterfaceType:
		chunkType = "interface"
		params = extractInterfaceMethodSigs(t)
	default:
		chunkType = "type"
	}

	code := string(src[startPos.Offset:endPos.Offset])

	return pipeline.Chunk{
		ID:        chunkID(path, startPos.Line, endPos.Line),
		FilePath:  path,
		LineStart: startPos.Line,
		LineEnd:   endPos.Line,
		ChunkType: chunkType,
		Name:      ts.Name.Name,
		Package:   pkg,
		Params:    params,
		Code:      code,
	}
}

func chunkID(path string, start, end int) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d", path, start, end)))
	return fmt.Sprintf("%x", h[:8])
}

// exprString returns a simple string representation of a type expression.
func exprString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return "*" + exprString(e.X)
	case *ast.SelectorExpr:
		return exprString(e.X) + "." + e.Sel.Name
	case *ast.IndexExpr:
		return exprString(e.X) + "[" + exprString(e.Index) + "]"
	case *ast.ArrayType:
		return "[]" + exprString(e.Elt)
	case *ast.MapType:
		return "map[" + exprString(e.Key) + "]" + exprString(e.Value)
	case *ast.Ellipsis:
		return "..." + exprString(e.Elt)
	case *ast.FuncType:
		return "func(...)"
	case *ast.InterfaceType:
		return "interface{}"
	case *ast.ChanType:
		switch e.Dir {
		case ast.RECV:
			return "<-chan " + exprString(e.Value)
		case ast.SEND:
			return "chan<- " + exprString(e.Value)
		default:
			return "chan " + exprString(e.Value)
		}
	case *ast.ParenExpr:
		return "(" + exprString(e.X) + ")"
	case *ast.IndexListExpr:
		parts := make([]string, len(e.Indices))
		for i, idx := range e.Indices {
			parts[i] = exprString(idx)
		}
		return exprString(e.X) + "[" + strings.Join(parts, ", ") + "]"
	default:
		return fmt.Sprintf("%T", expr)
	}
}

// extractParamTypes returns type strings from a FieldList (params or results).
func extractParamTypes(fields *ast.FieldList) []string {
	if fields == nil || len(fields.List) == 0 {
		return nil
	}
	var types []string
	for _, f := range fields.List {
		t := exprString(f.Type)
		// If multiple names share a type (e.g. a, b int), emit once per name
		count := len(f.Names)
		if count == 0 {
			count = 1 // unnamed param/return
		}
		for range count {
			types = append(types, t)
		}
	}
	return types
}

// extractCallsOut walks a function body and returns unique call target names.
func extractCallsOut(body *ast.BlockStmt) []string {
	if body == nil {
		return nil
	}
	seen := map[string]bool{}
	var calls []string
	ast.Inspect(body, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := callExprName(ce)
		if name != "" && !seen[name] {
			seen[name] = true
			calls = append(calls, name)
		}
		return true
	})
	return calls
}

// callExprName returns a readable name for a call expression.
func callExprName(ce *ast.CallExpr) string {
	switch fn := ce.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		return selectorChain(fn)
	}
	return ""
}

// selectorChain builds a dotted name from nested selector expressions.
func selectorChain(sel *ast.SelectorExpr) string {
	switch x := sel.X.(type) {
	case *ast.Ident:
		return x.Name + "." + sel.Sel.Name
	case *ast.SelectorExpr:
		return selectorChain(x) + "." + sel.Sel.Name
	default:
		return sel.Sel.Name
	}
}

// countFields returns the number of individual parameters in a FieldList.
func countFields(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	count := 0
	for _, f := range fl.List {
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		count += n
	}
	return count
}

// extractInterfaceMethodSigs returns compact method signatures for interface chunks.
// Format: "MethodName(paramCount)returnCount"
func extractInterfaceMethodSigs(iface *ast.InterfaceType) []string {
	if iface == nil || iface.Methods == nil {
		return nil
	}
	var sigs []string
	for _, m := range iface.Methods.List {
		ft, ok := m.Type.(*ast.FuncType)
		if !ok {
			continue
		}
		for _, name := range m.Names {
			sig := fmt.Sprintf("%s(%d)%d", name.Name, countFields(ft.Params), countFields(ft.Results))
			sigs = append(sigs, sig)
		}
	}
	return sigs
}
