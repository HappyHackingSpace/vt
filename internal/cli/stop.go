package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newStopCommand creates the stop command.
func (c *CLI) newStopCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "stop [ID]",
		Args:    cobra.MaximumNArgs(1),
		PreRunE: requireTarget,
		Short:   "Stop vulnerable environments and delete their data",
		Example: `  vt stop vt-juice-shop
  vt stop --id vt-juice-shop      # the same
  vt stop --tags sqli --dry-run   # lists what it would stop and stops nothing
  vt stop --tags sqli --yes`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			providerName, err := cmd.Flags().GetString("provider")
			if err != nil {
				return err
			}

			templateID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			prov, ok := c.app.GetProvider(providerName)
			if !ok {
				return fmt.Errorf("provider %s not found", providerName)
			}

			// Stop needs only the ID: a lab must stay stoppable after its
			// template is deleted or changed.
			stop := func(id string) error {
				if err := prov.Stop(cmd.Context(), &tmpl.Template{ID: id}); err != nil {
					return err
				}
				log.Info().Msgf("%s template stopped on %s", id, providerName)
				return nil
			}
			if templateID != "" {
				dryRun, err := cmd.Flags().GetBool("dry-run")
				if err != nil {
					return err
				}
				if dryRun {
					printPlan(cmd.OutOrStdout(), "stop", []tmpl.Template{{ID: templateID}}, nil)
					dryRunNote("stop", 1, 0)
					return nil
				}
				return stop(templateID)
			}

			ids, err := c.idsToStop(cmd, prov)
			if err != nil {
				return err
			}
			return forEachTemplate(cmd.Context(), "stop", ids, stop)
		},
	}

	cmd.Flags().StringP("provider", "p", tmpl.DockerComposeProvider,
		fmt.Sprintf("Specify the provider for building a vulnerable environment (%s)",
			strings.Join(c.providerNames(), ", ")))

	addTargetFlags(cmd)
	completeFlag(cmd, "id", c.completeDeployedID)
	completeIDArg(cmd, c.completeDeployedID)
	completeFlag(cmd, "tags", c.completeTags)
	completeFlag(cmd, "provider", c.completeProvider)

	return cmd
}

// idsToStop returns the deployed templates that have one of the --tags, sorted
// by ID. With --dry-run, or with more than one template and no --yes, it prints
// the templates as a table and returns no ID.
func (c *CLI) idsToStop(cmd *cobra.Command, prov provider.Provider) ([]string, error) {
	tags, err := targetTags(cmd)
	if err != nil {
		return nil, err
	}
	// Only a template knows its tags.
	if err := c.app.LoadTemplates(cmd.Context()); err != nil {
		return nil, err
	}
	deployments, err := prov.List(cmd.Context())
	if err != nil {
		return nil, err
	}
	matched := slices.DeleteFunc(tmpl.GetFiltered(c.app.Templates, "", tags), func(template tmpl.Template) bool {
		return !slices.ContainsFunc(deployments, func(d provider.ListDeployment) bool {
			return d.TemplateID == template.ID
		})
	})
	if len(matched) == 0 {
		return nil, fmt.Errorf("no deployment has the tag %s", strings.Join(tags, " or "))
	}
	ids := templateIDs(matched)
	listed, err := planOnly(cmd, "stop", ids, matched, nil)
	if listed || err != nil {
		return nil, err
	}
	return ids, nil
}
