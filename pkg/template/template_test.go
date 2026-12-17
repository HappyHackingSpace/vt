package template

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetByID(t *testing.T) {
	templates := map[string]Template{
		"example-template-1": {
			ID: "example-template-1",
			Info: Info{
				Name:   "example-template-name",
				Author: "example-template-author",
				Tags:   []string{"test", "example"},
			},
		},
	}

	firstTemplate, err := GetByID(templates, "example-template-1")
	assert.NoError(t, err)
	assert.Equal(t, "example-template-1", firstTemplate.ID)

	noneExistTemplateID := "none-exist-template"
	noneExistingTemplate, err := GetByID(templates, noneExistTemplateID)
	assert.Nil(t, noneExistingTemplate)
	assert.EqualError(t, err, fmt.Sprintf("template %s not found", noneExistTemplateID))
}

// TestSeverityFields checks the fields that the search of "vt ui" reads, with a
// score that is a number and one that is text: the templates have both.
func TestSeverityFields(t *testing.T) {
	for _, score := range []string{"9.8", `"9.8"`} {
		dir := t.TempDir()
		assert.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(`id: vt-x
info:
  {name: A, author: a, type: CVE, targets: [t], tags: [t], cve: CVE-2025-1, difficulty: Easy,
   cvss: {score: `+score+`, severity: critical}}
providers: {docker-compose: {path: docker-compose.yaml}}
`), 0o600))
		loaded, err := loadTemplate(dir)
		assert.NoError(t, err)
		assert.Equal(t, dir, loaded.Dir)
		for _, field := range [][2]string{{"CVE", "CVE-2025-1"}, {"Difficulty", "Easy"}, {"Severity", "critical"}, {"CVSS Score", "9.8"}} {
			assert.Contains(t, loaded.Fields(), field)
		}
	}
}
