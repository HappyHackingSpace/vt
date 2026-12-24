package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCommandsRejectPositionalArgs checks that no command silently ignores a
// positional argument: "vt list xss" must fail, not list every template. Only
// the commands of one lab take an argument, its ID, and no command takes two.
func TestCommandsRejectPositionalArgs(t *testing.T) {
	root := New(app.NewApp(nil, app.DefaultConfig())).rootCmd
	takeID := []string{"vt start", "vt stop", "vt inspect", "vt logs", "vt submit"}

	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		for _, sub := range cmd.Commands() {
			require.NotNil(t, sub.Args, sub.CommandPath())
			assert.Error(t, sub.Args(sub, []string{"extra", "more"}), sub.CommandPath())
			assert.Equal(t, slices.Contains(takeID, sub.CommandPath()),
				sub.Args(sub, []string{"extra"}) == nil, sub.CommandPath())
			walk(sub)
		}
	}
	walk(root)

	assert.Len(t, root.Commands(), 10)

	// A parent command must also fail on a mistyped subcommand.
	for _, args := range [][]string{{"playbook", "rnu"}, {"template", "updaet"}, {"list", "xss"}} {
		root.SetArgs(args)
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		assert.Error(t, root.Execute(), "%v", args)
	}
}

// TestAliases checks that the names of other tools reach the same command.
func TestAliases(t *testing.T) {
	root := newRoot(t, &fakeProvider{})
	for alias, name := range map[string]string{"status": "ps", "info": "inspect"} {
		cmd, _, err := root.Find([]string{alias})
		require.NoError(t, err)
		assert.Equal(t, name, cmd.Name())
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

	for _, command := range [][]string{{"start"}, {"stop"}, {"inspect"}, {"logs"}, {"submit", "--value", "x"}, {"playbook", "run"}, {"playbook", "stop"}} {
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
		fake := &fakeProvider{deployments: []provider.ListDeployment{{TemplateID: "vt-a"}}}
		root := newRoot(t, fake)
		root.SetArgs([]string{"playbook", "stop", "--id", "vt-pb-1"})
		assert.NoError(t, root.Execute())
		fake.deployments = nil
		root.SetArgs([]string{"inspect", "--id", "vt-a"})
		assert.NoError(t, root.Execute())
	})
	assert.True(t, strings.HasPrefix(out, "  Status     stopped\n  ID         vt-a\n"), out)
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
		"playbook stop":       {fakeProvider{stopErr: down, deployments: []provider.ListDeployment{{TemplateID: "vt-a"}}}, []string{"playbook", "stop", "--id", "vt-pb-1"}, "failed templates: vt-a"},
		"list and update":     {fakeProvider{}, []string{"template", "--list", "--update"}, "none of the others can be"},
		"filter without list": {fakeProvider{}, []string{"template", "--filter", "x"}, "--filter can only be used with --list"},
		"empty filter":        {fakeProvider{}, []string{"template", "--filter="}, "--filter can only be used with --list"},
		"filter and schema":   {fakeProvider{}, []string{"template", "--schema", "--filter", "x"}, "--filter can only be used with --list"},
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
	t.Setenv("USERPROFILE", "") // the home directory on Windows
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
		"ps": 0, "list": 0, "start --help": 0, "playbook": 0, "template": 0, "--version": 0,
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

// TestHelp checks the help the user sees: the commands are in groups, and no
// command is left outside of them.
func TestHelp(t *testing.T) {
	root := newRoot(t, &fakeProvider{})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--help"})
	captureStdout(t, func() { require.NoError(t, root.Execute()) })

	help := out.String()
	for _, group := range []string{
		"Find a lab:\n  inspect ", "Run a lab:\n  logs ", "More:\n  completion ", "Examples:\n  vt list ", "Flags:\n",
	} {
		assert.Contains(t, help, group)
	}
	assert.NotContains(t, help, "Additional Commands:", "a command has no group")
	assert.NotContains(t, help, "\x1b", "color in output that is not a terminal")
}

func TestStyledHelp(t *testing.T) {
	const help = "Start labs.\n\n  Note  two spaces\n\nUsage:\n  vt [command]\n\nExamples:\n  vt list   # find\n\n" +
		"Run a lab:\n  start   Start a lab\n\nFlags:\n  -h, --help   help for vt\n"
	assert.Equal(t, help, styledHelp(help, ui.Style{}, 0), "a style without color changes nothing")

	style := ui.AlwaysColor()
	styled := styledHelp(help, style, 0)
	for _, want := range []string{
		"\n  Note  two spaces\n",
		style.Heading("Usage:") + "\n  vt [command]\n",
		"  " + style.Name("vt list") + "   " + style.Faint("# find"),
		style.Heading("Run a lab:") + "\n  " + style.Name("start") + "   Start a lab",
		"  " + style.Name("-h, --help") + "   help for vt",
	} {
		assert.Contains(t, styled, want)
	}
}

// TestHelpFitsTheTerminal checks the real help of every command in a window of 80
// columns: no line is longer, no word is lost, and the text of a flag stays in
// its own column.
func TestHelpFitsTheTerminal(t *testing.T) {
	const width = 80
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		help := cmd.Long + "\n\n" + cmd.UsageString()
		wrapped := styledHelp(help, ui.Style{}, width)
		for line := range strings.Lines(wrapped) {
			assert.LessOrEqual(t, utf8.RuneCountInString(strings.TrimSuffix(line, "\n")), width, "%s: %s", cmd.CommandPath(), line)
		}
		assert.Equal(t, strings.Fields(help), strings.Fields(wrapped), cmd.CommandPath())
		for _, child := range cmd.Commands() {
			walk(child)
		}
	}
	walk(newRoot(t, &fakeProvider{}))

	assert.Equal(t, "Flags:\n  --tags string   Select templates by\n                  comma-separated tags",
		styledHelp("Flags:\n  --tags string   Select templates by comma-separated tags", ui.Style{}, 40))
}

