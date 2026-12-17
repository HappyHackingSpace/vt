package template

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validTemplate() Template {
	return Template{
		ID:        "vt-a",
		Info:      Info{Name: "A", Author: "a", Type: "Lab", Targets: []string{"t"}, Tags: []string{"t"}},
		Providers: map[string]ProviderConfig{DockerComposeProvider: {Path: "docker-compose.yaml"}},
	}
}

// TestValidateRejects breaks one field of a valid template at a time. The
// provider path is a security rule: a template must not name a file outside of
// its own directory.
func TestValidateRejects(t *testing.T) {
	require.NoError(t, validTemplate().Validate())

	path := func(path string) func(*Template) {
		return func(t *Template) { t.Providers[DockerComposeProvider] = ProviderConfig{Path: path} }
	}
	absolute, err := filepath.Abs("docker-compose.yaml")
	require.NoError(t, err)
	for want, change := range map[string]func(*Template){
		"id can not be empty":                  func(t *Template) { t.ID = "" },
		"id must start with vt-":               func(t *Template) { t.ID = "vt-a/../b" },
		"no providers":                         func(t *Template) { t.Providers = nil },
		"name can not be empty":                func(t *Template) { t.Info.Name = "" },
		"author can not be empty":              func(t *Template) { t.Info.Author = "" },
		"targets can not be empty":             func(t *Template) { t.Info.Targets = nil },
		"type can not be empty":                func(t *Template) { t.Info.Type = "" },
		"tags can not be empty":                func(t *Template) { t.Info.Tags = nil },
		"path is empty":                        path(""),
		"absolute paths are not allowed":       path(absolute),
		"invalid '..' segments":                path("../other/docker-compose.yaml"),
		"must have one of the allowed extensi": path("run.sh"),
	} {
		template := validTemplate()
		change(&template)
		assert.ErrorContains(t, template.Validate(), want)
	}
}

func TestDockerComposePathErrors(t *testing.T) {
	_, _, err := Template{ID: "vt-a"}.DockerComposePath()
	assert.ErrorContains(t, err, "missing docker-compose provider")

	repo := t.TempDir()
	createTestTemplate(t, filepath.Join(repo, "labs"), "vt-a")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "README.md"), nil, 0o600))
	_, _, err = GetDockerComposePath("vt-b", repo)
	assert.ErrorContains(t, err, `"vt-b" not found`)
	_, _, err = GetDockerComposePath("vt-a", filepath.Join(repo, "missing"))
	assert.ErrorContains(t, err, "failed to read templates directory")
}

func TestFormatPoc(t *testing.T) {
	assert.Empty(t, formatPoc(nil))
	assert.Equal(t, "exploit: a, b\nnuclei: x.yaml\nsteps: {1=open, 2=send}", formatPoc(map[string]any{
		"nuclei":  "x.yaml",
		"exploit": []any{"a", "b"},
		"steps":   map[string]any{"2": "send", "1": "open"},
	}))
}

func TestString(t *testing.T) {
	assert.Contains(t, validTemplate().String(), "vt-a")
	assert.Contains(t, Playbook{ID: "vt-pb-1", Templates: []string{"vt-a"}}.String(), "vt-pb-1")
}
