package template

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createTestTemplate writes a minimal valid template directory under basePath.
func createTestTemplate(t *testing.T, basePath, templateID string) {
	t.Helper()
	content := fmt.Sprintf(`id: %s
info:
  name: Test Template %s
  author: testauthor
  description: Test description
  type: Lab
  targets:
    - test
  tags:
    - test
providers:
  docker-compose:
    path: "docker-compose.yaml"
`, templateID, templateID)

	dir := filepath.Join(basePath, templateID)
	assert.NoError(t, os.MkdirAll(dir, 0750))
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(content), 0644))
}

func TestIsTemplateDirectory(t *testing.T) {
	tempDir := t.TempDir()

	nonTemplateDir := filepath.Join(tempDir, "not-a-template")
	assert.NoError(t, os.MkdirAll(nonTemplateDir, 0750))
	assert.False(t, isTemplateDirectory(nonTemplateDir))

	templateDir := filepath.Join(tempDir, "is-a-template")
	assert.NoError(t, os.MkdirAll(templateDir, 0750))
	assert.NoError(t, os.WriteFile(filepath.Join(templateDir, "index.yaml"), []byte("test"), 0644))
	assert.True(t, isTemplateDirectory(templateDir))

	assert.False(t, isTemplateDirectory(filepath.Join(tempDir, "nonexistent")))
}

func TestLoadTemplatesFromCategoryNestedStructure(t *testing.T) {
	tempDir := t.TempDir()

	createTestTemplate(t, tempDir, "vt-template-1")

	subdir := filepath.Join(tempDir, "subdir")
	assert.NoError(t, os.MkdirAll(subdir, 0750))
	createTestTemplate(t, subdir, "vt-template-2")

	nested := filepath.Join(subdir, "nested")
	assert.NoError(t, os.MkdirAll(nested, 0750))
	createTestTemplate(t, nested, "vt-template-3")

	templates, err := loadTemplatesFromCategory(tempDir, "test-category")
	assert.NoError(t, err)
	assert.Len(t, templates, 3)
	assert.Contains(t, templates, "vt-template-1")
	assert.Contains(t, templates, "vt-template-2")
	assert.Contains(t, templates, "vt-template-3")
}

func TestLoadTemplatesFromCategorySkipsHiddenDirs(t *testing.T) {
	tempDir := t.TempDir()

	createTestTemplate(t, tempDir, "vt-visible-template")

	hiddenDir := filepath.Join(tempDir, ".hidden")
	assert.NoError(t, os.MkdirAll(hiddenDir, 0750))
	createTestTemplate(t, hiddenDir, "vt-hidden-template")

	templates, err := loadTemplatesFromCategory(tempDir, "test-category")
	assert.NoError(t, err)
	assert.Len(t, templates, 1)
	assert.Contains(t, templates, "vt-visible-template")
	assert.NotContains(t, templates, "vt-hidden-template")
}

// TestLoadRepo_SkipsInvalidEntries checks that one bad template or playbook
// does not hide the valid ones.
func TestLoadRepo_SkipsInvalidEntries(t *testing.T) {
	repo := t.TempDir()
	labs := filepath.Join(repo, "labs")
	createTestTemplate(t, labs, "vt-good")

	createTestTemplate(t, labs, "vt-renamed")
	assert.NoError(t, os.Rename(filepath.Join(labs, "vt-renamed"), filepath.Join(labs, "vt-other")))
	broken := filepath.Join(labs, "vt-broken")
	assert.NoError(t, os.MkdirAll(broken, 0750))
	assert.NoError(t, os.WriteFile(filepath.Join(broken, "index.yaml"), []byte("id: ["), 0600))

	playbooks := filepath.Join(repo, playbooksDirName)
	createTestPlaybook(t, playbooks, "vt-pb-1", []string{"vt-good"})
	createTestPlaybook(t, playbooks, "not-a-playbook-id", []string{"vt-good"})

	templates, pbs, err := LoadRepo(t.Context(), repo)
	assert.NoError(t, err)
	assert.Len(t, templates, 1)
	assert.Contains(t, templates, "vt-good")
	assert.Len(t, pbs, 1)
	assert.Contains(t, pbs, "vt-pb-1")
}

