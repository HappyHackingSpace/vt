package logger

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	var out bytes.Buffer
	log := New(&Config{Level: "warn", Output: &out, NoColor: true})
	log.Info().Msg("hidden")
	log.Warn().Msg("shown")
	assert.NotContains(t, out.String(), "hidden")
	assert.Contains(t, out.String(), "WRN shown")

	assert.Equal(t, zerolog.InfoLevel, New(&Config{Level: "loud", Output: &out}).GetLevel(), "an unknown level")
	assert.Equal(t, zerolog.InfoLevel, New(nil).GetLevel())
	assert.Equal(t, zerolog.DebugLevel, NewWithLevel("debug").GetLevel())
}

// TestLogsGoToStderr protects "vt list > file": a log line must not end up there.
func TestLogsGoToStderr(t *testing.T) {
	assert.Same(t, os.Stderr, DefaultConfig().Output)
}

func TestIsTerminal(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "out"))
	require.NoError(t, err)
	assert.False(t, IsTerminal(file))
	require.NoError(t, file.Close())
	assert.False(t, IsTerminal(file), "a closed file")
}

// TestNullDeviceIsNoTerminal protects "vt list > /dev/null": the list must not
// open a screen that nobody sees and that waits for a key.
func TestNullDeviceIsNoTerminal(t *testing.T) {
	file, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	require.NoError(t, err)
	defer file.Close() //nolint:errcheck
	assert.False(t, IsTerminal(file))
}
