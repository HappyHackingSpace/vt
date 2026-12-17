// Package registry manages the collection of available providers.
package registry

import (
	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/happyhackingspace/vt/pkg/provider/dockercompose"
)

// NewProviders creates and returns a map of all available providers. They read
// the templates from templatesPath.
func NewProviders(templatesPath string) map[string]provider.Provider {
	compose := dockercompose.NewDockerCompose(templatesPath)
	return map[string]provider.Provider{compose.Name(): compose}
}

// GetProvider retrieves a provider by name from the given providers map.
func GetProvider(providers map[string]provider.Provider, name string) (provider.Provider, bool) {
	p, ok := providers[name]
	return p, ok
}
