// Package presets adapts print-provider catalogs to app-owned format parameters.
package presets

import (
	"errors"
	"sort"

	"photobook/internal/printing"
)

// Field describes one ordered provider selection.
type Field struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// Combination is one valid set of provider input values and display labels.
type Combination struct {
	Values map[string]string `json:"values"`
	Labels map[string]string `json:"labels"`
}

// Provider resolves provider-specific selections into generic print parameters.
type Provider interface {
	ID() string
	Name() string
	Fields() []Field
	Combinations() []Combination
	Resolve(map[string]string) (printing.FormatParameters, error)
}

// Summary identifies one configured provider.
type Summary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Registry contains configured preset providers.
type Registry struct {
	providers map[string]Provider
}

// NewRegistry constructs a provider registry and rejects duplicate identifiers.
func NewRegistry(providers ...Provider) (*Registry, error) {
	registry := &Registry{providers: make(map[string]Provider, len(providers))}
	for _, provider := range providers {
		if provider == nil || provider.ID() == "" {
			return nil, errors.New("preset provider requires an ID")
		}
		if _, exists := registry.providers[provider.ID()]; exists {
			return nil, errors.New("duplicate preset provider " + provider.ID())
		}
		registry.providers[provider.ID()] = provider
	}
	return registry, nil
}

// List returns configured providers in stable display-name order.
func (registry *Registry) List() []Summary {
	if registry == nil {
		return nil
	}
	providers := make([]Summary, 0, len(registry.providers))
	for _, provider := range registry.providers {
		providers = append(providers, Summary{ID: provider.ID(), Name: provider.Name()})
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
	return providers
}

// Get returns a provider by its stable identifier.
func (registry *Registry) Get(providerID string) (Provider, bool) {
	if registry == nil {
		return nil, false
	}
	provider, ok := registry.providers[providerID]
	return provider, ok
}
