package template

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadTemplate(t *testing.T) {
	// create dummy content
	templateContent := `
id: vt-example-template

info:
  name: Vulnerable Target
  author: hhsteam
  description: |
    Vulnerable Target
  references:
    - http://www.vulnerabletarget.com
  type: Lab
  targets:
    - php
    - mysql
  tags:
    - owasp
    - web
    - vulnerabilities
  metadata:

providers:
  docker-compose:
    path: "docker-compose.yaml"
`
	// create temp dir
	tempDir := filepath.Join(t.TempDir(), "vt-example-template")

	err := os.Mkdir(tempDir, 0750)
	assert.NoError(t, err)

	err = os.WriteFile(filepath.Join(tempDir, "index.yaml"), []byte(templateContent), 0644)
	assert.NoError(t, err)

	tpl, err := loadTemplate(tempDir)
	assert.NoError(t, err)
	assert.Equal(t, "vt-example-template", tpl.ID)
	assert.Equal(t, "Vulnerable Target", tpl.Info.Name)
	assert.Equal(t, "hhsteam", tpl.Info.Author)
	assert.Equal(t, 1, len(tpl.Info.References))
	assert.Equal(t, 3, len(tpl.Info.Tags))
	assert.Contains(t, tpl.Providers, "docker-compose")

	// case of none exist path
	_, err = loadTemplate("/non/existent/path")
	assert.Error(t, err)

}

// TestUnknownFieldsAreLoggedForAuthors checks that a field vt does not know, for
// example a typo, shows up with "-v debug" only and does not drop the template.
func TestUnknownFieldsAreLoggedForAuthors(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(`id: vt-a
info: {name: A, author: a, type: Lab, targets: [t], tags: [t]}
remedation: [typo]
providers: {docker-compose: {path: docker-compose.yaml, port: 80}}
`), 0o600))

	var logs bytes.Buffer
	old := log.Logger
	t.Cleanup(func() { log.Logger = old })
	for level, logged := range map[zerolog.Level]bool{zerolog.DebugLevel: true, zerolog.InfoLevel: false} {
		logs.Reset()
		log.Logger = zerolog.New(&logs).Level(level)
		tmpl, err := loadTemplate(dir)
		require.NoError(t, err)
		assert.Equal(t, "vt-a", tmpl.ID)
		for _, field := range []string{"index.yaml", "line 3: field remedation", "line 4: field port"} {
			assert.Equal(t, logged, strings.Contains(logs.String(), field), "%s: %s", level, field)
		}
	}
}
