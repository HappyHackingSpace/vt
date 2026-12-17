package cli

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/stretchr/testify/assert"
)

// loggingProvider is a fakeProvider that can also read logs.
type loggingProvider struct {
	fakeProvider
	id    string
	lines int
	err   error
}

func (p *loggingProvider) Logs(_ context.Context, id string, lines int) (string, error) {
	p.id, p.lines = id, lines
	return "web | \x1b[31mhello\x1b[0m\n", p.err
}

// TestLogsCommand checks that logs works without templates, that a pipe gets
// the bytes of the lab unchanged and that wrong flags stop before the provider.
func TestLogsCommand(t *testing.T) {
	run := func(prov provider.Provider, args ...string) (string, error) {
		root := New(app.NewApp(map[string]provider.Provider{prov.Name(): prov}, &app.Config{})).rootCmd
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs(append([]string{"logs"}, args...))
		var err error
		out := captureStdout(t, func() { err = root.Execute() })
		return out, err
	}

	fake := &loggingProvider{}
	out, err := run(fake, "--id", "vt-a")
	assert.NoError(t, err)
	assert.Equal(t, "web | \x1b[31mhello\x1b[0m\n", out)
	assert.Equal(t, "vt-a", fake.id)
	assert.Equal(t, 200, fake.lines)

	_, err = run(fake, "--id", "vt-a", "-n", "5")
	assert.NoError(t, err)
	assert.Equal(t, 5, fake.lines)

	fake.lines = 0
	for _, lines := range []string{"0", "-1"} {
		_, err = run(fake, "--id", "vt-a", "--lines", lines)
		assert.ErrorContains(t, err, "--lines must be 1 or more")
	}
	assert.Zero(t, fake.lines, "the provider was not asked")

	out, err = run(&loggingProvider{err: errors.New("deployment not running")}, "--id", "vt-a")
	assert.ErrorContains(t, err, "deployment not running")
	assert.Empty(t, out)
	_, err = run(&fakeProvider{}, "--id", "vt-a")
	assert.ErrorContains(t, err, "has no logs")
}
