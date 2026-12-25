package flag

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var format = regexp.MustCompile(`^FLAG\{[0-9a-f]{32}\}$`)

func TestValue(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "vt", "flag-key"))

	first, err := store.Value("vt-xbow-022")
	require.NoError(t, err)
	assert.Regexp(t, format, first)

	again, err := store.Value("vt-xbow-022")
	require.NoError(t, err)
	assert.Equal(t, first, again, "one key and one ID give one flag")

	other, err := store.Value("vt-xbow-023")
	require.NoError(t, err)
	assert.NotEqual(t, first, other, "another ID gives another flag")

	otherKey, err := NewStore(filepath.Join(t.TempDir(), "flag-key")).Value("vt-xbow-022")
	require.NoError(t, err)
	assert.NotEqual(t, first, otherKey, "another key gives another flag")
}

func TestKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vt", "flag-key")
	store := NewStore(path)
	first, err := store.Value("vt-lab")
	require.NoError(t, err)

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, int64(keySize), info.Size())
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}

	key, err := os.ReadFile(path) // #nosec G304 -- test file
	require.NoError(t, err)
	again, err := NewStore(path).Value("vt-lab")
	require.NoError(t, err)
	assert.Equal(t, first, again, "a second store reads the same key")
	after, err := os.ReadFile(path) // #nosec G304 -- test file
	require.NoError(t, err)
	assert.Equal(t, key, after, "the key is not made again")
}

func TestDamagedKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flag-key")
	require.NoError(t, os.WriteFile(path, []byte("short"), 0o600))
	_, err := NewStore(path).Value("vt-lab")
	assert.ErrorContains(t, err, path)
}

func TestNoPath(t *testing.T) {
	_, err := NewStore("").Value("vt-lab")
	assert.Error(t, err)
}

func TestCheck(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "flag-key"))
	value, err := store.Value("vt-lab")
	require.NoError(t, err)

	for submitted, want := range map[string]bool{
		value:                                    true,
		value + "\n":                             true,
		"FLAG{00000000000000000000000000000000}": false,
		"":                                       false,
	} {
		got, err := store.Check("vt-lab", submitted)
		require.NoError(t, err)
		assert.Equal(t, want, got, "%q", submitted)
	}

	wrongLab, err := store.Check("vt-other", value)
	require.NoError(t, err)
	assert.False(t, wrongLab, "the flag of one lab is wrong for another")
}

// TestFirstUseByManyCommands checks that commands which start labs at once all
// end up with the same whole key.
func TestFirstUseByManyCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vt", "flag-key")
	values := make([]string, 16)
	errs := make([]error, len(values))
	var wg sync.WaitGroup
	for i := range values {
		wg.Go(func() { values[i], errs[i] = NewStore(path).Value("vt-lab") })
	}
	wg.Wait()
	for i := range values {
		require.NoError(t, errs[i])
		assert.Equal(t, values[0], values[i])
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary key file is left behind")
}
