package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// complete returns what the shell receives for the last of args.
func complete(t *testing.T, root *cobra.Command, args ...string) []string {
	t.Helper()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs(append([]string{cobra.ShellCompRequestCmd}, args...))
	require.NoError(t, root.Execute())
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	assert.Equal(t, ":4", lines[len(lines)-1], "the shell must not offer file names")
	return lines[:len(lines)-1]
}

func TestCompletion(t *testing.T) {
	for args, want := range map[string][]string{
		"start --id ":         {"vt-a\tA"},
		"inspect --id ":       {"vt-a\tA", "vt-pb-1\tP"},
		"stop --id ":          {"vt-gone"},
		"playbook run --id ":  {"vt-pb-1\tP"},
		"playbook stop --id ": {"vt-pb-1\tP"},
		"start --tags ":       {"t"},
		"list --tags x,":      {"x,t"},
		"start --provider ":   {"docker-compose"},
		"ps --verbosity ":     logLevels,
	} {
		// vt-gone is deployed but its template does not exist any more.
		root := newRoot(t, &fakeProvider{deployments: deployed("running", "vt-gone")})
		assert.Equal(t, want, complete(t, root, strings.Split(args, " ")...), "vt %s", args)
	}
}

// TestCompletionDoesNotClone checks that the Tab key never starts a download.
func TestCompletionDoesNotClone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vt-templates")
	assert.Empty(t, complete(t, newRootAt(path, &fakeProvider{}), "start", "--id", ""))
	assert.NoDirExists(t, path)
}

// TestHelpHasExamples checks that the help of each command shows how to use it.
func TestHelpHasExamples(t *testing.T) {
	var check func(*cobra.Command)
	check = func(cmd *cobra.Command) {
		assert.Contains(t, cmd.Example, cmd.CommandPath(), cmd.CommandPath())
		for _, child := range cmd.Commands() {
			check(child)
		}
	}
	check(newRoot(t, &fakeProvider{}))
}
