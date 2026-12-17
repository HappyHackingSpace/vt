package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCommandsRejectPositionalArgs checks that no command silently ignores a
// positional argument: "vt list xss" must fail, not list every template.
func TestCommandsRejectPositionalArgs(t *testing.T) {
	root := New(app.NewApp(nil, app.DefaultConfig())).rootCmd

	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		for _, sub := range cmd.Commands() {
			require.NotNil(t, sub.Args, sub.CommandPath())
			assert.Error(t, sub.Args(sub, []string{"extra"}), sub.CommandPath())
			walk(sub)
		}
	}
	walk(root)

	assert.Len(t, root.Commands(), 7)

	// A parent command must also fail on a mistyped subcommand.
	for _, args := range [][]string{{"playbook", "rnu"}, {"list", "xss"}} {
		root.SetArgs(args)
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		assert.Error(t, root.Execute(), "%v", args)
	}
}

func TestParseTags(t *testing.T) {
	tags, err := parseTags("")
	assert.NoError(t, err)
	assert.Empty(t, tags)

	tags, err = parseTags("sqli, xss,")
	assert.NoError(t, err)
	assert.Equal(t, []string{"sqli", "xss"}, tags)

	for _, value := range []string{",", " , ", " "} {
		_, err = parseTags(value)
		assert.Error(t, err, "%q", value)
	}
}

// TestCommandsRejectEmptyID checks that an empty --id fails before the command
// runs: a script that passes an unset variable must not get exit code 0.
func TestCommandsRejectEmptyID(t *testing.T) {
	root := New(app.NewApp(nil, app.DefaultConfig())).rootCmd
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	for _, command := range [][]string{{"start"}, {"stop"}, {"inspect"}, {"playbook", "run"}, {"playbook", "stop"}} {
		for _, id := range []string{"", " "} {
			root.SetArgs(append(command, "--id", id))
			assert.ErrorContains(t, root.Execute(), "--id is empty", "%v %q", command, id)
		}
	}
}

// TestCommandsWithoutTemplates checks that a templates repository that cannot
// be loaded does not block the commands that need no template. Above all, a
// running lab must stay stoppable.
func TestCommandsWithoutTemplates(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(broken, nil, 0o600))
	fake := &fakeProvider{}

	for _, args := range [][]string{{"stop", "--id", "vt-a"}, {"ps"}, {"--version"}, {"--help"}} {
		root := newRootAt(broken, fake)
		root.SetArgs(args)
		assert.NoError(t, root.Execute(), "%v", args)
	}
	assert.Equal(t, []string{"vt-a"}, fake.stopped)

	root := newRootAt(broken, fake)
	root.SetArgs([]string{"start", "--id", "vt-a"})
	assert.ErrorContains(t, root.Execute(), "failed to load templates")
}

// TestVerbosityIsChecked checks that an unknown level is an error and does
// not run the command with the default level.
func TestVerbosityIsChecked(t *testing.T) {
	for level, valid := range map[string]bool{"warn": true, "debug": true, "ps": false, "": false, "trace": false, "3": false} {
		root := newRoot(t, &fakeProvider{})
		root.SetArgs([]string{"list", "-v", level})
		err := root.Execute()
		if valid {
			assert.NoError(t, err, level)
		} else {
			assert.ErrorContains(t, err, "debug, info, warn, error, fatal, panic", "%q", level)
		}
	}
}

// TestStdoutHoldsOnlyData checks that the banner and the logs do not mix with
// the output of a command: "vt inspect --id x > file" must give a clean file.
func TestStdoutHoldsOnlyData(t *testing.T) {
	out := captureStdout(t, func() {
		root := newRoot(t, &fakeProvider{})
		root.SetArgs([]string{"playbook", "stop", "--id", "vt-pb-1"})
		assert.NoError(t, root.Execute())
		root.SetArgs([]string{"inspect", "--id", "vt-a"})
		assert.NoError(t, root.Execute())
	})
	assert.True(t, strings.HasPrefix(out, "+--"), out)
	assert.NotContains(t, out, "\x1b")
}

