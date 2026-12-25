package dockercompose

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/compose/v2/pkg/api"
	"github.com/docker/compose/v2/pkg/compose"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
)

func createDockerCLI(options ...command.CLIOption) (command.Cli, error) {
	dockerCli, err := command.NewDockerCli(options...)
	if err != nil {
		return nil, err
	}

	opts := flags.NewClientOptions()
	err = dockerCli.Initialize(opts)
	if err != nil {
		return nil, err
	}

	return dockerCli, nil
}

// closeDockerCLI closes the connection to Docker. Each call of the provider
// opens a connection of its own: the screen lists the deployments every few
// seconds, and a playbook starts one lab after the other.
func closeDockerCLI(dockerCli command.Cli) {
	if err := dockerCli.Client().Close(); err != nil {
		log.Debug().Err(err).Msg("cannot close the connection to Docker")
	}
}

// loadComposeProject reads the compose file of template. A flag that is not
// empty is FLAG for the interpolation, and a build argument of every service
// that builds. The rest of the environment stays out: a variable of the user's
// shell must not change a lab.
func loadComposeProject(ctx context.Context, template tmpl.Template, templatesPath, flag string) (*types.Project, error) {
	findCompose := template.DockerComposePath
	if template.Dir == "" {
		findCompose = func() (string, string, error) { return tmpl.GetDockerComposePath(template.ID, templatesPath) }
	}
	composePath, workingDir, err := findCompose()
	if err != nil {
		return nil, err
	}

	projectName := toProjectName(template.ID)

	configDetails := types.ConfigDetails{
		WorkingDir: workingDir,
		ConfigFiles: []types.ConfigFile{
			{
				Filename: composePath,
			},
		},
		Environment: map[string]string{
			"COMPOSE_PROJECT_NAME": projectName,
		},
	}
	if flag != "" {
		configDetails.Environment["FLAG"] = flag
	}

	project, err := loader.LoadWithContext(
		ctx,
		configDetails,
		func(options *loader.Options) {
			options.SkipValidation = false
			options.SkipInterpolation = false
			options.SetProjectName(projectName, true)
			options.ResolvePaths = true
		},
	)
	if err != nil {
		if flag != "" {
			// A FLAG that Compose rejects, for example in a port, is quoted in the error.
			err = hiddenError{err, flag}
		}
		return nil, err
	}

	updatedServices := make(types.Services, len(project.Services))
	for name, service := range project.Services {
		serviceCopy := service
		if serviceCopy.Labels == nil {
			serviceCopy.Labels = make(map[string]string)
		}
		serviceCopy.Labels["com.docker.compose.project"] = projectName
		serviceCopy.Labels["com.docker.compose.service"] = name
		serviceCopy.Labels["com.docker.compose.project.working_dir"] = workingDir
		serviceCopy.Labels["com.docker.compose.project.config_files"] = composePath
		serviceCopy.Labels["com.docker.compose.config-hash"] = name
		serviceCopy.Labels["com.docker.compose.oneoff"] = "False"
		serviceCopy.Labels[templateIDLabel] = template.ID
		// Compose records the image ID here to notice a rebuilt or updated image.
		// It drops the ID without an error when the map is nil.
		serviceCopy.CustomLabels = types.Labels{}
		serviceCopy.Ports = bindLoopback(serviceCopy.Ports)
		if flag != "" && serviceCopy.Build != nil {
			// The XBOW benchmarks build with "--build-arg FLAG=...", which reaches a
			// Dockerfile also when its service lists no build argument. A FLAG of
			// the template's own would hide a flag that vt submit never accepts.
			if serviceCopy.Build.Args == nil {
				serviceCopy.Build.Args = types.MappingWithEquals{}
			}
			serviceCopy.Build.Args["FLAG"] = &flag
		}
		updatedServices[name] = serviceCopy
	}
	project.Services = updatedServices

	for _, name := range slices.Sorted(maps.Keys(project.Services)) {
		for _, access := range hostAccess(project.Services[name], workingDir) {
			warning := fmt.Sprintf("%s: service %s %s", template.ID, name, access)
			if flag != "" {
				warning = strings.ReplaceAll(warning, flag, hiddenFlag)
			}
			log.Warn().Msg(warning)
		}
	}

	return project, nil
}

