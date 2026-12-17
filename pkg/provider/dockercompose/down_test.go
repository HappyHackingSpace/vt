package dockercompose

import (
	"testing"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
)

// TestDockerIsDown checks that every call returns an error when Docker does not
// answer: an empty list would say that no lab runs.
func TestDockerIsDown(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	t.Setenv("DOCKER_CONTEXT", "")
	d, lab := NewDockerCompose(t.TempDir()), &tmpl.Template{ID: "vt-a"}

	_, err := d.List(t.Context())
	assert.Error(t, err, "list")
	_, err = d.Logs(t.Context(), "vt-a", 10)
	assert.Error(t, err, "logs")
	assert.Error(t, d.Start(t.Context(), lab), "start")
	assert.Error(t, d.Stop(t.Context(), lab), "stop")
}
