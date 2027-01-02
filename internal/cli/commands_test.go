package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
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
	assert.NotContains(t, out, "Status", "a playbook has no status")

	out, err = run(t, &fakeProvider{}, "inspect --id vt-b")
	assert.ErrorContains(t, err, "'vt-b' not found")
	assert.Empty(t, out)
}

// TestInspectShowsStatus checks that inspect says whether the lab runs, in the
// words of "vt ps", and that it still shows the template when Docker is down.
func TestInspectShowsStatus(t *testing.T) {
	address := "127.0.0.1:8080 -> 80/tcp (web)"
	inspect := func(fake *fakeProvider) (stdout, logs string) {
		logs = capture(t, &os.Stderr, func() {
			var err error
			stdout, err = run(t, fake, "inspect --id vt-a")
			require.NoError(t, err)
		})
		return stdout, logs
	}
	status := func(out string) []string { return strings.Fields(strings.Split(out, "\n")[0]) }

	out, _ := inspect(&fakeProvider{deployments: []provider.ListDeployment{
		{TemplateID: "vt-other", Status: "exited"},
		{TemplateID: "vt-a", Status: "running", Health: "healthy", Addresses: []string{address}},
	}})
	assert.Equal(t, []string{"Status", "running"}, status(out))
	assert.Contains(t, out, "healthy")
	assert.Contains(t, out, address)
	assert.Less(t, strings.Index(out, address), strings.Index(out, "ID "), "the status comes before the template")

	out, _ = inspect(&fakeProvider{deployments: deployed("exited", "vt-a")})
	assert.Equal(t, []string{"Status", "exited"}, status(out))

	out, logs := inspect(&fakeProvider{deployments: deployed("running", "vt-other")})
	assert.Equal(t, []string{"Status", "stopped"}, status(out))
	assert.NotContains(t, out, "Health")
	assert.NotContains(t, logs, "status")

	out, logs = inspect(&fakeProvider{listErr: errors.New("daemon is down")})
	assert.Equal(t, []string{"Status", "unknown"}, status(out))
	assert.Contains(t, out, "docker-compose", "the template is still there")
	assert.Contains(t, logs, "daemon is down")
	assert.NotContains(t, out, "daemon is down")
}

// TestWithoutIDListsDeployments checks that logs and inspect without --id print
// the table of "vt ps" and say on stderr which command to type next.
func TestWithoutIDListsDeployments(t *testing.T) {
	bare := func(fake provider.Provider, command string) (stdout, logs string, err error) {
		c := newCLI(t, &fakeProvider{})
		c.app.Providers[fake.Name()] = fake
		c.rootCmd.SetArgs(strings.Fields(command))
		logs = capture(t, &os.Stderr, func() {
			stdout = captureStdout(t, func() { err = c.rootCmd.Execute() })
		})
		return stdout, logs, err
	}
	down := errors.New("daemon is down")

	for command, hint := range map[string]string{
		"logs":    "to read the logs of a lab, run: vt logs --id vt-a",
		"inspect": "to see the details of a lab, run: vt inspect --id vt-a",
	} {
		fake := &loggingProvider{fakeProvider: fakeProvider{deployments: []provider.ListDeployment{
			{TemplateID: "vt-a", Status: "exited", ProviderName: "docker-compose"},
			{TemplateID: "vt-b", Status: "running", ProviderName: "docker-compose"},
		}}}
		out, logs, err := bare(fake, command)
		require.NoError(t, err, command)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		require.Len(t, lines, 3, out)
		assert.Equal(t, "TEMPLATE", strings.Fields(lines[0])[0], command)
		assert.Equal(t, []string{"vt-a", "exited"}, strings.Fields(lines[1])[:2], command)
		assert.Equal(t, []string{"vt-b", "running"}, strings.Fields(lines[2])[:2], command)
		assert.Contains(t, logs, hint)
		assert.NotContains(t, out, "run:", "the hint is not data")
		assert.Empty(t, fake.id, "no log was read")

		out, logs, err = bare(&fakeProvider{}, command)
		require.NoError(t, err, command)
		assert.Empty(t, out, command)
		assert.Contains(t, logs, "there is no deployment", command)
		assert.Contains(t, logs, "vt list", command)

		out, _, err = bare(&fakeProvider{listErr: down}, command)
		assert.ErrorIs(t, err, down, command)
		assert.Empty(t, out, command)

		// An unset variable in a script must not look like a success.
		for _, empty := range []string{"=", "=\t"} {
			out, _, err = bare(fake, command+" --id"+empty)
			assert.ErrorContains(t, err, "--id is empty", command)
			assert.Empty(t, out, command)
		}
	}

	_, _, err := bare(&fakeProvider{}, "logs --lines 0")
	assert.ErrorContains(t, err, "--lines must be 1 or more")
}

