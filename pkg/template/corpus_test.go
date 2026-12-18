package template

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// corpusEnv names the directory of a vt-templates checkout. The tests of the
// real templates run only when it is set, so that CI needs no second repository.
const corpusEnv = "VT_TEMPLATES_DIR"

// corpusFiles returns each index.yaml of the checkout that corpusEnv names,
// or skips the test.
func corpusFiles(t *testing.T) (repo string, files []string) {
	t.Helper()
	repo = os.Getenv(corpusEnv)
	if repo == "" {
		t.Skipf("set %s to a vt-templates checkout to run this test", corpusEnv)
	}
	//nolint:gosec // the developer names the directory
	require.NoError(t, filepath.WalkDir(repo, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == playbooksDirName) {
			return filepath.SkipDir
		}
		if d.Name() == "index.yaml" {
			files = append(files, path)
		}
		return nil
	}))
	require.NotEmpty(t, files, "no index.yaml in %s", repo)
	return repo, files
}

// TestCorpusLoads loads the real templates: LoadRepo keeps one template for
// each index.yaml, with the directory name as its ID, and finds the Compose
// file of each one.
func TestCorpusLoads(t *testing.T) {
	repo, files := corpusFiles(t)

	templates, _, err := LoadRepo(t.Context(), repo)
	require.NoError(t, err)

	for _, file := range files {
		id := filepath.Base(filepath.Dir(file))
		loaded, ok := templates[id]
		if !assert.True(t, ok, "%s is not loaded", file) {
			continue
		}
		assert.Equal(t, filepath.Dir(file), loaded.Dir, id)
		_, _, err := loaded.DockerComposePath()
		assert.NoError(t, err, id)
	}
	assert.Len(t, templates, len(files))
	t.Logf("%d of %d templates load", len(templates), len(files))
}
