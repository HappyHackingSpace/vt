package dockercompose

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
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
)

func createDockerCLI() (command.Cli, error) {
	dockerCli, err := command.NewDockerCli()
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

func loadComposeProject(ctx context.Context, template tmpl.Template, templatesPath string) (*types.Project, error) {
	composePath, workingDir, err := tmpl.GetDockerComposePath(template.ID, templatesPath)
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
		bindLoopback(serviceCopy.Ports)
		updatedServices[name] = serviceCopy
	}
	project.Services = updatedServices

	return project, nil
}

// bindLoopback keeps vulnerable labs off the LAN: a port without a host IP
// would be published on all interfaces. An explicit host IP is left as is.
func bindLoopback(ports []types.ServicePortConfig) {
	for i := range ports {
		if ports[i].HostIP == "" {
			ports[i].HostIP = "127.0.0.1"
		}
	}
}

// stepTimeout limits each step of a start (build, create with pull, start), so
// that a large image does not use up the time of the next step.
const stepTimeout = 30 * time.Minute

// settleTime is how long a start waits before it looks for crashed containers.
const settleTime = time.Second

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

func runComposeUp(ctx context.Context, dockerCli command.Cli, project *types.Project) error {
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
			return err
		}

		err := runStep(ctx, "build", func(ctx context.Context) error {
			return composeService.Build(ctx, project, api.BuildOptions{Services: servicesToBuild})
		})
		if err != nil {
			return err
		}
	}

	// Create pulls only the images that are missing locally, and keeps a stopped
	// container whose configuration did not change.
	err := runStep(ctx, "create", func(ctx context.Context) error {
		return composeService.Create(ctx, project, api.CreateOptions{
			Services:      project.ServiceNames(),
			RemoveOrphans: true,
			Recreate:      api.RecreateDiverged,
			Inherit:       true,
			QuietPull:     false,
		})
	})
	if err != nil {
		return err
	}

	err = runStep(ctx, "start", func(ctx context.Context) error {
		return composeService.Start(ctx, project.Name, api.StartOptions{
			Project:  project,
			Attach:   nil,
			Services: project.ServiceNames(),
		})
	})
	if err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(settleTime):
		return nil
	}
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
