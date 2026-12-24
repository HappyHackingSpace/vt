package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeProvider stands in for Docker. It records the IDs it was asked to
// start and stop.
type fakeProvider struct {
	deployments []provider.ListDeployment
	startErr    error
	listErr     error
	stopErr     error
	stopped     []string
	started     []string
	onStart     func()
}

func (f *fakeProvider) Name() string { return "docker-compose" }
func (f *fakeProvider) Start(_ context.Context, template *tmpl.Template) error {
	f.started = append(f.started, template.ID)
	if f.onStart != nil {
		f.onStart()
	}
	return f.startErr
}
func (f *fakeProvider) Stop(_ context.Context, template *tmpl.Template) error {
	f.stopped = append(f.stopped, template.ID)
	return f.stopErr
}
func (f *fakeProvider) List(context.Context) ([]provider.ListDeployment, error) {
	return f.deployments, f.listErr
}

// newRoot returns the command tree on top of fake and a templates repository
// that holds one template, vt-a, and one playbook, vt-pb-1, which lists vt-a
// and the unknown template vt-missing.
func newRoot(t *testing.T, fake *fakeProvider) *cobra.Command {
	t.Helper()
	return newCLI(t, fake).rootCmd
}

// newCLI is newRoot for a test that calls a method of CLI.
func newCLI(t *testing.T, fake *fakeProvider) *CLI {
	t.Helper()
	repo := t.TempDir()
	for name, content := range map[string]string{
		"labs/vt-a/index.yaml": `id: vt-a
info: {name: A, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`,
		"playbooks/vt-pb-1.yaml": `id: vt-pb-1
info: {name: P}
templates: [vt-a, vt-missing]
`,
	} {
		path := filepath.Join(repo, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	return newCLIAt(repo, fake)
}

func newRootAt(templatesPath string, fake *fakeProvider) *cobra.Command {
	return newCLIAt(templatesPath, fake).rootCmd
}

func newCLIAt(templatesPath string, fake *fakeProvider) *CLI {
	providers := map[string]provider.Provider{fake.Name(): fake}
	c := New(app.NewApp(providers, &app.Config{TemplatesPath: templatesPath}))
	c.rootCmd.SetOut(io.Discard)
	c.rootCmd.SetErr(io.Discard)
	return c
}

// captureStdout returns what run writes to os.Stdout.
func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	return capture(t, &os.Stdout, run)
}

// capture returns what run writes to stream, which is os.Stdout or os.Stderr.
func capture(t *testing.T, stream **os.File, run func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stream"))
	require.NoError(t, err)

	original := *stream
	*stream = file
	defer func() { *stream = original }()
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
	start := func(deployment provider.ListDeployment) (stdout, logs string) {
		root := newRoot(t, &fakeProvider{deployments: []provider.ListDeployment{deployment}})
		root.SetArgs([]string{"start", "--id", "vt-a"})
		logs = capture(t, &os.Stderr, func() {
			stdout = captureStdout(t, func() { require.NoError(t, root.Execute()) })
		})
		return stdout, logs
	}

	_, logs := start(provider.ListDeployment{TemplateID: "vt-b"})
	assert.Contains(t, logs, "run 'vt ps'")

	out, logs := start(listed)
	assert.Contains(t, out, listed.Addresses[0])
	assert.NotContains(t, logs, "run 'vt ps'")
}

// TestStartSummary checks what start prints for a lab that runs: the address,
// the notes of the template and the command that stops it, with no table border.
func TestStartSummary(t *testing.T) {
	addresses := []string{"127.0.0.1:8080 -> 80/tcp (web)", "127.0.0.1:8443 -> 443/tcp (web)"}
	lab := tmpl.Template{ID: "vt-a", PostInstall: []string{"Log in as admin"}}
	out := started(ui.Style{}, 0, "docker-compose", addresses, lab)

	assert.Contains(t, out, "✓ vt-a is running")
	assert.Contains(t, out, "  Address   127.0.0.1:8080 -> 80/tcp (web)\n            127.0.0.1:8443 -> 443/tcp (web)\n")
	assert.Contains(t, out, "  Notes     Log in as admin\n")
	assert.Contains(t, out, "  Stop      vt stop --id vt-a\n")
	assert.NotContains(t, out, "|")
	assert.Equal(t, "127.0.0.1:8080 -> 80/tcp (web)", addresses[0], "the caller keeps its addresses")

	assert.NotContains(t, out, "exploitation steps")

	lab = tmpl.Template{ID: "vt-a", Vulnerabilities: tmpl.Vulnerabilities{{Name: "XSS", Chain: []string{"Open /"}}}}
	out = started(ui.Style{}, 0, "docker-compose", nil, lab)
	assert.Contains(t, out, "the template publishes no port")
	assert.NotContains(t, out, "Notes")
	assert.True(t, strings.HasSuffix(out, "vt-a\n\n  See the exploitation steps: vt inspect vt-a\n\n"), "%q", out)
}

// TestListIsLineOriented checks that list prints one template on a line with
// no border, and keeps the count out of stdout.
func TestListIsLineOriented(t *testing.T) {
	root := newRoot(t, &fakeProvider{})
	root.SetArgs([]string{"list"})
	var out string
	count := capture(t, &os.Stderr, func() {
		out = captureStdout(t, func() { require.NoError(t, root.Execute()) })
	})

	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.Len(t, lines, 2, out)
	assert.Equal(t, []string{"ID", "NAME", "TYPE", "TAGS"}, strings.Fields(lines[0]))
	assert.Equal(t, []string{"vt-a", "A", "Lab", "t"}, strings.Fields(lines[1]))
	assert.Contains(t, count, "1 templates")
}
