// Package dockercompose provides Docker Compose provider implementation for managing vulnerable target environments.
package dockercompose

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docker/cli/cli/command"
	"github.com/docker/compose/v2/pkg/api"
	"github.com/docker/compose/v2/pkg/compose"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/sirupsen/logrus"
)

var (
	_ provider.Provider  = &DockerCompose{}
	_ provider.LogReader = &DockerCompose{}
)

// DockerCompose implements the Provider interface using Docker Compose.
type DockerCompose struct {
	templatesPath string
	// stderr is where a start reports its progress.
	stderr io.Writer
	// flag returns the flag of a lab. Without it, a lab gets no FLAG.
	flag func(templateID string) (string, error)
}

// Option changes how a DockerCompose provider works.
type Option func(*DockerCompose)

// WithFlag gives every lab that starts the value of flag as FLAG: as a build
// argument, and for ${FLAG} and "environment: [FLAG]" in its compose file.
func WithFlag(flag func(templateID string) (string, error)) Option {
	return func(d *DockerCompose) { d.flag = flag }
}

// NewDockerCompose creates a new DockerCompose provider that reads the
// compose files from the templates repository at templatesPath.
func NewDockerCompose(templatesPath string, options ...Option) *DockerCompose {
	d := &DockerCompose{templatesPath: templatesPath, stderr: os.Stderr}
	for _, option := range options {
		option(d)
	}
	return d
}

// Name returns the provider name.
func (d *DockerCompose) Name() string {
	return tmpl.DockerComposeProvider
}

// Start launches the vulnerable target environment using Docker Compose.
//
// When it fails or ctx is canceled, Start removes what it created. It keeps a
// deployment that was there before, and also a volume that was there before,
// because it can hold data of the user. A container that exits with an error
// right after the start is an error too, but the deployment stays for its logs.
// Start waits for the health checks of the containers for up to healthTimeout.
// A lab that is not healthy then still runs, so that is only a warning.
func (d *DockerCompose) Start(ctx context.Context, template *tmpl.Template) error {
	// Compose and the image build write to output and not to the terminal.
	output := newStartOutput(d.stderr)
	defer output.done()
	// Compose logs its warnings with logrus, straight to stderr.
	warnings := logrus.StandardLogger().Out
	logrus.SetOutput(output)
	defer logrus.SetOutput(warnings)
	dockerCli, err := createDockerCLI(command.WithCombinedStreams(output))
	if err != nil {
		return err
	}
	defer closeDockerCLI(dockerCli)

	containers, err := deploymentContainers(ctx, dockerCli, template.ID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(containers, func(c api.ContainerSummary) bool { return c.State == "running" }) {
		return fmt.Errorf("already running: run 'vt stop --id %s' first to reset it", template.ID)
	}

	flag, err := labFlag(template, d.flag)
	if err != nil {
		return err
	}
	if flag != "" {
		output.hide(flag)
	}
	project, err := loadComposeProject(ctx, *template, d.templatesPath, flag)
	if err != nil {
		return err
	}

	volumes, err := compose.NewComposeService(dockerCli).Volumes(ctx, project.Name, api.VolumesOptions{})
	if err != nil {
		return err
	}

	created, err := runComposeUp(ctx, dockerCli, project, output)
	if err != nil && flag != "" {
		err = hiddenError{err, flag}
	}
	if err != nil && ctx.Err() == nil {
		output.done()
		log.Error().Msg("start failed, the last lines of its output:")
		output.printTail()
	}
	// A failed build created nothing, so there is nothing to remove.
	if err != nil && len(containers) == 0 && created {
		output.setStep("removing what the start created")
		// ctx can be canceled already, and the cleanup must still run.
		// shortcut: when a volume was there before, the new ones stay too; remove
		// them by name when that leaves volumes behind in practice.
		downErr := runComposeDown(context.WithoutCancel(ctx), dockerCli, project.Name, len(volumes) == 0)
		return errors.Join(err, downErr)
	}
	if err != nil {
		return err
	}

	containers, err = deploymentContainers(ctx, dockerCli, template.ID)
	if err != nil {
		return err
	}
	if err := crashError(template.ID, containers); err != nil {
		return err
	}
	output.done()
	switch stackHealth(containers) {
	case "unhealthy":
		log.Warn().Msgf("%s runs, but its health check fails: read 'vt logs --id %s'", template.ID, template.ID)
	case "starting":
		log.Warn().Msgf("%s runs, but it is not ready after %s: look at 'vt ps' later", template.ID, healthTimeout)
	}
	return nil
}

// crashError returns an error that names the containers that exited with an
// error code. The containers stay, so that the user can read their logs.
func crashError(templateID string, containers []api.ContainerSummary) error {
	var errs []error
	for _, c := range containers {
		if c.State == "exited" && c.ExitCode != 0 {
			errs = append(errs, fmt.Errorf("service %s exited with code %d: read 'vt logs --id %s', then run 'vt stop --id %s'",
				c.Service, c.ExitCode, templateID, templateID))
		}
	}
	return errors.Join(errs...)
}

// Stop removes the containers, networks and volumes of the deployment.
//
// Stop reads only template.ID and finds the deployment by its Compose project
// name. It does not load the template files, so it also removes a deployment
// whose template was deleted or changed, and one whose containers exited.
// It returns an error when the deployment has no containers, or when vt did not
// start them.
func (d *DockerCompose) Stop(ctx context.Context, template *tmpl.Template) error {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return err
	}
	defer closeDockerCLI(dockerCli)

	containers, err := deploymentContainers(ctx, dockerCli, template.ID)
	if err != nil {
		return err
	}

	// A network or volume without a container is kept: it can belong to a plain
	// "docker compose down", which leaves the data of the user.
	if len(containers) == 0 {
		return fmt.Errorf("deployment not running")
	}

	return runComposeDown(ctx, dockerCli, toProjectName(template.ID), true)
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

// stackHealth summarizes the health checks of the running containers. The worst
// one counts: "unhealthy", then "starting", then "healthy". It is empty when no
// running container has a health check.
func stackHealth(containers []api.ContainerSummary) string {
	for _, health := range []string{"unhealthy", "starting", "healthy"} {
		if slices.ContainsFunc(containers, func(c api.ContainerSummary) bool {
			return c.State == "running" && c.Health == health
		}) {
			return health
		}
	}
	return ""
}

// List returns all vt deployments discovered from Docker, also the ones whose
// containers exited, so that a broken deployment stays visible and can be
// stopped. A Compose project without the vt label belongs to someone else and is
// left out.
func (d *DockerCompose) List(ctx context.Context) ([]provider.ListDeployment, error) {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return nil, err
	}

	defer closeDockerCLI(dockerCli)

	stacks, err := listVTProjects(ctx, dockerCli)
	if err != nil {
		return nil, err
	}

	var deployments []provider.ListDeployment
	for _, stack := range stacks {
		containers, err := getProjectContainers(ctx, dockerCli, stack.Name)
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
			Health:       stackHealth(containers),
			CreatedAt:    time.Unix(created, 0),
			Addresses:    publishedAddresses(containers),
		})
	}

	return deployments, nil
}

