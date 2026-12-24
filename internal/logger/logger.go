// Package logger provides logging functionality for the vulnerable target application.
package logger

import (
	"io"
	"os"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"golang.org/x/term"
)

// Config holds logger configuration options.
type Config struct {
	Level      string
	Output     io.Writer
	TimeFormat string
	NoColor    bool
}

// DefaultConfig returns the default logger configuration. Logs go to stderr, so
// that stdout holds only the output of the command.
func DefaultConfig() *Config {
	return &Config{
		Level:      "info",
		Output:     os.Stderr,
		TimeFormat: time.TimeOnly,
		NoColor:    !IsTerminal(os.Stderr),
	}
}

// IsTerminal reports whether file is a terminal and not a regular file, a pipe
// or the null device, which is a character device like a terminal.
func IsTerminal(file *os.File) bool {
	return term.IsTerminal(int(file.Fd())) // #nosec G115 -- a file descriptor fits an int
}

// New creates a new zerolog.Logger with the given configuration.
// This is a pure factory function that returns a configured logger
// without modifying any global state.
// If cfg is nil, DefaultConfig() is used.
func New(cfg *Config) zerolog.Logger {
	if cfg == nil {
		cfg = DefaultConfig()
	}

	level, err := zerolog.ParseLevel(cfg.Level)
	if err != nil {
		level = zerolog.InfoLevel
	}

	output := zerolog.ConsoleWriter{
		Out:        cfg.Output,
		TimeFormat: cfg.TimeFormat,
		NoColor:    cfg.NoColor,
	}

	return zerolog.
		New(output).
		Level(level).
		With().
		Timestamp().
		Logger()
}

// NewWithLevel creates a new zerolog.Logger with the specified level
// and default settings for other options.
func NewWithLevel(level string) zerolog.Logger {
	cfg := DefaultConfig()
	cfg.Level = level
	return New(cfg)
}

// SetGlobal sets the global log.Logger to the provided logger.
// This is the only function that modifies global state, and should
// be called once at application startup.
func SetGlobal(logger zerolog.Logger) {
	log.Logger = logger
}