// TestListCommandsAgree checks that "vt list" and "vt template --list" give the
// same answer for the same filter.
func TestListCommandsAgree(t *testing.T) {
	list := func(args ...string) string {
		return captureStdout(t, func() {
			root := newRoot(t, &fakeProvider{})
			root.SetArgs(args)
			assert.NoError(t, root.Execute())
		})
	}
	for _, filter := range []string{"", "vt-a", "no-such-lab"} {
		out := list("list", "--filter", filter)
		assert.Equal(t, out, list("template", "--list", "--filter", filter), filter)
		assert.Equal(t, filter != "no-such-lab", strings.Contains(out, "vt-a"), filter)
	}
}

// TestCommandsReturnErrors checks that a command that fails, also in part,
// returns an error: main turns it into exit code 1.
func TestCommandsReturnErrors(t *testing.T) {
	down := errors.New("daemon is down")
	for name, tt := range map[string]struct {
		fake fakeProvider
		args []string
		want string
	}{
		"ps":                  {fakeProvider{listErr: down}, []string{"ps"}, "daemon is down"},
		"start":               {fakeProvider{startErr: down}, []string{"start", "--id", "vt-a"}, "daemon is down"},
		"start unknown":       {fakeProvider{}, []string{"start", "--id", "vt-b"}, "vt-b not found"},
		"stop":                {fakeProvider{stopErr: down}, []string{"stop", "--id", "vt-a"}, "daemon is down"},
		"playbook run":        {fakeProvider{}, []string{"playbook", "run", "--id", "vt-pb-1"}, "failed templates: vt-missing"},
		"playbook stop":       {fakeProvider{stopErr: down}, []string{"playbook", "stop", "--id", "vt-pb-1"}, "failed templates: vt-a, vt-missing"},
		"list and update":     {fakeProvider{}, []string{"template", "--list", "--update"}, "none of the others can be"},
		"filter without list": {fakeProvider{}, []string{"template", "--filter", "x"}, "--filter can only be used with --list"},
	} {
		t.Run(name, func(t *testing.T) {
			root := newRoot(t, &tt.fake)
			root.SetArgs(tt.args)
			assert.ErrorContains(t, root.Execute(), tt.want)
		})
	}
}

// TestNoHomeDirectory checks that vt never falls back to ./vt-templates when the
// home directory is unknown: it stops before it reads or writes there.
func TestNoHomeDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", "")
	fake := &fakeProvider{}

	for _, args := range [][]string{{"list"}, {"template", "--update"}} {
		root := newRootAt(app.DefaultConfig().TemplatesPath, fake)
		root.SetArgs(args)
		assert.ErrorContains(t, root.Execute(), "home directory", "%v", args)
	}
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	assert.Empty(t, entries)

	root := newRootAt(app.DefaultConfig().TemplatesPath, fake)
	root.SetArgs([]string{"stop", "--id", "vt-a"})
	assert.NoError(t, root.Execute())
}

// TestPlaybookStopsWhenInterrupted checks that Ctrl-C ends the whole playbook
// and not only the template that starts at that moment.
func TestPlaybookStopsWhenInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fake := &fakeProvider{onStart: cancel, startErr: context.Canceled}
	root := newRoot(t, fake)
	root.SetArgs([]string{"playbook", "run", "--id", "vt-pb-1"})

	assert.ErrorIs(t, root.ExecuteContext(ctx), context.Canceled)
	assert.Equal(t, []string{"vt-a"}, fake.started)
}

// TestBannerOnlyInRootHelp checks that the banner does not push the output of
// a command off the screen.
func TestBannerOnlyInRootHelp(t *testing.T) {
	original := printBanner
	t.Cleanup(func() { printBanner = original })

	for args, want := range map[string]int{
		"": 1, "--help": 1, "help": 1,
		"ps": 0, "list": 0, "start --help": 0, "playbook": 0, "--version": 0,
		"start": 0, // fails: no --id
	} {
		count := 0
		printBanner = func() { count++ }
		root := newRoot(t, &fakeProvider{})
		root.SetArgs(strings.Fields(args))
		captureStdout(t, func() {
			assert.Equal(t, args == "start", root.Execute() != nil, "vt %s", args)
		})
		assert.Equal(t, want, count, "vt %s", args)
	}
}
