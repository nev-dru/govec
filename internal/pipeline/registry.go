package pipeline

// Registry holds all pluggable pipeline components.
type Registry struct {
	extractors []Extractor
	enrichers  []Enricher
	rerankers  map[string]Reranker
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		rerankers: make(map[string]Reranker),
	}
}

// RegisterExtractor adds an extractor to the registry.
func (r *Registry) RegisterExtractor(e Extractor) {
	r.extractors = append(r.extractors, e)
}

// RegisterEnricher adds an enricher (order matters — enrichers run in registration order).
func (r *Registry) RegisterEnricher(e Enricher) {
	r.enrichers = append(r.enrichers, e)
}

// RegisterReranker adds a named reranker.
func (r *Registry) RegisterReranker(rr Reranker) {
	r.rerankers[rr.Name()] = rr
}

// ExtractorsFor returns all extractors that can handle the given path.
func (r *Registry) ExtractorsFor(path string) []Extractor {
	var result []Extractor
	for _, e := range r.extractors {
		if e.CanHandle(path) {
			result = append(result, e)
		}
	}
	return result
}

// Enrichers returns the ordered list of enrichers.
func (r *Registry) Enrichers() []Enricher {
	return r.enrichers
}

// Reranker returns a reranker by name, or nil if not found.
func (r *Registry) Reranker(name string) Reranker {
	return r.rerankers[name]
}
