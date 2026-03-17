package proxy

import (
	"fmt"

	"unifyai/internal/model"
)

// Route determines which provider handles a given model name.
type Route struct {
	Provider  *model.Provider
	ModelName string
}

// Router finds the correct provider for a given model name.
type Router struct {
	providers     map[string]*model.Provider
	modelMappings []model.ModelMapping
}

// NewRouter creates a router from the current config.
func NewRouter(cfg *model.Config) *Router {
	r := &Router{
		providers:     make(map[string]*model.Provider),
		modelMappings: cfg.ModelMappings,
	}
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if p.Enabled {
			r.providers[p.ID] = p
		}
	}
	return r
}

// Resolve finds the provider for a given model name.
// Falls back to: exact mapping → provider with same name → first enabled provider.
func (r *Router) Resolve(modelName string) (*Route, error) {
	// 1. Check explicit model mappings.
	for _, m := range r.modelMappings {
		if m.ModelName == modelName {
			if p, ok := r.providers[m.ProviderID]; ok {
				return &Route{Provider: p, ModelName: modelName}, nil
			}
		}
	}

	// 2. No mapping found. Try first enabled provider as fallback.
	for _, p := range r.providers {
		return &Route{Provider: p, ModelName: modelName}, nil
	}

	return nil, fmt.Errorf("no provider available for model %q", modelName)
}
