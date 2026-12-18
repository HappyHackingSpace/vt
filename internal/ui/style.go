// Package ui holds the colors and symbols of the vt output.
package ui

import (
	"io"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/happyhackingspace/vt/internal/logger"
)

// Style colors text for one output stream. The zero value adds no color, so
// text that goes to a file or a pipe stays plain.
type Style struct {
	enabled bool
}

// NewStyle returns the style for w: it uses color only when w is a terminal,
// NO_COLOR is not set and TERM is not "dumb".
func NewStyle(w io.Writer) Style {
	file, ok := w.(*os.File)
	return Style{enabled: ok && logger.IsTerminal(file) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"}
}

// AlwaysColor returns a style that uses color for every output, so that a test
// can check the colors without a terminal.
func AlwaysColor() Style { return Style{enabled: true} }

func (s Style) paint(text string, attributes ...color.Attribute) string {
	if !s.enabled || text == "" {
		return text
	}
	c := color.New(attributes...)
	// The package decides from stdout alone, and this style can be for stderr.
	c.EnableColor()
	return c.Sprint(text)
}

// Heading styles a section title, for example "Usage:".
func (s Style) Heading(text string) string { return s.paint(text, color.Bold) }

// Name styles the thing the line is about: a command, a step, an address.
func (s Style) Name(text string) string { return s.paint(text, color.FgCyan) }

// Faint styles detail that the reader can skip.
func (s Style) Faint(text string) string { return s.paint(text, color.Faint) }

// Good styles a success.
func (s Style) Good(text string) string { return s.paint(text, color.FgGreen) }

// Warn styles something that works but needs attention.
func (s Style) Warn(text string) string { return s.paint(text, color.FgYellow) }

// Bad styles a failure.
func (s Style) Bad(text string) string { return s.paint(text, color.FgRed) }

// Level styles how bad something is: the severity of a vulnerability or the
// health of a deployment, in lower case.
func (s Style) Level(level string) string {
	switch level {
	case "critical", "high", "unhealthy":
		return s.Bad(level)
	case "medium", "starting":
		return s.Warn(level)
	case "healthy":
		return s.Good(level)
	default:
		return s.Faint(level)
	}
}

// Status styles the status of a deployment. With color it adds a symbol, and
// without color it returns status unchanged, so that scripts read the same word.
func (s Style) Status(status string) string {
	if !s.enabled {
		return status
	}
	return s.StatusSymbol(status, " "+status)
}

// Address styles a published address such as "127.0.0.1:32768 -> 80/tcp (web)":
// the part to copy stands out.
func (s Style) Address(address string) string {
	host, rest, found := strings.Cut(address, " ")
	if !found {
		return s.Name(host)
	}
	return s.Name(host) + " " + s.Faint(rest)
}

// StatusSymbol returns the symbol of a deployment status followed by text.
func (s Style) StatusSymbol(status, text string) string {
	switch status {
	case "running":
		return s.Good("●" + text)
	case "degraded":
		return s.Warn("◐" + text)
	case "unknown":
		return s.Warn("?" + text)
	case "stopped": // no deployment, which is not a failure
		return s.Faint("○" + text)
	default:
		return s.Bad("○" + text)
	}
}
