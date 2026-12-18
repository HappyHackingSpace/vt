package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// run executes vt with args on top of fake and returns its stdout.
func run(t *testing.T, fake *fakeProvider, args string) (string, error) {
	t.Helper()
	root := newRoot(t, fake)
	root.SetArgs(strings.Fields(args))
	var err error
	out := captureStdout(t, func() { err = root.Execute() })
	return out, err
}

func TestInspect(t *testing.T) {
	out, err := run(t, &fakeProvider{}, "inspect --id vt-a")
	require.NoError(t, err)
	assert.Contains(t, out, "docker-compose")

	out, err = run(t, &fakeProvider{}, "inspect --id vt-pb-1")
	require.NoError(t, err)
	assert.Contains(t, out, "vt-missing", "the templates of the playbook")

	out, err = run(t, &fakeProvider{}, "inspect --id vt-b")
	assert.ErrorContains(t, err, "'vt-b' not found")
	assert.Empty(t, out)
}

// TestPlaybookRunAndStop covers a playbook whose templates all exist.
func TestPlaybookRunAndStop(t *testing.T) {
	fake := &fakeProvider{deployments: []provider.ListDeployment{{TemplateID: "vt-a", Status: "running"}}}
	c := newCLI(t, fake)
	require.NoError(t, os.WriteFile(filepath.Join(c.app.Config.TemplatesPath, "playbooks", "vt-pb-2.yaml"),
		[]byte("id: vt-pb-2\ninfo: {name: Q}\ntemplates: [vt-a]\n"), 0o600))

	for _, command := range []string{"run", "stop"} {
		c.rootCmd.SetArgs([]string{"playbook", command, "--id", "vt-pb-2"})
		captureStdout(t, func() { require.NoError(t, c.rootCmd.Execute(), command) })
	}
	assert.Equal(t, []string{"vt-a"}, fake.started)
	assert.Equal(t, []string{"vt-a"}, fake.stopped)

	for _, command := range []string{"run", "stop"} {
		_, err := run(t, &fakeProvider{}, "playbook "+command+" --id vt-pb-9")
		assert.ErrorContains(t, err, "vt-pb-9", command)
	}
}

func TestUnknownProvider(t *testing.T) {
	for _, command := range []string{
		"start --id vt-a", "stop --id vt-a", "logs --id vt-a", "playbook run --id vt-pb-1", "playbook stop --id vt-pb-1",
	} {
		fake := &fakeProvider{}
		_, err := run(t, fake, command+" --provider podman")
		assert.ErrorContains(t, err, "provider podman not found", command)
		assert.Empty(t, append(fake.started, fake.stopped...), command)
	}
}

// TestUnreadableTemplates checks that no command reads a broken templates
// directory as an empty one.
func TestUnreadableTemplates(t *testing.T) {
	file := filepath.Join(t.TempDir(), "templates")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	for _, args := range []string{
		"list", "template --list", "template --update", "inspect --id vt-a", "start --id vt-a", "start --tags t", "stop --tags t",
		"playbook list", "playbook run --id vt-pb-1", "playbook stop --id vt-pb-1",
	} {
		root := newRootAt(file, &fakeProvider{})
		root.SetArgs(strings.Fields(args))
		captureStdout(t, func() { assert.Error(t, root.Execute(), args) })
	}
}

// TestDockerIsDown checks the commands that first ask which labs run.
func TestDockerIsDown(t *testing.T) {
	down := errors.New("daemon is down")
	for _, args := range []string{"start --tags t", "stop --tags t", "ps", "ps --plain"} {
		fake := &fakeProvider{listErr: down}
		_, err := run(t, fake, args)
		assert.ErrorIs(t, err, down, args)
		assert.Empty(t, append(fake.started, fake.stopped...), args)
	}

	// The lab runs, and only its address is unknown.
	_, err := run(t, &fakeProvider{listErr: down}, "start --id vt-a")
	assert.NoError(t, err)
}

// TestTemplateUpdate checks that an update brings a new lab into the list.
func TestTemplateUpdate(t *testing.T) {
	upstream := newCLI(t, &fakeProvider{}).app.Config.TemplatesPath
	repo, err := git.PlainInit(upstream, false)
	require.NoError(t, err)
	commit := func() {
		worktree, err := repo.Worktree()
		require.NoError(t, err)
		require.NoError(t, worktree.AddGlob("."))
		_, err = worktree.Commit("c", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()}})
		require.NoError(t, err)
	}
	commit()
	clones := map[string]string{"--update": filepath.Join(t.TempDir(), "flag"), "update": filepath.Join(t.TempDir(), "subcommand")}
	for _, clone := range clones {
		_, err = git.PlainClone(clone, false, &git.CloneOptions{URL: upstream, Depth: 1})
		require.NoError(t, err)
	}

	lab := filepath.Join(upstream, "labs", "vt-new")
	require.NoError(t, os.MkdirAll(lab, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(lab, "index.yaml"), []byte(`id: vt-new
info: {name: N, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`), 0o600))
	commit()

	for update, clone := range clones {
		c := newCLIAt(clone, &fakeProvider{})
		c.rootCmd.SetArgs([]string{"template", update})
		require.NoError(t, c.rootCmd.Execute())
		// The full-screen view shows these templates again after an update.
		assert.Contains(t, c.app.Templates, "vt-new", update)
	}
}

func TestNoPlaybooks(t *testing.T) {
	out := captureStdout(t, func() { printPlaybooks(nil) })
	assert.Equal(t, "No playbooks found\n", out)
}

// TestRunningPageCountsAddresses checks that a lab with several ports says so.
func TestRunningPageCountsAddresses(t *testing.T) {
	s := screen{page: pageRunning, deployments: []provider.ListDeployment{
		{TemplateID: "vt-a", Addresses: []string{"127.0.0.1:1 -> 80/tcp", "127.0.0.1:2 -> 22/tcp", "127.0.0.1:3 -> 21/tcp"}},
	}}
	items := s.items()
	require.Len(t, items, 1)
	assert.Equal(t, "127.0.0.1:1 +2", items[0].cells[1])
}

// TestPsShowsTheAddressFirst checks that a terminal of 60 columns, which cuts the
// end of a row, still shows where the lab listens.
func TestPsShowsTheAddressFirst(t *testing.T) {
	out, err := run(t, &fakeProvider{deployments: []provider.ListDeployment{{
		TemplateID: "vt-2026-63030", Status: "running", Health: "unhealthy", ProviderName: "docker-compose",
		Addresses: []string{"127.0.0.1:32939 -> 8080/tcp (web)"},
	}}}, "ps --plain")
	require.NoError(t, err)
	row := strings.Split(out, "\n")[1]
	assert.Contains(t, row[:60], "127.0.0.1:32939")
	assert.Contains(t, row, "docker-compose")
}