// TestLoadRepo_SkipsDirectoryItCannotScan checks that one directory that is too
// deep or that vt cannot read does not hide the templates next to it. The
// warning names the directory, so that the user can find it.
func TestLoadRepo_SkipsDirectoryItCannotScan(t *testing.T) {
	// lock takes the read permission of dir away. Windows has no such mode, and
	// root reads every directory.
	lock := func(t *testing.T, dir string) {
		t.Helper()
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("this user can read every directory")
		}
		require.NoError(t, os.MkdirAll(dir, 0o750))
		require.NoError(t, os.Chmod(dir, 0))
		// The test must be able to remove its directory.
		t.Cleanup(func() { assert.NoError(t, os.Chmod(dir, 0o700)) }) // #nosec G302 -- a directory needs the x bit
	}

	// Each case breaks the repository and returns the name of the directory
	// that the scan must skip. In labs that directory sorts before vt-good, so
	// the scan meets it first.
	for name, breakRepo := range map[string]func(t *testing.T, repo string) string{
		"too deep": func(t *testing.T, repo string) string {
			path := filepath.Join(repo, "labs", "deep")
			for i := range maxScanDepth - 1 {
				path = filepath.Join(path, fmt.Sprintf("level%d", i))
			}
			// One level below the limit: the limit still holds.
			createTestTemplate(t, path, "vt-below-the-limit")
			return "vt-below-the-limit"
		},
		"unreadable directory": func(t *testing.T, repo string) string {
			lock(t, filepath.Join(repo, "labs", "locked"))
			return "locked"
		},
		"unreadable category": func(t *testing.T, repo string) string {
			lock(t, filepath.Join(repo, "cves"))
			return "cves"
		},
		"unreadable playbooks": func(t *testing.T, repo string) string {
			lock(t, filepath.Join(repo, playbooksDirName))
			return playbooksDirName
		},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			old := log.Logger
			t.Cleanup(func() { log.Logger = old })
			log.Logger = zerolog.New(&logs)

			repo := t.TempDir()
			labs := filepath.Join(repo, "labs")
			createTestTemplate(t, labs, "vt-good")
			require.NoError(t, os.WriteFile(filepath.Join(labs, "vt-good", "docker-compose.yaml"), nil, 0o600))
			skipped := breakRepo(t, repo)

			templates, _, err := LoadRepo(t.Context(), repo)
			assert.NoError(t, err)
			assert.Equal(t, []string{"vt-good"}, slices.Sorted(maps.Keys(templates)))
			assert.Contains(t, logs.String(), "skipping directory")
			assert.Contains(t, logs.String(), skipped)

			_, _, err = GetDockerComposePath("vt-good", repo)
			assert.NoError(t, err, "start must find the template that the list shows")
		})
	}
}

// TestLoadRepo_DuplicateIDKeepsFirst checks that a duplicate ID resolves to the
// same directory for inspect (LoadRepo) and for start (GetDockerComposePath).
func TestLoadRepo_DuplicateIDKeepsFirst(t *testing.T) {
	for name, dirs := range map[string][2]string{
		"same category":    {"labs/a", "labs"},
		"other categories": {"cves", "labs"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			for _, dir := range dirs {
				path := filepath.Join(repo, dir)
				createTestTemplate(t, path, "vt-dup")
				index := filepath.Join(path, "vt-dup", "index.yaml")
				content, err := os.ReadFile(index) // #nosec G304 -- test file
				assert.NoError(t, err)
				content = []byte(strings.Replace(string(content), "Test description", dir, 1))
				assert.NoError(t, os.WriteFile(index, content, 0600)) // #nosec G703 -- test file
				assert.NoError(t, os.WriteFile(filepath.Join(path, "vt-dup", "docker-compose.yaml"), nil, 0600))
			}

			templates, _, err := LoadRepo(t.Context(), repo)
			assert.NoError(t, err)
			assert.Equal(t, dirs[0], templates["vt-dup"].Info.Description)

			_, workingDir, err := GetDockerComposePath("vt-dup", repo)
			assert.NoError(t, err)
			assert.Equal(t, filepath.Join(repo, dirs[0], "vt-dup"), workingDir)

			_, workingDir, err = templates["vt-dup"].DockerComposePath()
			assert.NoError(t, err)
			assert.Equal(t, filepath.Join(repo, dirs[0], "vt-dup"), workingDir)
		})
	}
}

