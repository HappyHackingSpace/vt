package main

import (
	"bytes"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMain lets the test binary act as vt, so that the tests see the exit code
// and the signals of a real process.
func TestMain(m *testing.M) {
	if os.Getenv("VT_TEST_MAIN") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// vt returns the command that runs vt with its own home directory.
func vt(home string, args ...string) (cmd *exec.Cmd, stdout, stderr *bytes.Buffer) {
	cmd = exec.Command(os.Args[0], args...) // #nosec G204 G702 -- the test binary
	cmd.Env = append(os.Environ(), "VT_TEST_MAIN=1", "HOME="+home, "USERPROFILE="+home, "XDG_DATA_HOME=")
	stdout, stderr = new(bytes.Buffer), new(bytes.Buffer)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd, stdout, stderr
}

func TestExitCodes(t *testing.T) {
	home := t.TempDir()
	lab := filepath.Join(home, "vt-templates", "labs", "vt-a")
	require.NoError(t, os.MkdirAll(lab, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(lab, "index.yaml"), []byte(`id: vt-a
info: {name: A, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`), 0o600))

	cmd, stdout, stderr := vt(home, "list")
	require.NoError(t, cmd.Run(), stderr)
	assert.Contains(t, stdout.String(), "vt-a")

	for want, args := range map[string][]string{
		"not found as a template or playbook": {"inspect", "--id", "vt-b"},
		"unknown command":                     {"no-such-command"},
		"--id is empty":                       {"start", "--id", ""},
	} {
		cmd, stdout, stderr := vt(home, args...)
		var exit *exec.ExitError
		require.ErrorAs(t, cmd.Run(), &exit, "vt %v", args)
		assert.Equal(t, 1, exit.ExitCode(), "vt %v", args)
		assert.Contains(t, stderr.String(), want)
		assert.Empty(t, stdout.String(), "vt %v: an error goes to stderr", args)
	}
}

// TestInterrupt checks that Ctrl-C ends a download and says so.
func TestInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot send Ctrl-C to another one")
	}
	server, err := net.Listen("tcp", "127.0.0.1:0") // accepts and never answers
	require.NoError(t, err)
	defer server.Close() //nolint:errcheck

	home := t.TempDir()
	repo, err := git.PlainInit(filepath.Join(home, "vt-templates"), false)
	require.NoError(t, err)
	_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{"http://" + server.Addr().String() + "/x"}})
	require.NoError(t, err)

	cmd, _, stderr := vt(home, "template", "--update")
	require.NoError(t, cmd.Start())
	timeout := time.AfterFunc(20*time.Second, func() { cmd.Process.Kill() }) //nolint:errcheck,gosec
	defer timeout.Stop()

	conn, err := server.Accept() // the download runs now
	require.NoError(t, err)
	defer conn.Close() //nolint:errcheck
	require.NoError(t, cmd.Process.Signal(os.Interrupt))

	var exit *exec.ExitError
	require.ErrorAs(t, cmd.Wait(), &exit)
	assert.Equal(t, 1, exit.ExitCode())
	assert.Contains(t, stderr.String(), "interrupted")
}
