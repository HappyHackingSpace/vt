package dockercompose

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v2/pkg/api"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBindLoopback(t *testing.T) {
	ports := []types.ServicePortConfig{
		{Target: 80},                                        // "80"
		{Target: 9000, Published: "9099"},                   // "9099:9000"
		{Target: 80, Published: "8080", HostIP: "0.0.0.0"},  // explicit opt-out
		{Target: 80, Published: "8081", HostIP: "10.0.0.5"}, // explicit address
	}

	bindLoopback(ports)

	assert.Equal(t, "127.0.0.1", ports[0].HostIP)
	assert.Equal(t, "127.0.0.1", ports[1].HostIP)
	assert.Equal(t, "0.0.0.0", ports[2].HostIP)
	assert.Equal(t, "10.0.0.5", ports[3].HostIP)
}

// TestLoadComposeProjectBindsLoopback checks the safety rule on the path that
// start uses: after a template is loaded, every published port has a host IP,
// and a port without one is bound to 127.0.0.1.
func TestLoadComposeProjectBindsLoopback(t *testing.T) {
	const id = "vt-fixture"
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
    image: busybox
    ports:
      - "80"
      - "9099:9000"
  db:
    image: busybox
    ports:
      - "10.0.0.5:8081:80"
`), 0o600))

	project, err := loadComposeProject(tmpl.Template{ID: id})
	require.NoError(t, err)

	assert.Equal(t, id, project.Name)
	ports := 0
	for name, service := range project.Services {
		assert.Equal(t, id, service.Labels["vt.template-id"], name)
		for _, port := range service.Ports {
			ports++
			assert.NotEmpty(t, port.HostIP, "%s port %d", name, port.Target)
		}
	}
	assert.Equal(t, 3, ports)
	assert.Equal(t, "127.0.0.1", project.Services["web"].Ports[0].HostIP)
	assert.Equal(t, "10.0.0.5", project.Services["db"].Ports[0].HostIP)
}

func TestStackStatus(t *testing.T) {
	up := api.ContainerSummary{State: "running"}
	down := api.ContainerSummary{State: "exited"}

	assert.Equal(t, "running", stackStatus([]api.ContainerSummary{up, up}))
	assert.Equal(t, "degraded", stackStatus([]api.ContainerSummary{up, down}))
	assert.Equal(t, "exited", stackStatus([]api.ContainerSummary{down, down}))
}

func TestPublishedAddresses(t *testing.T) {
	containers := []api.ContainerSummary{
		{Service: "web", Publishers: api.PortPublishers{
			{URL: "::1", TargetPort: 80, PublishedPort: 32768, Protocol: "tcp"},
			{URL: "127.0.0.1", TargetPort: 80, PublishedPort: 32768, Protocol: "tcp"},
			{URL: "127.0.0.1", TargetPort: 80, PublishedPort: 32768, Protocol: "tcp"}, // duplicate
		}},
		// An exposed port that is not published has no host port.
		{Service: "db", Publishers: api.PortPublishers{{TargetPort: 3306, Protocol: "tcp"}}},
		{Service: "dns", Publishers: api.PortPublishers{
			{URL: "127.0.0.1", TargetPort: 53, PublishedPort: 5353, Protocol: "udp"},
		}},
	}

	assert.Equal(t, []string{
		"127.0.0.1:32768 -> 80/tcp (web)",
		"127.0.0.1:5353 -> 53/udp (dns)",
		"[::1]:32768 -> 80/tcp (web)",
	}, publishedAddresses(containers))

	assert.Empty(t, publishedAddresses(nil))
}
