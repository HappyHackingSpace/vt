// Package app provides the application dependency container and configuration.
package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/happyhackingspace/vt/pkg/template"
)

// Config holds application configuration.
type Config struct {
	TemplatesPath string
	LogLevel      string
}

// App is the dependency container for the application.
type App struct {
	Templates map[string]template.Template
	Playbooks map[string]template.Playbook
	Providers map[string]provider.Provider
	Config    *Config
}

// DefaultConfig returns the default application configuration. TemplatesPath is
// empty when the home directory is unknown: loading the templates is then an
// error, and the commands that need no template still work.
func DefaultConfig() *Config {
	config := &Config{LogLevel: "info"}
	if homeDir, err := os.UserHomeDir(); err == nil {
		config.TemplatesPath = filepath.Join(homeDir, "vt-templates")
	}
	return config
}

// NewApp creates a new App instance with the given dependencies. Templates and
// playbooks stay empty until LoadTemplates runs.
func NewApp(providers map[string]provider.Provider, config *Config) *App {
	return &App{
		Providers: providers,
		Config:    config,
	}
}

// LoadTemplates reads the templates and playbooks from Config.TemplatesPath and
// clones the templates repository first when that path does not exist. Only the
// commands that need a template call it, so that a broken repository cannot
// block the others, above all stop.
func (a *App) LoadTemplates(ctx context.Context) error {
	templates, playbooks, err := template.LoadRepo(ctx, a.Config.TemplatesPath)
	if err != nil {
		return fmt.Errorf("failed to load templates: %w", err)
	}
	a.Templates = templates
	a.Playbooks = playbooks
	return nil
}

// GetProvider retrieves a provider by name from the app's provider map.
func (a *App) GetProvider(name string) (provider.Provider, bool) {
	p, ok := a.Providers[name]
	return p, ok
}
