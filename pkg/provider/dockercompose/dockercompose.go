// Package dockercompose provides Docker Compose provider implementation for managing vulnerable target environments.
package dockercompose

import (
	"fmt"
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
	return "docker-compose"
}

// isRunning checks if a template's containers are currently running via Docker API.
func (d *DockerCompose) isRunning(template *tmpl.Template) (bool, error) {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return false, err
	}

	projectName := toProjectName(template.ID)
	containers, err := getProjectContainers(dockerCli, projectName)
	if err != nil {
		return false, err
	}

	if len(containers) == 0 {
		return false, nil
	}

	for _, c := range containers {
		if c.State == "running" {
			return true, nil
		}
	}

	return false, nil
}

// Start launches the vulnerable target environment using Docker Compose.
func (d *DockerCompose) Start(template *tmpl.Template) error {
	running, _ := d.isRunning(template) //nolint:errcheck
	if running {
		return fmt.Errorf("already running: run 'vt stop --id %s' first to reset it", template.ID)
	}

	dockerCli, err := createDockerCLI()
	if err != nil {
		return err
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
// It returns an error when the deployment has no containers.
func (d *DockerCompose) Stop(template *tmpl.Template) error {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return err
	}

	projectName := toProjectName(template.ID)
	containers, err := getProjectContainers(dockerCli, projectName)
	if err != nil {
		return err
	}

	// shortcut: a deployment with a network or volume but no container is
	// reported as not running and stays; remove it by label when start gets
	// rollback on failure.
	if len(containers) == 0 {
		return fmt.Errorf("deployment not running")
	}

	return runComposeDown(dockerCli, projectName)
}

// Status returns status the vulnerable target environment using Docker Compose.
func (d *DockerCompose) Status(template *tmpl.Template) (string, error) {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return "unknown", err
	}

	project, err := loadComposeProject(*template)
	if err != nil {
		return "unknown", err
	}

	running, err := runComposeStats(dockerCli, project)
	if err != nil {
		return "unknown", err
	}

	if !running {
		return "unknown", err
	}

	return "running", err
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
// stopped.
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
		// Get container details for template ID label and created time
		containers, err := getProjectContainers(dockerCli, stack.Name)
		if err != nil {
			continue
		}

		// Read template ID from container label (most reliable)
		// Falls back to project name conversion for older containers
		templateID := toTemplateID(stack.Name)
		for _, c := range containers {
			if id, ok := c.Labels["vt.template-id"]; ok {
				templateID = id
				break
			}
		}

		status := stack.Status
		var createdAt time.Time
		if len(containers) > 0 {
			// Use earliest container creation time
			createdAt = time.Unix(containers[0].Created, 0)
			for _, c := range containers[1:] {
				t := time.Unix(c.Created, 0)
				if t.Before(createdAt) {
					createdAt = t
				}
			}

			status = stackStatus(containers)
		}

		deployments = append(deployments, provider.ListDeployment{
			ProviderName: d.Name(),
			TemplateID:   templateID,
			Status:       status,
			CreatedAt:    createdAt,
		})
	}

	return deployments, nil
}
