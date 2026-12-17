// Package dockercompose provides Docker Compose provider implementation for managing vulnerable target environments.
package dockercompose

import (
	"fmt"
	"slices"
	"time"

	"github.com/docker/compose/v2/pkg/api"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
)

var _ provider.Provider = &DockerCompose{}

// DockerCompose implements the Provider interface using Docker Compose.
type DockerCompose struct{}

// NewDockerCompose creates a new DockerCompose provider.
func NewDockerCompose() *DockerCompose {
	return &DockerCompose{}
}

// Name returns the provider name.
func (d *DockerCompose) Name() string {
	return tmpl.DockerComposeProvider
}

// Start launches the vulnerable target environment using Docker Compose.
func (d *DockerCompose) Start(template *tmpl.Template) error {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return err
	}

	containers, err := deploymentContainers(dockerCli, template.ID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(containers, func(c api.ContainerSummary) bool { return c.State == "running" }) {
		return fmt.Errorf("already running: run 'vt stop --id %s' first to reset it", template.ID)
	}

	project, err := loadComposeProject(*template)
	if err != nil {
		return err
	}

	return runComposeUp(dockerCli, project)
}

// Stop removes the containers, networks and volumes of the deployment.
//
// Stop reads only template.ID and finds the deployment by its Compose project
// name. It does not load the template files, so it also removes a deployment
// whose template was deleted or changed, and one whose containers exited.
// It returns an error when the deployment has no containers, or when vt did not
// start them.
func (d *DockerCompose) Stop(template *tmpl.Template) error {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return err
	}

	containers, err := deploymentContainers(dockerCli, template.ID)
	if err != nil {
		return err
	}

	// shortcut: a deployment with a network or volume but no container is
	// reported as not running and stays; remove it by label when start gets
	// rollback on failure.
	if len(containers) == 0 {
		return fmt.Errorf("deployment not running")
	}

	return runComposeDown(dockerCli, toProjectName(template.ID))
}

// stackStatus summarizes the container states of one deployment: "running"
// when every container runs, "exited" when none does, "degraded" otherwise.
func stackStatus(containers []api.ContainerSummary) string {
	running := 0
	for _, c := range containers {
		if c.State == "running" {
			running++
		}
	}

	switch running {
	case len(containers):
		return "running"
	case 0:
		return "exited"
	default:
		return "degraded"
	}
}

// List returns all vt deployments discovered from Docker, also the ones whose
// containers exited, so that a broken deployment stays visible and can be
// stopped. A Compose project without the vt label belongs to someone else and is
// left out.
func (d *DockerCompose) List() ([]provider.ListDeployment, error) {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return nil, err
	}

	stacks, err := listVTProjects(dockerCli)
	if err != nil {
		return nil, err
	}

	var deployments []provider.ListDeployment
	for _, stack := range stacks {
		containers, err := getProjectContainers(dockerCli, stack.Name)
		if err != nil {
			return nil, err
		}

		i := slices.IndexFunc(containers, func(c api.ContainerSummary) bool { return c.Labels[templateIDLabel] != "" })
		if i < 0 {
			continue
		}

		created := containers[0].Created
		for _, c := range containers[1:] {
			created = min(created, c.Created)
		}

		deployments = append(deployments, provider.ListDeployment{
			ProviderName: d.Name(),
			TemplateID:   containers[i].Labels[templateIDLabel],
			Status:       stackStatus(containers),
			CreatedAt:    time.Unix(created, 0),
			Addresses:    publishedAddresses(containers),
		})
	}

	return deployments, nil
}
