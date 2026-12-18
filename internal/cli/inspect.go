package cli

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	templ "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

func (c *CLI) newInspectCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "inspect",
		Aliases: []string{"info"},
		Args:    cobra.NoArgs,
		PreRunE: optionalID,
		Short:   "Show the details and the status of a template or playbook",
		Long: `Show the details of a template or playbook.

The details of a template start with its status: the status that "vt ps"
shows, "stopped" when the template has no deployment, or "unknown" when
Docker does not answer. A playbook has no status.

Without --id, inspect lists the deployments.`,
		Example: `  vt inspect --id vt-juice-shop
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
				fields := append(c.statusFields(cmd.Context(), templateID), template.Fields()...)
				fmt.Println(ui.DetailsWidth(ui.NewStyle(os.Stdout), ui.Width(os.Stdout), fields...))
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
	completeFlag(cmd, "id", func(cmd *cobra.Command, toComplete string) []cobra.Completion {
		return append(c.completeTemplateID(cmd, toComplete), c.completePlaybookID(cmd, toComplete)...)
	})
	return cmd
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
