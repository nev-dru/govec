package enrich

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"govec/internal/pipeline"
)

// methodSig is a compact method signature for interface satisfaction checks.
type methodSig struct {
	Name       string
	ParamCount int
	ReturnCount int
}

// GoTypeEnricher populates type metadata (Implements, CalledBy) and enhances preambles.
type GoTypeEnricher struct {
	once          sync.Once
	structMethods map[string][]methodSig   // receiverBase → method sigs
	ifaceMethods  map[string][]methodSig   // interfaceName → method sigs
	callIndex     map[string][]*pipeline.Chunk // callableName → chunks
}

func NewGoTypeEnricher() *GoTypeEnricher {
	return &GoTypeEnricher{}
}

func (e *GoTypeEnricher) Name() string { return "gotype" }

func (e *GoTypeEnricher) Enrich(_ context.Context, chunk *pipeline.Chunk, meta *pipeline.ProjectMeta) error {
	e.once.Do(func() {
		e.buildMaps(meta)
	})

	// Interface satisfaction: for struct chunks, check what interfaces they implement.
	if chunk.ChunkType == "struct" {
		chunk.Implements = e.findImplements(chunk.Name)
	}

	// CalledBy resolution: for each chunk's CallsOut, find the target and add CalledBy.
	// (handled in buildCalledBy, runs once during buildMaps)

	// Enhanced preamble: append type info lines.
	e.enhancePreamble(chunk)

	return nil
}

func (e *GoTypeEnricher) buildMaps(meta *pipeline.ProjectMeta) {
	e.structMethods = make(map[string][]methodSig)
	e.ifaceMethods = make(map[string][]methodSig)
	e.callIndex = make(map[string][]*pipeline.Chunk)

	// Gather all chunks across services.
	var allChunks []*pipeline.Chunk
	for _, chunks := range meta.ChunksByService {
		allChunks = append(allChunks, chunks...)
	}

	// 1. Build structMethods: receiverBase → method sigs
	for _, c := range allChunks {
		if c.ChunkType != "method" {
			continue
		}
		base := receiverBase(c.Receiver)
		if base == "" {
			continue
		}
		sig := methodSig{
			Name:        c.Name,
			ParamCount:  len(c.Params),
			ReturnCount: len(c.Returns),
		}
		e.structMethods[base] = append(e.structMethods[base], sig)
	}

	// 2. Build ifaceMethods: parse compact sigs from interface chunk Params
	for _, c := range allChunks {
		if c.ChunkType != "interface" || len(c.Params) == 0 {
			continue
		}
		var sigs []methodSig
		for _, p := range c.Params {
			sig, ok := parseMethodSig(p)
			if ok {
				sigs = append(sigs, sig)
			}
		}
		if len(sigs) > 0 {
			e.ifaceMethods[c.Name] = sigs
		}
	}

	// 3. Build callIndex: index functions/methods by multiple name forms
	for _, c := range allChunks {
		if c.ChunkType != "function" && c.ChunkType != "method" {
			continue
		}
		// Index by bare name
		e.callIndex[c.Name] = append(e.callIndex[c.Name], c)
		// Index by Receiver.Name for methods
		if c.Receiver != "" {
			base := receiverBase(c.Receiver)
			if base != "" {
				qualified := base + "." + c.Name
				e.callIndex[qualified] = append(e.callIndex[qualified], c)
			}
		}
	}

	// 4. Resolve CalledBy
	e.buildCalledBy(allChunks)
}

func (e *GoTypeEnricher) buildCalledBy(allChunks []*pipeline.Chunk) {
	for _, caller := range allChunks {
		if len(caller.CallsOut) == 0 {
			continue
		}
		callerLabel := caller.Name
		if caller.Receiver != "" {
			callerLabel = receiverBase(caller.Receiver) + "." + caller.Name
		}

		for _, callName := range caller.CallsOut {
			targets := e.resolveCall(callName)
			for _, target := range targets {
				if !containsStr(target.CalledBy, callerLabel) {
					target.CalledBy = append(target.CalledBy, callerLabel)
				}
			}
		}
	}
}

// resolveCall tries progressive suffix matching to find call targets.
func (e *GoTypeEnricher) resolveCall(callName string) []*pipeline.Chunk {
	// Try exact match first
	if targets := e.callIndex[callName]; len(targets) > 0 {
		return targets
	}
	// Try dropping leading segments: "h.repo.Save" → "repo.Save" → "Save"
	parts := strings.Split(callName, ".")
	for i := 1; i < len(parts); i++ {
		suffix := strings.Join(parts[i:], ".")
		if targets := e.callIndex[suffix]; len(targets) > 0 {
			return targets
		}
	}
	return nil
}

// findImplements checks which interfaces a struct satisfies.
func (e *GoTypeEnricher) findImplements(structName string) []string {
	methods, ok := e.structMethods[structName]
	if !ok {
		return nil
	}

	var implements []string
	for ifaceName, ifaceSigs := range e.ifaceMethods {
		if satisfies(methods, ifaceSigs) {
			implements = append(implements, ifaceName)
		}
	}
	return implements
}

// satisfies checks if structMethods is a superset of ifaceSigs.
func satisfies(structMethods, ifaceSigs []methodSig) bool {
	for _, req := range ifaceSigs {
		found := false
		for _, have := range structMethods {
			if have.Name == req.Name && have.ParamCount == req.ParamCount && have.ReturnCount == req.ReturnCount {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (e *GoTypeEnricher) enhancePreamble(chunk *pipeline.Chunk) {
	var lines []string

	if len(chunk.Params) > 0 && chunk.ChunkType != "interface" {
		lines = append(lines, "Parameters: "+strings.Join(chunk.Params, ", "))
	}
	if len(chunk.Returns) > 0 {
		lines = append(lines, "Returns: "+strings.Join(chunk.Returns, ", "))
	}
	if len(chunk.Implements) > 0 {
		lines = append(lines, "Implements: "+strings.Join(chunk.Implements, ", "))
	}
	if len(chunk.CallsOut) > 0 {
		lines = append(lines, "Calls: "+strings.Join(chunk.CallsOut, ", "))
	}
	if len(chunk.CalledBy) > 0 {
		lines = append(lines, "Called by: "+strings.Join(chunk.CalledBy, ", "))
	}

	if len(lines) > 0 {
		chunk.Preamble += "\n" + strings.Join(lines, "\n")
	}
}

// receiverBase extracts the base type name from a receiver string (e.g. "*Bridge" → "Bridge").
func receiverBase(recv string) string {
	return strings.TrimPrefix(recv, "*")
}

// parseMethodSig parses "MethodName(paramCount)returnCount" → methodSig.
func parseMethodSig(s string) (methodSig, bool) {
	parenOpen := strings.Index(s, "(")
	parenClose := strings.Index(s, ")")
	if parenOpen < 0 || parenClose < 0 || parenClose <= parenOpen {
		return methodSig{}, false
	}

	name := s[:parenOpen]
	var paramCount, returnCount int
	fmt.Sscanf(s[parenOpen+1:parenClose], "%d", &paramCount)
	fmt.Sscanf(s[parenClose+1:], "%d", &returnCount)

	return methodSig{
		Name:        name,
		ParamCount:  paramCount,
		ReturnCount: returnCount,
	}, true
}

func containsStr(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}