// Logs returns the last lines that each container of the deployment printed.
// Like Stop, it does not need the template files.
func (d *DockerCompose) Logs(ctx context.Context, templateID string, lines int) (string, error) {
	dockerCli, err := createDockerCLI()
	if err != nil {
		return "", err
	}
	defer closeDockerCLI(dockerCli)

	containers, err := deploymentContainers(ctx, dockerCli, templateID)
	if err != nil {
		return "", err
	}
	if len(containers) == 0 {
		return "", errors.New("deployment not running")
	}

	var out logLines
	err = compose.NewComposeService(dockerCli).Logs(ctx, toProjectName(templateID), &out,
		api.LogOptions{Tail: strconv.Itoa(lines)})
	return out.text.String(), err
}

// logLines collects the log lines of a deployment. Compose reads the
// containers at the same time, so it needs the lock.
type logLines struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *logLines) Log(container, message string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for line := range strings.SplitSeq(strings.TrimRight(message, "\n"), "\n") {
		l.text.WriteString(container + " | " + line + "\n")
	}
}

func (l *logLines) Err(container, message string) { l.Log(container, message) }

func (l *logLines) Status(string, string) {}

// labFlag returns the flag of the lab. A lab that declares no flag still starts
// when the key cannot be made, without a flag, as it did before vt had flags.
func labFlag(template *tmpl.Template, flagFor func(string) (string, error)) (string, error) {
	if flagFor == nil {
		return "", nil
	}
	flag, err := flagFor(template.ID)
	if err != nil && template.Flag == nil {
		log.Warn().Msgf("%s: starting without a flag: %v", template.ID, err)
		return "", nil
	}
	return flag, err
}
