//go:build docker

// Needs a Docker daemon and the docker compose CLI:
//
//	go test -tags docker ./pkg/provider/dockercompose/
//
// VT_TEST_IMAGE selects the image (default busybox).
package dockercompose

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
    labels: {vt.template-id: `+id+`}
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

	d := NewDockerCompose(t.TempDir())
	for _, state := range []string{"running", "exited"} {
		compose("up", "-d")
		if state == "exited" {
			compose("stop")
		}

		require.NoError(t, d.Stop(t.Context(), &tmpl.Template{ID: id}), state)
		assert.Empty(t, left("ps", "-aq"), "%s: containers", state)
		assert.Empty(t, left("volume", "ls", "-q"), "%s: volumes", state)
		assert.Empty(t, left("network", "ls", "-q"), "%s: networks", state)
	}

	assert.Error(t, d.Stop(t.Context(), &tmpl.Template{ID: id}), "no containers")
}

// TestForeignProjectIsNotTouched checks that a Compose project that vt did not
// start stays out of vt, also when its name looks like the name of a lab: it is
// not listed, and neither start nor stop removes its containers.
func TestForeignProjectIsNotTouched(t *testing.T) {
	repo := t.TempDir()
	const id = "vt-foreign-test"
	image := os.Getenv("VT_TEST_IMAGE")
	if image == "" {
		image = "busybox"
	}
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}

	file := filepath.Join(t.TempDir(), "compose.yaml")
	lab := `services:
  web:
    image: ` + image + `
    command: ["sleep", "3600"]
    stop_grace_period: 1s
`
	require.NoError(t, os.WriteFile(file, []byte(lab), 0o600))
	docker("compose", "-p", id, "-f", file, "up", "-d")
	t.Cleanup(func() { docker("compose", "-p", id, "-f", file, "down") })
	containers := func() string {
		return docker("ps", "-a", "--filter", "label=com.docker.compose.project="+id, "--format", "{{.ID}} {{.State}}")
	}
	before := containers()
	require.NotEmpty(t, before)

	d := NewDockerCompose(repo)
	deployments, err := d.List(t.Context())
	require.NoError(t, err)
	for _, deployment := range deployments {
		assert.NotEqual(t, id, deployment.TemplateID)
	}

	writeLab(t, repo, id, lab)
	assert.ErrorContains(t, d.Stop(t.Context(), &tmpl.Template{ID: id}), "not started by vt")
	assert.ErrorContains(t, d.Start(t.Context(), &tmpl.Template{ID: id}), "not started by vt")
	assert.Equal(t, before, containers())
}

// stopContainer stops a container and waits until Docker lists it as stopped:
// "docker stop" can return a moment before the list, which Start reads, changes.
func stopContainer(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, exec.Command("docker", "stop", "-t", "1", id).Run())
	require.Eventually(t, func() bool {
		out, err := exec.Command("docker", "ps", "-q", "--filter", "id="+id).Output()
		return err == nil && len(out) == 0
	}, 10*time.Second, 20*time.Millisecond)
}

// writeLab writes a template with the given compose file to the templates
// repository repo, the place where Start looks for it.
func writeLab(t *testing.T, repo, id, compose string) {
	t.Helper()
	dir := filepath.Join(repo, "labs", id)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(`id: `+id+`
info: {name: Fixture, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker-compose.yaml"), []byte(compose), 0o600))
}

// TestStartReportsAddress checks that a started deployment reports where it
// listens: the template publishes a container port only, so Docker picks the
// host port and List is the only place that knows it.
func TestStartReportsAddress(t *testing.T) {
	repo := t.TempDir()
	const id = "vt-address-test"
	image := os.Getenv("VT_TEST_IMAGE")
	if image == "" {
		image = "busybox"
	}

	writeLab(t, repo, id, `services:
  web:
    image: `+image+`
    command: ["sleep", "3600"]
    stop_grace_period: 1s
    ports:
      - "80"
`)

	d := NewDockerCompose(repo)
	template := &tmpl.Template{ID: id}
	t.Cleanup(func() { _ = d.Stop(context.Background(), template) })
	require.NoError(t, d.Start(t.Context(), template))

	deployments, err := d.List(t.Context())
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

// TestStartReusesLocalState checks that Start needs no registry for an image
// that exists locally, and that a stopped lab continues with its files until
// its image or its compose file changes.
func TestStartReusesLocalState(t *testing.T) {
	repo := t.TempDir()
	const (
		id         = "vt-reuse-test"
		localImage = "vt-reuse-test:local" // exists in no registry
	)
	image := os.Getenv("VT_TEST_IMAGE")
	if image == "" {
		image = "busybox"
	}

	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	container := func() string {
		t.Helper()
		return docker("ps", "-aq", "--filter", "label=com.docker.compose.project="+id)
	}
	compose := func(seconds string) string {
		return `services:
  web:
    image: ` + localImage + `
    command: ["sleep", "` + seconds + `"]
    stop_grace_period: 1s
`
	}

	if exec.Command("docker", "image", "inspect", image).Run() != nil {
		docker("pull", image)
	}
	docker("tag", image, localImage)
	t.Cleanup(func() { docker("rmi", localImage) })

	d := NewDockerCompose(repo)
	template := &tmpl.Template{ID: id}
	t.Cleanup(func() { _ = d.Stop(context.Background(), template) })

	writeLab(t, repo, id, compose("3600"))
	require.NoError(t, d.Start(t.Context(), template))
	first := container()
	docker("exec", first, "touch", "/progress")
	stopContainer(t, first)

	require.NoError(t, d.Start(t.Context(), template))
	assert.Equal(t, first, container(), "same container")
	docker("exec", first, "ls", "/progress")

	docker("commit", first, localImage) // same tag, other image
	stopContainer(t, first)
	require.NoError(t, d.Start(t.Context(), template))
	second := container()
	assert.NotEqual(t, first, second, "new container after an image change")

	stopContainer(t, second)
	writeLab(t, repo, id, compose("3601"))
	require.NoError(t, d.Start(t.Context(), template))
	assert.NotEqual(t, second, container(), "new container after a compose change")
}

// TestStartKeepsBuiltLab checks that a stopped lab that builds its image also
// keeps its container: the build must give the same image ID each time.
func TestStartKeepsBuiltLab(t *testing.T) {
	repo := t.TempDir()
	const id = "vt-build-test"
	image := os.Getenv("VT_TEST_IMAGE")
	if image == "" {
		image = "busybox"
	}
	writeLab(t, repo, id, `services:
  web:
    build:
      dockerfile_inline: |
        FROM `+image+`
        RUN echo built > /built
    command: ["sleep", "3600"]
    stop_grace_period: 1s
`)

	container := func() string {
		t.Helper()
		out, err := exec.Command("docker", "ps", "-aq", "--filter", "label=com.docker.compose.project="+id).Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}

	d := NewDockerCompose(repo)
	template := &tmpl.Template{ID: id}
	t.Cleanup(func() {
		_ = d.Stop(context.Background(), template)
		_ = exec.Command("docker", "rmi", id+"-web").Run()
	})

	require.NoError(t, d.Start(t.Context(), template))
	first := container()
	stopContainer(t, first)

	require.NoError(t, d.Start(t.Context(), template))
	assert.Equal(t, first, container())
}