// TestPlaybookRunAndStop covers a playbook whose templates all exist.
func TestPlaybookRunAndStop(t *testing.T) {
	fake := &fakeProvider{deployments: []provider.ListDeployment{{TemplateID: "vt-a"}}}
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
	for _, args := range []string{"start --tags t", "stop --tags t", "playbook run --id vt-pb-1",
		"playbook stop --id vt-pb-1", "ps", "ps --plain"} {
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
		out := captureStdout(t, func() { require.NoError(t, c.rootCmd.Execute()) })
		// The full-screen view shows these templates again after an update.
		assert.Contains(t, c.app.Templates, "vt-new", update)
		assert.Contains(t, out, "1 new, 0 changed, 0 removed", update)
		assert.Contains(t, out, "+ vt-new  N", update)

		c.rootCmd.SetArgs([]string{"template", update})
		out = captureStdout(t, func() { require.NoError(t, c.rootCmd.Execute()) })
		assert.Contains(t, out, "nothing changed", update)
	}
}

// TestUpdated checks what an update says about the templates that it changed.
func TestUpdated(t *testing.T) {
	lab := func(name string) tmpl.Template { return tmpl.Template{Info: tmpl.Info{Name: name}} }
	style := ui.Style{}

	assert.Equal(t, "\n  ✓ 1 template downloaded\n\n  To find a lab, run: vt list\n\n",
		updated(style, nil, map[string]tmpl.Template{"vt-a": lab("A")}), "a first download names no template")

	before := map[string]tmpl.Template{"vt-a": lab("A"), "vt-b": lab("B"), "vt-c": lab("C")}
	after := map[string]tmpl.Template{"vt-a": lab("A"), "vt-b": lab("B2"), "vt-d": lab("D")}
	out := updated(style, before, after)
	assert.Contains(t, out, "✓ 3 templates  1 new, 1 changed, 1 removed")
	assert.Contains(t, out, "+ vt-d  D\n")
	assert.Contains(t, out, "- vt-c  C\n")
	assert.NotContains(t, out, "vt-b", "a changed template is only counted")

	many := map[string]tmpl.Template{"vt-a": lab("A")}
	for i := range listedChanges + 2 {
		many[fmt.Sprintf("vt-n%02d", i)] = lab("")
	}
	out = updated(style, before, many)
	assert.Contains(t, out, "+ vt-n09\n")
	assert.NotContains(t, out, "vt-n10")
	assert.Contains(t, out, "and 2 more")

	assert.Contains(t, updated(ui.AlwaysColor(), before, after), ui.AlwaysColor().Good("+ vt-d"))
}

// TestPaintStatus checks that the status rows of the details get their colors,
// and that output for a script stays plain.
func TestPaintStatus(t *testing.T) {
	fields := func() [][2]string {
		return [][2]string{{"Status", "running"}, {"Health", "unhealthy"}, {"Address", "127.0.0.1:1 -> 80/tcp\n127.0.0.1:2 -> 81/tcp"}, {"ID", "running"}}
	}
	assert.Equal(t, fields(), paintStatus(ui.Style{}, fields()))

	style := ui.AlwaysColor()
	assert.Equal(t, [][2]string{
		{"Status", style.Status("running")},
		{"Health", style.Bad("unhealthy")},
		{"Address", style.Address("127.0.0.1:1 -> 80/tcp") + "\n" + style.Address("127.0.0.1:2 -> 81/tcp")},
		{"ID", "running"},
	}, paintStatus(style, fields()))
}

// TestEmptyListKeepsStdoutEmpty checks that a list without a row writes nothing
// to stdout, so that "vt list --filter x | wc -l" counts no template. The
// message for the reader goes to stderr.
func TestEmptyListKeepsStdoutEmpty(t *testing.T) {
	// A templates repository with one template and no playbook.
	repo := t.TempDir()
	dir := filepath.Join(repo, "labs", "vt-a")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(`id: vt-a
info: {name: A, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`), 0o600))

	for args, want := range map[string]string{
		"list --filter no-such-lab":            "No templates found",
		"template --list --filter no-such-lab": "No templates found",
		"playbook list":                        "No playbooks found",
	} {
		t.Run(args, func(t *testing.T) {
			root := newRootAt(repo, &fakeProvider{})
			root.SetArgs(strings.Fields(args))
			var stdout string
			stderr := capture(t, &os.Stderr, func() {
				stdout = captureStdout(t, func() { require.NoError(t, root.Execute()) })
			})
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, want)
		})
	}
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
