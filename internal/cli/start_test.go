package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeProvider stands in for Docker. It records the IDs it was asked to stop.
type fakeProvider struct {
	deployments []provider.ListDeployment
	startErr    error
	listErr     error
	stopped     []string
}

func (f *fakeProvider) Name() string               { return "docker-compose" }
func (f *fakeProvider) Start(*tmpl.Template) error { return f.startErr }
func (f *fakeProvider) Stop(template *tmpl.Template) error {
	f.stopped = append(f.stopped, template.ID)
	return nil
}
func (f *fakeProvider) List() ([]provider.ListDeployment, error) {
	return f.deployments, f.listErr
}

// captureStdout returns what run writes to os.Stdout, logs included.
func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	require.NoError(t, err)

	stdout := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = stdout }()
	run()

	require.NoError(t, file.Close())
	out, err := os.ReadFile(file.Name())
	require.NoError(t, err)
	return string(out)
}

// TestStartWarnsWhenDeploymentIsNotListed checks that start never ends without
// an address or a hint: the provider leaves out a deployment it cannot read.
func TestStartWarnsWhenDeploymentIsNotListed(t *testing.T) {
	listed := provider.ListDeployment{TemplateID: "vt-a", Addresses: []string{"127.0.0.1:8080 -> 80/tcp (web)"}}
	start := func(deployments ...provider.ListDeployment) string {
		templates := map[string]tmpl.Template{"vt-a": {ID: "vt-a"}}
		providers := map[string]provider.Provider{"docker-compose": &fakeProvider{deployments: deployments}}
		root := New(app.NewApp(templates, nil, providers, app.DefaultConfig())).rootCmd
		root.SetArgs([]string{"start", "--id", "vt-a"})
		return captureStdout(t, func() { require.NoError(t, root.Execute()) })
	}

	assert.Contains(t, start(provider.ListDeployment{TemplateID: "vt-b"}), "run 'vt ps'")

	out := start(listed)
	assert.Contains(t, out, listed.Addresses[0])
	assert.NotContains(t, out, "run 'vt ps'")
}
