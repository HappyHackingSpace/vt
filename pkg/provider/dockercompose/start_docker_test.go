//go:build docker

package dockercompose

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startLab is a template on disk and the provider that starts it.
type startLab struct {
	t        *testing.T
	repo     string
	provider *DockerCompose
	template *tmpl.Template
}

// newStartLab writes a template whose compose file can use IMAGE as image name.
func newStartLab(t *testing.T, id, compose string) startLab {
	t.Helper()
	repo := t.TempDir()
	l := startLab{t, repo, NewDockerCompose(repo), &tmpl.Template{ID: id}}
	l.write(compose)
	t.Cleanup(func() {
		_ = l.provider.Stop(context.Background(), l.template)
		for _, volume := range strings.Fields(l.left("volume", "ls", "-q")) {
			_ = exec.Command("docker", "volume", "rm", volume).Run()
		}
	})
	return l
}

func (l startLab) write(compose string) {
	l.t.Helper()
	image := os.Getenv("VT_TEST_IMAGE")
	if image == "" {
		image = "busybox"
	}
	writeLab(l.t, l.repo, l.template.ID, strings.ReplaceAll(compose, "IMAGE", image))
}

// left lists the resources of the deployment, for example left("ps", "-aq").
func (l startLab) left(kind ...string) string {
	l.t.Helper()
	out, err := exec.Command("docker", append(kind, "--filter", "label=com.docker.compose.project="+l.template.ID)...).Output()
	require.NoError(l.t, err)
	return strings.TrimSpace(string(out))
}

func (l startLab) assertNothingLeft() {
	l.t.Helper()
	assert.Empty(l.t, l.left("ps", "-aq"), "containers")
	assert.Empty(l.t, l.left("network", "ls", "-q"), "networks")
	assert.Empty(l.t, l.left("volume", "ls", "-q"), "volumes")
}

// brokenLab starts web and then fails: the command of broken does not exist.
const brokenLab = `services:
  web:
    image: IMAGE
    command: ["sleep", "3600"]
    stop_grace_period: 1s
    volumes: ["data:/data"]
  broken:
    image: IMAGE
    command: ["/no-such-command"]
    depends_on: [web]
volumes:
  data:
`

// TestFailedStartLeavesNothing checks that a start which fails half way removes
// the containers, networks and volumes that it created.
func TestFailedStartLeavesNothing(t *testing.T) {
	l := newStartLab(t, "vt-rollback-test", brokenLab)
	assert.ErrorContains(t, l.provider.Start(t.Context(), l.template), "no-such-command")
	l.assertNothingLeft()
}

// TestCanceledStartLeavesNothing does the same for Ctrl-C, which cancels the
// context while Compose waits for a service that never becomes healthy.
func TestCanceledStartLeavesNothing(t *testing.T) {
	l := newStartLab(t, "vt-cancel-test", `services:
  db:
    image: IMAGE
    command: ["sleep", "3600"]
    stop_grace_period: 1s
    volumes: ["data:/data"]
    healthcheck: {test: ["CMD", "false"], interval: 1s, retries: 1000}
  web:
    image: IMAGE
    command: ["sleep", "3600"]
    depends_on: {db: {condition: service_healthy}}
volumes:
  data:
`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- l.provider.Start(ctx, l.template) }()

	require.Eventually(t, func() bool { return l.left("ps", "-q") != "" }, time.Minute, 50*time.Millisecond)
	cancel()
	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Minute):
		t.Fatal("start did not stop")
	}
	l.assertNothingLeft()
}

// TestFailedStartKeepsOldState checks that the cleanup removes nothing that was
// there before: a volume that "docker compose down" left, and a stopped lab.
func TestFailedStartKeepsOldState(t *testing.T) {
	const id = "vt-keep-test"
	volume := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", append([]string{"volume"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}

	l := newStartLab(t, id, brokenLab)
	volume("create", "--label", "com.docker.compose.project="+id, "--label", "com.docker.compose.volume=data", id+"_data")
	require.Error(t, l.provider.Start(t.Context(), l.template))
	assert.Empty(t, l.left("ps", "-aq"), "containers")
	assert.Equal(t, id+"_data", l.left("volume", "ls", "-q"), "the old volume stays")

	l.write(strings.Split(brokenLab, "  broken:")[0] + "volumes:\n  data:\n")
	require.NoError(t, l.provider.Start(t.Context(), l.template))
	first := l.left("ps", "-aq")
	stopContainer(t, first)

	l.write(brokenLab)
	require.Error(t, l.provider.Start(t.Context(), l.template))
	assert.Contains(t, l.left("ps", "-aq"), first, "the stopped lab stays")
}

// TestStartReportsCrash checks that a container which exits with an error right
// after the start is an error, and that it stays for its logs. A container that
// ends without an error, such as a setup step, is fine.
func TestStartReportsCrash(t *testing.T) {
	l := newStartLab(t, "vt-crash-test", `services:
  setup:
    image: IMAGE
    command: ["true"]
  web:
    image: IMAGE
    command: ["sh", "-c", "exit 3"]
`)
	err := l.provider.Start(t.Context(), l.template)
	assert.ErrorContains(t, err, "service web exited with code 3: read 'docker logs vt-crash-test-web-1'")
	assert.NotContains(t, err.Error(), "setup")
	assert.Len(t, strings.Fields(l.left("ps", "-aq")), 2)

	require.NoError(t, l.provider.Stop(t.Context(), l.template))
	l.assertNothingLeft()
}
