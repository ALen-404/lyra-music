package provider

import "fmt"

// Registry holds every compiled-in provider. Unconfigured providers stay in the
// map so error messages can distinguish "no such provider" from "you forgot the
// API key", but they are hidden from the public catalog.
type Registry struct {
	providers map[string]Provider
	order     []string
}

func NewRegistry(ps ...Provider) *Registry {
	r := &Registry{providers: make(map[string]Provider, len(ps))}
	for _, p := range ps {
		r.providers[p.Name()] = p
		r.order = append(r.order, p.Name())
	}
	return r
}

// Get returns a configured provider by name.
func (r *Registry) Get(name string) (Provider, error) {
	p, ok := r.providers[name]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", name)
	}
	if !p.Configured() {
		return nil, fmt.Errorf("provider %q: %w", name, ErrNotConfigured)
	}
	return p, nil
}

// CatalogEntry is one usable provider and its models, as served to the client.
type CatalogEntry struct {
	Provider string  `json:"provider"`
	Models   []Model `json:"models"`
}

// Catalog lists only providers that are ready to use.
func (r *Registry) Catalog() []CatalogEntry {
	out := make([]CatalogEntry, 0, len(r.order))
	for _, name := range r.order {
		p := r.providers[name]
		if !p.Configured() {
			continue
		}
		out = append(out, CatalogEntry{Provider: name, Models: p.Models()})
	}
	return out
}
