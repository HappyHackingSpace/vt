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
	// FlagKeyPath is the file that holds the key the flags of the labs come from.
	FlagKeyPath string
	LogLevel    string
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
	config := &Config{LogLevel: "info", FlagKeyPath: StatePath("flag-key")}
	if homeDir, err := os.UserHomeDir(); err == nil {
		config.TemplatesPath = templatesPath(homeDir)
	}
	return config
}

// StatePath returns the file name in the vt folder of XDG_STATE_HOME, which is
// ~/.local/state when the variable is not set. It is empty when the home
// directory is unknown.
func StatePath(name string) string {
	stateHome := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(stateHome) {
		// The XDG specification says to ignore a relative path.
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		stateHome = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateHome, "vt", name)
}

// templatesPath returns where the templates repository lives. An install that
// has ~/vt-templates keeps it. A new install uses vt/templates in XDG_DATA_HOME,
// which is ~/.local/share when the variable is not set.
func templatesPath(homeDir string) string {
	old := filepath.Join(homeDir, "vt-templates")
	if _, err := os.Stat(old); err == nil {
		return old
	}
	// shortcut: the same path on every system. Use the Windows and macOS
	// folders when a user asks for them.
	dataHome := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dataHome) {
		// The XDG specification says to ignore a relative path.
		dataHome = filepath.Join(homeDir, ".local", "share")
	}
	return filepath.Join(dataHome, "vt", "templates")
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
