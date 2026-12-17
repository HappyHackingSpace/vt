// Package provider defines interfaces and types for managing vulnerable target environments.
package provider

import (
	"context"
	"time"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
)

// ListDeployment represents a running deployment discovered from the provider.
type ListDeployment struct {
	ProviderName string
	TemplateID   string
	Status       string
	// Health is "starting", "healthy" or "unhealthy", and empty when no running
	// container has a health check.
	Health    string
	CreatedAt time.Time
	// Addresses lists the published ports, one entry for each port, as
	// "<host>:<port> -> <container port>/<protocol> (<service>)".
	Addresses []string
}

// Provider defines the interface for managing vulnerable target environments.
// Canceling ctx stops the call. A canceled Start also removes what it created.
type Provider interface {
	Name() string
	Start(ctx context.Context, template *tmpl.Template) error
	Stop(ctx context.Context, template *tmpl.Template) error
	List(ctx context.Context) ([]ListDeployment, error)
}

// LogReader is what a Provider also implements when it can read the output of
// a deployment.
type LogReader interface {
	// Logs returns the last lines of each container, as "<service> | <line>".
	Logs(ctx context.Context, templateID string, lines int) (string, error)
}