// bindLoopback keeps vulnerable labs off the network: it publishes every port on
// 127.0.0.1, also when the template names another address. A loopback address
// stays as it is. Entries that become equal, such as the IPv4 and the IPv6 one
// of the same port, are merged, because Docker cannot bind a port twice.
func bindLoopback(ports []types.ServicePortConfig) []types.ServicePortConfig {
	var bound []types.ServicePortConfig
	for _, port := range ports {
		if !net.ParseIP(port.HostIP).IsLoopback() {
			port.HostIP = "127.0.0.1"
		}
		if port.Published != "" && slices.ContainsFunc(bound, func(p types.ServicePortConfig) bool {
			return p.HostIP == port.HostIP && p.Published == port.Published && p.Target == port.Target && p.Protocol == port.Protocol
		}) {
			continue
		}
		bound = append(bound, port)
	}
	return bound
}

// hostAccess says how a service or its build can reach the host, one entry for
// each way. The lab still starts: some vulnerabilities need this access.
func hostAccess(service types.ServiceConfig, workingDir string) []string {
	var found []string
	if service.Privileged {
		found = append(found, "is privileged and can control the host")
	}
	if service.NetworkMode == "host" {
		found = append(found, "uses the host network, so your network can reach its ports")
	}
	if service.Pid == "host" {
		found = append(found, "sees the processes of the host")
	}
	if service.UseAPISocket {
		found = append(found, "can control Docker and with it the host")
	}
	for _, volume := range service.Volumes {
		if volume.Type != types.VolumeTypeBind {
			continue
		}
		if filepath.Base(volume.Source) == "docker.sock" {
			found = append(found, "can control Docker and with it the host")
		} else if !isInside(workingDir, volume.Source) {
			found = append(found, fmt.Sprintf("mounts %s from the host", volume.Source))
		}
	}
	// The build runs before the container exists, with what the host gives it.
	if build := service.Build; build != nil {
		if len(build.SSH) > 0 {
			found = append(found, "gives its build your SSH agent or keys")
		}
		if len(build.Secrets) > 0 {
			found = append(found, "gives its build a secret from the host")
		}
		// A context that is not a path, such as a Git URL, reads nothing from the host.
		if filepath.IsAbs(build.Context) && !isInside(workingDir, build.Context) {
			found = append(found, fmt.Sprintf("builds from %s on the host", build.Context))
		}
	}
	return found
}

// isInside reports whether path is in dir after links are followed. Docker
// creates a missing path, so that one is compared as it is written.
func isInside(dir, path string) bool {
	realDir, dirErr := filepath.EvalSymlinks(dir)
	realPath, pathErr := filepath.EvalSymlinks(path)
	if dirErr == nil && pathErr == nil {
		dir, path = realDir, realPath
	}
	relative, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(relative)
}

// stepTimeout limits each step of a start (build, create with pull, start), so
// that a large image does not use up the time of the next step.
const stepTimeout = 30 * time.Minute

// settleTime is how long a start waits before it looks for crashed containers.
const settleTime = time.Second

// healthTimeout is how long a start waits for the health checks of a lab.
const healthTimeout = 2 * time.Minute

// runStep runs one step of a start with its own time limit.
func runStep(ctx context.Context, name string, step func(ctx context.Context) error) error {
	stepCtx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()

	err := step(stepCtx)
	if err != nil && ctx.Err() == nil && errors.Is(stepCtx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s took longer than %s: %w", name, stepTimeout, err)
	}
	return err
}

// runComposeUp builds, creates and starts the project. created reports whether
// it reached the step that creates networks, volumes and containers.
func runComposeUp(ctx context.Context, dockerCli command.Cli, project *types.Project, output *startOutput) (created bool, err error) {
	composeService := compose.NewComposeService(dockerCli)

	servicesToBuild := []string{}
	for name, service := range project.Services {
		if service.Build != nil {
			servicesToBuild = append(servicesToBuild, name)
		}
	}

	if len(servicesToBuild) > 0 {
		// The default attestation holds a timestamp: an unchanged build would get
		// a new image ID, and Create would replace the container. The variable
		// also works without the buildx plugin, where Compose v2.40.3 mixes up
		// BuildOptions.Provenance.
		if err := os.Setenv("BUILDX_NO_DEFAULT_ATTESTATIONS", "1"); err != nil {
			return false, err
		}

		output.setStep("building images")
		restore, err := output.captureStdout()
		if err != nil {
			return false, err
		}
		err = runStep(ctx, "build", func(ctx context.Context) error {
			return composeService.Build(ctx, project, api.BuildOptions{Services: servicesToBuild, Progress: "plain"})
		})
		restore()
		if err != nil {
			return false, err
		}
	}

	// Create pulls only the images that are missing locally, and keeps a stopped
	// container whose configuration did not change.
	output.setStep("pulling images and creating containers")
	err = runStep(ctx, "create", func(ctx context.Context) error {
		return composeService.Create(ctx, project, api.CreateOptions{
			Services:      project.ServiceNames(),
			RemoveOrphans: true,
			Recreate:      api.RecreateDiverged,
			Inherit:       true,
			QuietPull:     false,
		})
	})
	if err != nil {
		return true, err
	}

	output.setStep("starting containers")
	err = runStep(ctx, "start", func(ctx context.Context) error {
		return composeService.Start(ctx, project.Name, api.StartOptions{
			Project:  project,
			Attach:   nil,
			Services: project.ServiceNames(),
		})
	})
	if err != nil {
		return true, err
	}

	return true, waitHealthy(ctx, output, func() ([]api.ContainerSummary, error) {
		return getProjectContainers(ctx, dockerCli, project.Name)
	})
}

