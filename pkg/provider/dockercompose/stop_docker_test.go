//go:build docker

// Needs a Docker daemon and the docker compose CLI:
//
//	go test -tags docker ./pkg/provider/dockercompose/
//
// VT_TEST_IMAGE selects the image (default busybox).
package dockercompose

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStopWithoutTemplate checks that Stop removes a deployment that has no
// template on disk, both while it runs and after its containers exited.
func TestStopWithoutTemplate(t *testing.T) {
	const id = "vt-stop-test"
	image := os.Getenv("VT_TEST_IMAGE")
	if image == "" {
		image = "busybox"
	}

	file := filepath.Join(t.TempDir(), "compose.yaml")
	require.NoError(t, os.WriteFile(file, []byte(`services:
  a:
    image: `+image+`
    command: ["sleep", "3600"]
    stop_grace_period: 1s
    volumes: ["data:/data"]
volumes:
  data:
`), 0o600))

	compose := func(args ...string) {
		t.Helper()
		out, err := exec.Command("docker", append([]string{"compose", "-p", id, "-f", file}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	left := func(kind ...string) string {
		t.Helper()
		out, err := exec.Command("docker", append(kind, "--filter", "label=com.docker.compose.project="+id)...).Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { compose("down", "-v") })

	d := NewDockerCompose()
	for _, state := range []string{"running", "exited"} {
		compose("up", "-d")
		if state == "exited" {
			compose("stop")
		}

		require.NoError(t, d.Stop(&tmpl.Template{ID: id}), state)
		assert.Empty(t, left("ps", "-aq"), "%s: containers", state)
		assert.Empty(t, left("volume", "ls", "-q"), "%s: volumes", state)
		assert.Empty(t, left("network", "ls", "-q"), "%s: networks", state)
	}

	assert.Error(t, d.Stop(&tmpl.Template{ID: id}), "no containers")
}

// TestStartReportsAddress checks that a started deployment reports where it
// listens: the template publishes a container port only, so Docker picks the
// host port and List is the only place that knows it.
func TestStartReportsAddress(t *testing.T) {
	const id = "vt-address-test"
	image := os.Getenv("VT_TEST_IMAGE")
	if image == "" {
		image = "busybox"
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "vt-templates", "labs", id)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(`id: `+id+`
info:
  name: Fixture
  author: testauthor
  description: Test description
  type: Lab
  targets:
    - test
  tags:
    - test
providers:
  docker-compose:
    path: "docker-compose.yaml"
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker-compose.yaml"), []byte(`services:
  web:
    image: `+image+`
    command: ["sleep", "3600"]
    stop_grace_period: 1s
    ports:
      - "80"
`), 0o600))

	d := NewDockerCompose()
	template := &tmpl.Template{
		ID:        id,
		Providers: map[string]tmpl.ProviderConfig{"docker-compose": {Path: "docker-compose.yaml"}},
	}
	t.Cleanup(func() { _ = d.Stop(template) })
	require.NoError(t, d.Start(template))

	deployments, err := d.List()
	require.NoError(t, err)
	for _, deployment := range deployments {
		if deployment.TemplateID != id {
			continue
		}
		require.Len(t, deployment.Addresses, 1)
		assert.Regexp(t, `^127\.0\.0\.1:\d+ -> 80/tcp \(web\)$`, deployment.Addresses[0])
		return
	}
	t.Fatalf("deployment %s is not listed", id)
}
