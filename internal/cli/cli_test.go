package cli

import (
	"io"
	"testing"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCommandsRejectPositionalArgs checks that no command silently ignores a
// positional argument: "vt list xss" must fail, not list every template.
func TestCommandsRejectPositionalArgs(t *testing.T) {
	root := New(app.NewApp(nil, nil, nil, app.DefaultConfig())).rootCmd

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
	root := New(app.NewApp(nil, nil, nil, app.DefaultConfig())).rootCmd
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	for _, command := range [][]string{{"start"}, {"stop"}, {"inspect"}, {"playbook", "run"}, {"playbook", "stop"}} {
		for _, id := range []string{"", " "} {
			root.SetArgs(append(command, "--id", id))
			assert.ErrorContains(t, root.Execute(), "--id is empty", "%v %q", command, id)
		}
	}
}