// waitHealthy waits settleTime, and then until no health check of the
// containers is in its starting phase, a container crashed or healthTimeout is
// over. The only error is a canceled ctx: the caller judges the containers.
func waitHealthy(ctx context.Context, output *startOutput, list func() ([]api.ContainerSummary, error)) error {
	announced := false
	for deadline := time.Now().Add(healthTimeout); time.Now().Before(deadline); {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(settleTime):
		}
		containers, err := list()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || stackHealth(containers) != "starting" || crashError("", containers) != nil {
			return nil
		}
		if !announced {
			output.setStep("waiting until the lab is healthy")
			announced = true
		}
	}
	return nil
}

// runComposeDown removes a project by name. Compose rebuilds the project from
// the labels of its resources, so the compose file is not needed.
func runComposeDown(ctx context.Context, dockerCli command.Cli, projectName string, volumes bool) error {
	composeService := compose.NewComposeService(dockerCli)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	return composeService.Down(ctx, projectName, api.DownOptions{
		RemoveOrphans: true,
		Volumes:       volumes,
	})
}

const (
	vtProjectPrefix = "vt-"

	// templateIDLabel marks a container that vt started.
	templateIDLabel = "vt.template-id"
)

// toProjectName converts a template ID to a Docker Compose project name.
// Strips "vt-" prefix if present, then prepends "vt-":
//   - "vt-xbow-034" → "vt-xbow-034"
//   - "mytemplate"   → "vt-mytemplate"
func toProjectName(templateID string) string {
	return vtProjectPrefix + strings.TrimPrefix(templateID, vtProjectPrefix)
}

// listVTProjects lists the Compose projects whose name starts with vt-.
func listVTProjects(ctx context.Context, dockerCli command.Cli) ([]api.Stack, error) {
	composeService := compose.NewComposeService(dockerCli)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	stacks, err := composeService.List(ctx, api.ListOptions{All: true})
	if err != nil {
		return nil, err
	}

	var vtStacks []api.Stack
	for _, stack := range stacks {
		if strings.HasPrefix(stack.Name, vtProjectPrefix) {
			vtStacks = append(vtStacks, stack)
		}
	}

	return vtStacks, nil
}

// getProjectContainers returns container details for a given project name.
func getProjectContainers(ctx context.Context, dockerCli command.Cli, projectName string) ([]api.ContainerSummary, error) {
	composeService := compose.NewComposeService(dockerCli)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	return composeService.Ps(ctx, projectName, api.PsOptions{All: true})
}

// deploymentContainers returns the containers of the deployment of templateID, or
// none when it is not deployed. It is an error when the Compose project with
// that name belongs to someone else: start and stop would remove its containers.
func deploymentContainers(ctx context.Context, dockerCli command.Cli, templateID string) ([]api.ContainerSummary, error) {
	projectName := toProjectName(templateID)
	containers, err := getProjectContainers(ctx, dockerCli, projectName)
	if err != nil {
		return nil, err
	}
	for _, c := range containers {
		if c.Labels[templateIDLabel] != templateID {
			return nil, fmt.Errorf("compose project %s was not started by vt for template %s", projectName, templateID)
		}
	}
	return containers, nil
}

// publishedAddresses returns where the containers listen on the host, sorted,
// one entry for each published port:
//
//	127.0.0.1:32768 -> 80/tcp (web)
//
// A port that is exposed but not published has no host port and is left out.
func publishedAddresses(containers []api.ContainerSummary) []string {
	var addresses []string
	for _, c := range containers {
		for _, p := range c.Publishers {
			if p.PublishedPort == 0 {
				continue
			}
			addresses = append(addresses, fmt.Sprintf("%s -> %d/%s (%s)",
				net.JoinHostPort(p.URL, strconv.Itoa(p.PublishedPort)), p.TargetPort, p.Protocol, c.Service))
		}
	}

	slices.Sort(addresses)
	return slices.Compact(addresses)
}
