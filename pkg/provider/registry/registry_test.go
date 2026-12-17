package registry

import (
	"testing"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
)

// TestProviders checks that the provider name in a template finds its provider.
func TestProviders(t *testing.T) {
	providers := NewProviders(t.TempDir())
	found, ok := GetProvider(providers, tmpl.DockerComposeProvider)
	assert.True(t, ok)
	assert.Equal(t, tmpl.DockerComposeProvider, found.Name())

	_, ok = GetProvider(providers, "podman")
	assert.False(t, ok)
}
