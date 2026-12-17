package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newStartCommand creates the start command.
func (c *CLI) newStartCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "start",
		Args:    cobra.NoArgs,
		PreRunE: requireTarget,
		Short:   "Start vulnerable environments by template ID or tags",
		Example: `  vt start --id vt-juice-shop
  vt start --tags sqli,xss         # more than one match: only lists them
  vt start --tags sqli,xss --yes   # starts all of them`,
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

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}

			if templateID != "" {
				return c.startTemplate(cmd.Context(), prov, templateID)
			}

			ids, err := c.idsToStart(cmd, prov)
			if err != nil {
				return err
			}
			return forEachTemplate(cmd.Context(), "start", ids, func(id string) error {
				return c.startTemplate(cmd.Context(), prov, id)
			})
		},
	}

	cmd.Flags().StringP("provider", "p", tmpl.DockerComposeProvider,
		fmt.Sprintf("Specify the provider for building a vulnerable environment (%s)",
			strings.Join(c.providerNames(), ", ")))

	addTargetFlags(cmd)
	completeFlag(cmd, "id", c.completeTemplateID)
	completeFlag(cmd, "tags", c.completeTags)
	completeFlag(cmd, "provider", c.completeProvider)

	return cmd
}

// idsToStart returns the templates that have one of the --tags and do not run
// yet, sorted by ID.
func (c *CLI) idsToStart(cmd *cobra.Command, prov provider.Provider) ([]string, error) {
	tags, err := targetTags(cmd)
	if err != nil {
		return nil, err
	}
	matched := templateIDs(tmpl.GetFiltered(c.app.Templates, "", tags))
	if len(matched) == 0 {
		return nil, fmt.Errorf("no template has the tag %s", strings.Join(tags, " or "))
	}

	deployments, err := prov.List(cmd.Context())
	if err != nil {
		return nil, err
	}
	ids := slices.DeleteFunc(matched, func(id string) bool {
		running := slices.ContainsFunc(deployments, func(d provider.ListDeployment) bool {
			return d.TemplateID == id && d.Status == "running"
		})
		if running {
			log.Info().Msgf("%s already runs", id)
		}
		return running
	})
	return ids, confirmMany(cmd, ids)
}

// startTemplate starts the template with the given ID and prints its
// post-install instructions and addresses. The templates must be loaded.
func (c *CLI) startTemplate(ctx context.Context, prov provider.Provider, id string) error {
	template, err := tmpl.GetByID(c.app.Templates, id)
	if err != nil {
		return err
	}
	if err := prov.Start(ctx, template); err != nil {
		return err
	}

	if len(template.PostInstall) > 0 {
		log.Info().Msg("Post-installation instructions:")
		for _, instruction := range template.PostInstall {
			fmt.Printf("  %s\n", instruction)
		}
	}

	log.Info().Msgf("%s template is running on %s", id, prov.Name())

	// Docker picks the host port of most labs, so only the running
	// deployment knows its address.
	deployments, err := prov.List(ctx)
	if err != nil {
		log.Warn().Msgf("cannot read the address, run 'vt ps': %v", err)
		return nil
	}
	// List leaves out a deployment whose containers it cannot read.
	i := slices.IndexFunc(deployments, func(d provider.ListDeployment) bool {
		return d.TemplateID == id
	})
	if i < 0 {
		log.Warn().Msg("cannot read the address, run 'vt ps'")
		return nil
	}
	if len(deployments[i].Addresses) == 0 {
		log.Info().Msg("the template publishes no port")
	}
	for _, address := range deployments[i].Addresses {
		fmt.Printf("  %s\n", address)
	}
	return nil
}