// TestSymlinkDoesNotHideSiblings checks that a symlink is skipped alone: the
// templates that follow it in the same directory stay visible.
func TestSymlinkDoesNotHideSiblings(t *testing.T) {
	repo := t.TempDir()
	group := filepath.Join(repo, "labs", "group")
	createTestTemplate(t, group, "vt-z")
	assert.NoError(t, os.WriteFile(filepath.Join(group, "vt-z", "docker-compose.yaml"), nil, 0600))
	symlink(t, os.DevNull, filepath.Join(group, "a-link"))

	templates, _, err := LoadRepo(t.Context(), repo)
	assert.NoError(t, err)
	assert.Contains(t, templates, "vt-z")

	_, _, err = GetDockerComposePath("vt-z", repo)
	assert.NoError(t, err)
}

func TestLoadRepo_TemplatesOnly(t *testing.T) {
	tempDir := t.TempDir()

	category1 := filepath.Join(tempDir, "category1")
	assert.NoError(t, os.MkdirAll(category1, 0750))
	createTestTemplate(t, category1, "vt-template-a")

	category2 := filepath.Join(tempDir, "category2")
	assert.NoError(t, os.MkdirAll(category2, 0750))
	createTestTemplate(t, category2, "vt-template-b")

	subgroup := filepath.Join(category2, "subgroup")
	assert.NoError(t, os.MkdirAll(subgroup, 0750))
	createTestTemplate(t, subgroup, "vt-template-c")

	templates, playbooks, err := LoadRepo(t.Context(), tempDir)
	assert.NoError(t, err)
	assert.Len(t, templates, 3)
	assert.Contains(t, templates, "vt-template-a")
	assert.Contains(t, templates, "vt-template-b")
	assert.Contains(t, templates, "vt-template-c")
	assert.Empty(t, playbooks)
}

func TestLoadRepo_WithPlaybooks(t *testing.T) {
	tempDir := t.TempDir()

	category := filepath.Join(tempDir, "category1")
	assert.NoError(t, os.MkdirAll(category, 0750))
	createTestTemplate(t, category, "vt-template-a")
	createTestTemplate(t, category, "vt-template-b")

	pbDir := filepath.Join(tempDir, playbooksDirName)
	createTestPlaybook(t, pbDir, "vt-pb-001", []string{"vt-template-a", "vt-template-b"})

	templates, playbooks, err := LoadRepo(t.Context(), tempDir)
	assert.NoError(t, err)
	assert.Len(t, templates, 2)
	assert.Len(t, playbooks, 1)
	assert.Contains(t, playbooks, "vt-pb-001")
}

// TestLoadRepo_Empty checks that a directory without content is an error that
// names the way out, and not an empty list.
func TestLoadRepo_Empty(t *testing.T) {
	_, _, err := LoadRepo(t.Context(), t.TempDir())
	assert.ErrorContains(t, err, "vt template update")
}

// TestLoadRepo_WarnsAboutPlaybookWithMissingTemplate checks that the warning
// names only the missing template, and that the playbook stays usable.
func TestLoadRepo_WarnsAboutPlaybookWithMissingTemplate(t *testing.T) {
	var logs bytes.Buffer
	old := log.Logger
	t.Cleanup(func() { log.Logger = old })
	log.Logger = zerolog.New(&logs)

	repo := t.TempDir()
	createTestTemplate(t, filepath.Join(repo, "labs"), "vt-here")
	createTestPlaybook(t, filepath.Join(repo, playbooksDirName), "vt-pb-1", []string{"vt-here", "vt-gone"})

	_, playbooks, err := LoadRepo(t.Context(), repo)
	assert.NoError(t, err)
	assert.Contains(t, playbooks, "vt-pb-1")
	assert.Contains(t, logs.String(), "vt-pb-1")
	assert.Contains(t, logs.String(), "vt-gone")
	assert.NotContains(t, logs.String(), "vt-here")
}

