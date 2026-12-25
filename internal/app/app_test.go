package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDefaultTemplatesPath checks that a new install uses the XDG data folder
// and that an install with ~/vt-templates keeps its templates.
func TestDefaultTemplatesPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home directory on Windows
	t.Setenv("XDG_DATA_HOME", "")
	assert.Equal(t, filepath.Join(home, ".local", "share", "vt", "templates"), DefaultConfig().TemplatesPath)

	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	assert.Equal(t, filepath.Join(data, "vt", "templates"), DefaultConfig().TemplatesPath)

	t.Setenv("XDG_DATA_HOME", "relative")
	assert.Equal(t, filepath.Join(home, ".local", "share", "vt", "templates"), DefaultConfig().TemplatesPath)

	t.Setenv("XDG_DATA_HOME", data)
	require.NoError(t, os.Mkdir(filepath.Join(home, "vt-templates"), 0o750))
	assert.Equal(t, filepath.Join(home, "vt-templates"), DefaultConfig().TemplatesPath)
}

// TestDefaultFlagKeyPath checks that the flag key lives in the XDG state folder.
func TestDefaultFlagKeyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home directory on Windows
	t.Setenv("XDG_STATE_HOME", "")
	assert.Equal(t, filepath.Join(home, ".local", "state", "vt", "flag-key"), DefaultConfig().FlagKeyPath)

	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	assert.Equal(t, filepath.Join(state, "vt", "flag-key"), DefaultConfig().FlagKeyPath)
}
