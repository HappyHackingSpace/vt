package cli

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/internal/flag"
	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSubmit checks the answers of "vt submit": correct, wrong, and an error
// for a lab that hides no flag.
func TestSubmit(t *testing.T) {
	repo := t.TempDir()
	for name, content := range map[string]string{
		"labs/vt-ctf/index.yaml": `id: vt-ctf
info: {name: C, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
flag: {location: /flag}
`,
		"labs/vt-plain/index.yaml": `id: vt-plain
info: {name: P, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`,
	} {
		path := filepath.Join(repo, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	keyPath := filepath.Join(t.TempDir(), "flag-key")
	value, err := flag.NewStore(keyPath).Value("vt-ctf")
	require.NoError(t, err)

	submit := func(args ...string) (string, error) {
		fake := &fakeProvider{}
		c := New(app.NewApp(map[string]provider.Provider{fake.Name(): fake},
			&app.Config{TemplatesPath: repo, FlagKeyPath: keyPath}))
		c.rootCmd.SetOut(io.Discard)
		c.rootCmd.SetErr(io.Discard)
		c.rootCmd.SetArgs(append([]string{"submit"}, args...))
		var err error
		out := captureStdout(t, func() { err = c.rootCmd.Execute() })
		return out, err
	}

	out, err := submit("vt-ctf", "--value", value)
	require.NoError(t, err)
	assert.Equal(t, "correct\n", out)

	out, err = submit("--id", "vt-ctf", "--value", "FLAG{00000000000000000000000000000000}")
	assert.EqualError(t, err, "wrong")
	assert.Empty(t, out)

	_, err = submit("vt-plain", "--value", value)
	assert.ErrorContains(t, err, "vt-plain has no flag")

	_, err = submit("vt-ctf")
	assert.ErrorContains(t, err, "value", "the flag is required")

	_, err = submit("--value", value)
	assert.ErrorContains(t, err, "ID")
}

// TestInspectShowsTheGoal checks that a lab that hides a flag says so.
func TestInspectShowsTheGoal(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, "labs", "vt-ctf", "index.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(`id: vt-ctf
info: {name: C, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
flag: {location: /flag}
`), 0o600))
	root := newRootAt(repo, &fakeProvider{})
	root.SetArgs([]string{"inspect", "--id", "vt-ctf"})
	var err error
	out := captureStdout(t, func() { err = root.Execute() })
	require.NoError(t, err)
	assert.Contains(t, out, "capture the flag (/flag)")
}