func TestLoadRepo_SkipsHiddenDirs(t *testing.T) {
	tempDir := t.TempDir()

	visible := filepath.Join(tempDir, "visible")
	assert.NoError(t, os.MkdirAll(visible, 0750))
	createTestTemplate(t, visible, "vt-visible-template")

	hidden := filepath.Join(tempDir, ".hidden")
	assert.NoError(t, os.MkdirAll(hidden, 0750))
	createTestTemplate(t, hidden, "vt-hidden-template")

	templates, _, err := LoadRepo(t.Context(), tempDir)
	assert.NoError(t, err)
	assert.Len(t, templates, 1)
	assert.Contains(t, templates, "vt-visible-template")
	assert.NotContains(t, templates, "vt-hidden-template")
}

// TestTemplateIDIsProjectName checks the rule that keeps two labs apart: an ID
// is used unchanged as the Compose project name, so it has the vt- prefix and
// only the characters that Compose accepts.
func TestTemplateIDIsProjectName(t *testing.T) {
	for id, valid := range map[string]bool{
		"vt-2025-29927": true, "vt-a_b": true, "vt-0": true,
		"foo": false, "vt-": false, "vt--a": false, "vt-A": false, "vt-a.b": false, "vt-a/b": false, "VT-a": false,
	} {
		assert.Equal(t, valid, templateIDRegex.MatchString(id), id)
	}
}

// TestLoadRepo_RejectsUntrustedContent checks what a template repository must
// not do: send control characters to the terminal, where they can hide or fake
// output, or point vt at a file outside the template directory.
func TestLoadRepo_RejectsUntrustedContent(t *testing.T) {
	repo := t.TempDir()
	labs := filepath.Join(repo, "labs")
	outside := filepath.Join(t.TempDir(), "outside")
	createTestTemplate(t, labs, "vt-good")
	createTestTemplate(t, outside, "vt-index-link")
	createTestTemplate(t, labs, "vt-compose-link")
	createTestTemplate(t, labs, "vt-escape")
	createTestPlaybook(t, filepath.Join(repo, playbooksDirName), "vt-pb-1", []string{`"vt-good\e[2J"`})

	assert.NoError(t, os.WriteFile(filepath.Join(labs, "vt-escape", "index.yaml"), []byte(`id: vt-escape
info: {name: A, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
post-install: ["\e[2Jfake"]
`), 0600))
	assert.NoError(t, os.Mkdir(filepath.Join(labs, "vt-empty"), 0750))
	assert.NoError(t, os.WriteFile(filepath.Join(labs, "vt-empty", "index.yaml"), nil, 0600))

	assert.NoError(t, os.Mkdir(filepath.Join(labs, "vt-index-link"), 0750))
	symlink(t, filepath.Join(outside, "vt-index-link", "index.yaml"), filepath.Join(labs, "vt-index-link", "index.yaml"))

	templates, playbooks, err := LoadRepo(t.Context(), repo)
	assert.NoError(t, err)
	assert.Equal(t, []string{"vt-compose-link", "vt-good"}, slices.Sorted(maps.Keys(templates)))
	assert.Empty(t, playbooks)

	compose := filepath.Join(outside, "docker-compose.yaml")
	assert.NoError(t, os.WriteFile(compose, nil, 0600))
	symlink(t, compose, filepath.Join(labs, "vt-compose-link", "docker-compose.yaml"))
	_, _, err = GetDockerComposePath("vt-compose-link", repo)
	assert.ErrorContains(t, err, "invalid docker-compose path")
	_, _, err = templates["vt-compose-link"].DockerComposePath()
	assert.ErrorContains(t, err, "invalid docker-compose path")
}

// symlink makes a symbolic link, or skips the test where this user cannot make
// one: Windows allows it only to an administrator or in developer mode.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("cannot make a symbolic link: %v", err)
	}
	require.NoError(t, err)
}
