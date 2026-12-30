package dockercompose

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v2/pkg/api"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBindLoopback(t *testing.T) {
	for hostIP, want := range map[string]string{
		"":          "127.0.0.1",
		"0.0.0.0":   "127.0.0.1",
		"10.0.0.5":  "127.0.0.1",
		"::":        "127.0.0.1",
		"127.0.0.1": "127.0.0.1",
		"127.0.0.2": "127.0.0.2",
		"::1":       "::1",
	} {
		ports := bindLoopback([]types.ServicePortConfig{{Target: 80, Published: "8080", HostIP: hostIP}})
		require.Len(t, ports, 1)
		assert.Equal(t, want, ports[0].HostIP, "%q", hostIP)
	}
}

// loadFixture writes a template with the given compose file and loads it on the
// path that start uses. It returns the project and the logged warnings.
func loadFixture(t *testing.T, compose string) (*types.Project, string) {
	t.Helper()
	const id = "vt-fixture"
	repo := t.TempDir()
	dir := filepath.Join(repo, "labs", id)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(`id: vt-fixture
info: {name: Fixture, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker-compose.yaml"), []byte(compose), 0o600))
	if strings.Contains(compose, "./link") {
		symlink(t, "/", filepath.Join(dir, "link"))
	}

	var logs bytes.Buffer
	old := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = old })

	project, err := loadComposeProject(t.Context(), tmpl.Template{ID: id}, repo, "")
	require.NoError(t, err)
	return project, logs.String()
}

// TestLoadComposeProjectUsesTheLoadedTemplate checks that start runs the files
// of the template that the user saw, without a second search for its ID.
func TestLoadComposeProjectUsesTheLoadedTemplate(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "lab.yaml"), []byte("services: {web: {image: busybox}}"), 0o600))
	project, err := loadComposeProject(t.Context(), tmpl.Template{
		ID: "vt-x", Dir: dir, Providers: map[string]tmpl.ProviderConfig{tmpl.DockerComposeProvider: {Path: "lab.yaml"}},
	}, t.TempDir(), "")
	require.NoError(t, err)
	assert.Equal(t, []string{"web"}, project.ServiceNames())
}

// TestLoadComposeProjectGivesTheFlagToEveryBuild checks the upstream behaviour
// of the XBOW benchmarks, which build with "--build-arg FLAG=...": a Dockerfile
// reads ARG FLAG also when its service lists no build argument.
func TestLoadComposeProjectGivesTheFlagToEveryBuild(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "lab.yaml"), []byte(`services:
  web:
    build: ./app
  api:
    build:
      context: ./api
      args: {FLAG: chosen-by-the-template, OTHER: x}
  db:
    image: busybox
`), 0o600))
	template := tmpl.Template{
		ID: "vt-x", Dir: dir, Providers: map[string]tmpl.ProviderConfig{tmpl.DockerComposeProvider: {Path: "lab.yaml"}},
	}

	project, err := loadComposeProject(t.Context(), template, t.TempDir(), "FLAG{0123}")
	require.NoError(t, err)
	require.NotNil(t, project.Services["web"].Build.Args["FLAG"])
	assert.Equal(t, "FLAG{0123}", *project.Services["web"].Build.Args["FLAG"])
	assert.Equal(t, "FLAG{0123}", *project.Services["api"].Build.Args["FLAG"], "the derived flag wins over the template's own")
	assert.Equal(t, "x", *project.Services["api"].Build.Args["OTHER"])
	assert.Nil(t, project.Services["db"].Build, "a service that builds nothing gets no build")

	project, err = loadComposeProject(t.Context(), template, t.TempDir(), "")
	require.NoError(t, err)
	assert.NotContains(t, project.Services["web"].Build.Args, "FLAG")
}

// TestLoadComposeProjectGivesTheFlag checks the three ways a lab reads FLAG: a
// build argument without a value, an environment entry without a value, and
// ${FLAG}. A FLAG of the user's shell never reaches a lab.
func TestLoadComposeProjectGivesTheFlag(t *testing.T) {
	t.Setenv("FLAG", "from-the-shell")
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "lab.yaml"), []byte(`services:
  web:
    build:
      context: .
      args: [FLAG]
    environment:
      - FLAG
      - BANNER=${FLAG:-none}
`), 0o600))
	template := tmpl.Template{
		ID: "vt-x", Dir: dir, Providers: map[string]tmpl.ProviderConfig{tmpl.DockerComposeProvider: {Path: "lab.yaml"}},
	}

	project, err := loadComposeProject(t.Context(), template, t.TempDir(), "FLAG{0123}")
	require.NoError(t, err)
	assert.Equal(t, "FLAG{0123}", project.Environment["FLAG"])
	web := project.Services["web"]
	require.NotNil(t, web.Environment["FLAG"])
	assert.Equal(t, "FLAG{0123}", *web.Environment["FLAG"])
	assert.Equal(t, "FLAG{0123}", *web.Environment["BANNER"])
	require.NotNil(t, web.Build.Args["FLAG"])
	assert.Equal(t, "FLAG{0123}", *web.Build.Args["FLAG"])

	project, err = loadComposeProject(t.Context(), template, t.TempDir(), "")
	require.NoError(t, err)
	assert.NotContains(t, project.Environment, "FLAG")
	assert.Equal(t, "none", *project.Services["web"].Environment["BANNER"])
	if value := project.Services["web"].Environment["FLAG"]; value != nil {
		assert.NotEqual(t, "from-the-shell", *value)
	}
}

// TestLoadComposeProjectBindsLoopback checks the safety rule on the path that
// start uses: no published port of a template is reachable from the network.
func TestLoadComposeProjectBindsLoopback(t *testing.T) {
	project, logs := loadFixture(t, `services:
  web:
    image: busybox
    ports:
      - "80"
      - "9099:9000"
      - "0.0.0.0:9443:443"
      - "[::]:9443:443"
  db:
    image: busybox
    ports:
      - "10.0.0.5:8081:80"
`)

	assert.Equal(t, "vt-fixture", project.Name)
	for name, service := range project.Services {
		assert.Equal(t, "vt-fixture", service.Labels["vt.template-id"], name)
		for _, port := range service.Ports {
			assert.Equal(t, "127.0.0.1", port.HostIP, "%s port %d", name, port.Target)
		}
	}
	assert.Len(t, project.Services["web"].Ports, 3, "the IPv4 and IPv6 entry of one port become one")
	assert.Len(t, project.Services["db"].Ports, 1)
	assert.Empty(t, logs)
}

// TestLoadComposeProjectWarnsAboutHostAccess checks that the user learns when a
// lab can reach the host, and that a lab which stays in its container is quiet.
func TestLoadComposeProjectWarnsAboutHostAccess(t *testing.T) {
	root := "/"
	if runtime.GOOS == "windows" { // where Compose looks for / in the lab
		root = "C:/"
	}
	for config, want := range map[string]string{
		"privileged: true":     "privileged",
		"network_mode: host":   "host network",
		"pid: host":            "processes of the host",
		"use_api_socket: true": "control Docker",
		`volumes: ["/var/run/docker.sock:/var/run/docker.sock:ro"]`: "control Docker",
		`volumes: ["/:/host"]`:    "mounts / from the host",
		`volumes: ["../:/up"]`:    "/labs from the host",
		`volumes: ["./link:/l"]`:  "/link from the host",
		`volumes: ["./data:/d"]`:  "",
		`volumes: [".:/d"]`:       "",
		`volumes: ["/anonymous"]`: "",

		"build: {context: ., ssh: [default]}":                                           "SSH agent or keys",
		"build: {context: ., secrets: [token]}\nsecrets: {token: {environment: TOKEN}}": "a secret from the host",
		"build: {context: " + root + "}":                                                "builds from " + root + " on the host",
		"build: {context: ../}":                                                         "/labs on the host",
		"build: {context: .}":                                                           "",
		"build: {context: ./app}":                                                       "",
		"build: {context: https://github.com/example/lab.git}":                          "",
	} {
		t.Run(config, func(t *testing.T) {
			_, logs := loadFixture(t, "services:\n  web:\n    image: busybox\n    "+config+"\n")
			if want == "" {
				assert.Empty(t, logs)
				return
			}
			assert.Contains(t, filepath.ToSlash(logs), want)
			assert.Contains(t, logs, "web")
		})
	}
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

// symlink makes a symbolic link, or skips the test where this user cannot make
// one: Windows allows it only to an administrator or in developer mode.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("cannot make a symbolic link: %v", err)
	}
	require.NoError(t, err)
}

// TestLoadComposeProjectHidesTheFlag checks that the flag never reaches an error
// or a warning when a template puts it where Compose quotes it.
func TestLoadComposeProjectHidesTheFlag(t *testing.T) {
	const secret = "FLAG{0123456789abcdef}"
	load := func(compose string) (string, error) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "lab.yaml"), []byte(compose), 0o600))
		template := tmpl.Template{
			ID: "vt-x", Dir: dir, Providers: map[string]tmpl.ProviderConfig{tmpl.DockerComposeProvider: {Path: "lab.yaml"}},
		}
		var logs bytes.Buffer
		old := log.Logger
		log.Logger = zerolog.New(&logs)
		t.Cleanup(func() { log.Logger = old })
		_, err := loadComposeProject(t.Context(), template, t.TempDir(), secret)
		return logs.String(), err
	}

	_, err := load("services:\n  web:\n    image: busybox\n    ports: [\"${FLAG}:80\"]\n")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "0123456789abcdef")

	logs, err := load("services:\n  web:\n    image: busybox\n    volumes: [\"/opt/${FLAG}:/flag\"]\n")
	require.NoError(t, err)
	assert.Contains(t, logs, "from the host")
	assert.NotContains(t, logs, "0123456789abcdef")
}

// TestLabFlag checks that only a lab that declares a flag needs the flag key.
func TestLabFlag(t *testing.T) {
	broken := func(string) (string, error) { return "", errors.New("no key") }

	flag, err := labFlag(&tmpl.Template{ID: "vt-plain"}, broken)
	require.NoError(t, err)
	assert.Empty(t, flag)

	_, err = labFlag(&tmpl.Template{ID: "vt-flagged", Flag: &tmpl.Flag{Location: "/flag"}}, broken)
	require.Error(t, err)

	flag, err = labFlag(&tmpl.Template{ID: "vt-plain"}, func(id string) (string, error) { return "FLAG{" + id + "}", nil })
	require.NoError(t, err)
	assert.Equal(t, "FLAG{vt-plain}", flag)

	flag, err = labFlag(&tmpl.Template{ID: "vt-plain"}, nil)
	require.NoError(t, err)
	assert.Empty(t, flag)
}
