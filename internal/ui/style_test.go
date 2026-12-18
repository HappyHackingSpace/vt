package ui

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStyleWithoutTerminalIsPlain(t *testing.T) {
	// A buffer is not a terminal: a pipe or a file must get no escape codes.
	s := NewStyle(&bytes.Buffer{})
	for _, text := range []string{s.Heading("Usage:"), s.Name("start"), s.Good("ok"), s.Bad("no"), s.Status("running")} {
		assert.NotContains(t, text, "\x1b")
	}
	assert.Equal(t, "running", s.Status("running"), "scripts read the status word")
}

func TestStyleWithColor(t *testing.T) {
	s := Style{enabled: true}
	assert.Contains(t, s.Status("running"), "\x1b[32m● running")
	assert.Contains(t, s.Status("degraded"), "◐ degraded")
	assert.Equal(t, s.Bad("○ exited"), s.Status("exited"))
	assert.Equal(t, s.Faint("○ stopped"), s.Status("stopped"), "a lab that never started is not a failure")
	assert.Equal(t, s.Warn("? unknown"), s.Status("unknown"))
	assert.Equal(t, s.Name("127.0.0.1:80")+" "+s.Faint("-> 80/tcp (web)"), s.Address("127.0.0.1:80 -> 80/tcp (web)"))
	assert.Equal(t, s.Name("127.0.0.1:80"), s.Address("127.0.0.1:80"))
	assert.Equal(t, "127.0.0.1:80 -> 80/tcp", Style{}.Address("127.0.0.1:80 -> 80/tcp"))
	assert.Contains(t, s.Heading("Usage:"), "\x1b[1mUsage:")
	assert.Empty(t, s.Faint(""))
}

// TestLevel checks that a severe vulnerability stands out, and that a style
// without color changes nothing.
func TestLevel(t *testing.T) {
	color := Style{enabled: true}
	assert.Equal(t, color.Bad("critical"), color.Level("critical"))
	assert.Equal(t, color.Bad("high"), color.Level("high"))
	assert.Equal(t, color.Warn("medium"), color.Level("medium"))
	assert.Equal(t, color.Faint("low"), color.Level("low"))
	assert.Equal(t, color.Bad("unhealthy"), color.Level("unhealthy"))
	assert.Equal(t, color.Good("healthy"), color.Level("healthy"))
	assert.Empty(t, color.Level(""))
	assert.Equal(t, "high", Style{}.Level("high"))
}
