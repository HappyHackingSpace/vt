package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	templ "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

func (c *CLI) newInspectCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "inspect [ID]",
		Aliases: []string{"info"},
		Args:    cobra.MaximumNArgs(1),
		PreRunE: optionalID,
		Short:   "Show the details and the status of a template or playbook",
		Long: `Show the details of a template or playbook.

The details of a template start with its status: the status that "vt ps"
shows, "stopped" when the template has no deployment, or "unknown" when
Docker does not answer. A playbook has no status.

Without an ID, inspect lists the deployments.`,
		Example: `  vt inspect vt-juice-shop
  vt inspect --id vt-juice-shop    # the same
  vt inspect --id vt-pb-0001
  vt inspect                       # list the deployments`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !cmd.Flags().Changed("id") {
				return c.listForID(cmd.Context(), "to see the details of a lab, run: vt inspect --id")
			}
			templateID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}

			if template, err := templ.GetByID(c.app.Templates, templateID); err == nil {
				style := ui.NewStyle(os.Stdout)
				fields := append(paintStatus(style, c.statusFields(cmd.Context(), templateID)), template.Fields()...)
				fmt.Println(ui.DetailsWidth(style, ui.Width(os.Stdout), fields...))
				return nil
			}

			if pb, err := templ.GetPlaybookByID(c.app.Playbooks, templateID); err == nil {
				fmt.Println(ui.DetailsWidth(ui.NewStyle(os.Stdout), ui.Width(os.Stdout), pb.Fields()...))
				return nil
			}

			return fmt.Errorf("'%s' not found as a template or playbook", templateID)
		},
	}
	cmd.Flags().String("id", "", "Specify a template or playbook ID, list the deployments without it")
	completeID := func(cmd *cobra.Command, toComplete string) []cobra.Completion {
		return append(c.completeTemplateID(cmd, toComplete), c.completePlaybookID(cmd, toComplete)...)
	}
	completeFlag(cmd, "id", completeID)
	completeIDArg(cmd, completeID)
	return cmd
}

// paintStatus colors the status rows of the details: the status by how the lab
// does, the health by how bad it is, and the part of an address to copy. Without
// color the rows stay as they are.
func paintStatus(style ui.Style, fields [][2]string) [][2]string {
	for i, field := range fields {
		switch field[0] {
		case "Status":
			fields[i][1] = style.Status(field[1])
		case "Health":
			fields[i][1] = style.Level(field[1])
		case "Address":
			lines := strings.Split(field[1], "\n")
			for j, line := range lines {
				lines[j] = style.Address(line)
			}
			fields[i][1] = strings.Join(lines, "\n")
		}
	}
	return fields
}

// statusFields returns the status of the template with the given ID, as the
// first rows of its details. A template without a deployment is "stopped". When
// a provider does not answer, the status is "unknown" and a warning says why:
// the details of the template do not need Docker.
func (c *CLI) statusFields(ctx context.Context, id string) [][2]string {
	deployments, err := c.deployments(ctx)
	i := slices.IndexFunc(deployments, func(d provider.ListDeployment) bool { return d.TemplateID == id })
	switch {
	case i >= 0:
		return deploymentFields(deployments[i])
	case err != nil:
		log.Warn().Msgf("vt cannot read the status of %s: %v", id, err)
		return [][2]string{{"Status", "unknown"}}
	default:
		return [][2]string{{"Status", "stopped"}}
	}
}