// TestUsageOnError checks that a wrong call shows how to make it right, and that
// a right call that fails shows only the error.
func TestUsageOnError(t *testing.T) {
	for args, want := range map[string]string{
		"start":               "Usage:\n  vt start [ID] [flags]",
		"stop --id=":          "Usage:\n  vt stop [ID] [flags]",
		"stop vt-a --id vt-a": "Usage:\n  vt stop [ID] [flags]",
		"inspect vt-a vt-b":   "Usage:\n  vt inspect [ID] [flags]",
		"start vt-b":          "",
		"list -v loud":        "Usage:\n  vt list [flags]",
		"playbook run":        "Usage:\n  vt playbook run [flags]",
		"no-such-command":     "Run 'vt --help' for usage.\n",
		"--no-such-flag":      "Run 'vt --help' for usage.\n",
		"inspect --id vt-b":   "",
		"start --id vt-b":     "",
		"logs --id vt-a -n0":  "Usage:\n  vt logs [ID] [flags]",

		"template --list --update": "Usage:\n  vt template [flags]",
		"template --filter vt-a":   "Usage:\n  vt template [flags]",
	} {
		c := newCLI(t, &fakeProvider{})
		c.rootCmd.SetOut(nil) // as in main: cobra then writes to stderr too
		c.rootCmd.SetErr(nil)
		c.rootCmd.SetArgs(strings.Fields(args))
		stderr := capture(t, &os.Stderr, func() { assert.Error(t, c.Run(t.Context()), args) })
		if want == "" {
			assert.NotContains(t, stderr, "Usage:", args)
			assert.NotContains(t, stderr, "--help", args)
		} else {
			assert.Contains(t, stderr, want, args)
			assert.Equal(t, 1, strings.Count(stderr, want), args)
		}
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	assert.Equal(t, "3 minutes ago", age(now.Add(-3*time.Minute), now))
	assert.Equal(t, "2 days ago", age(now.Add(-49*time.Hour), now))
}

// TestTemplateSchema checks that the schema goes to stdout as JSON and nothing
// else, so that "vt template schema > file" gives a usable file.
func TestTemplateSchema(t *testing.T) {
	for _, args := range [][]string{{"template", "--schema"}, {"template", "schema"}} {
		root := New(app.NewApp(nil, app.DefaultConfig())).rootCmd
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(io.Discard)
		root.SetArgs(args)
		require.NoError(t, root.Execute())

		var schema map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &schema), args)
		assert.Equal(t, "vt template", schema["title"])
	}
}
