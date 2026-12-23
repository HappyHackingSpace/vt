package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newStartCommand creates the start command.
func (c *CLI) newStartCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "start [ID]",
		Args:        cobra.MaximumNArgs(1),
		PreRunE:     requireTarget,
		Annotations: map[string]string{notifyAnnotation: "true"},
		Short:       "Start vulnerable environments by template ID or tags",
		Example: `  vt start vt-juice-shop
  vt start --id vt-juice-shop          # the same
  vt start --tags sqli,xss             # more than one match: only lists them
  vt start --tags sqli,xss --dry-run   # lists them and starts nothing
  vt start --tags sqli,xss --yes       # starts all of them`,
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
				dryRun, err := cmd.Flags().GetBool("dry-run")
				if err != nil {
					return err
				}
				if dryRun {
					template, err := tmpl.GetByID(c.app.Templates, templateID)
					if err != nil {
						return err
					}
					printPlan(cmd.OutOrStdout(), "start", []tmpl.Template{*template}, nil)
					dryRunNote("start", 1, 0)
					return nil
				}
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
	completeIDArg(cmd, c.completeTemplateID)
	completeFlag(cmd, "tags", c.completeTags)
	completeFlag(cmd, "provider", c.completeProvider)

	return cmd
}

// idsToStart returns the templates that have one of the --tags and do not run
// yet, sorted by ID. With --dry-run, or with more than one template and no
// --yes, it prints the templates as a table and returns no ID.
func (c *CLI) idsToStart(cmd *cobra.Command, prov provider.Provider) ([]string, error) {
	tags, err := targetTags(cmd)
	if err != nil {
		return nil, err
	}
	matched := tmpl.GetFiltered(c.app.Templates, "", tags)
	if len(matched) == 0 {
		return nil, fmt.Errorf("no template has the tag %s", strings.Join(tags, " or "))
	}

	deployments, err := prov.List(cmd.Context())
	if err != nil {
		return nil, err
	}
	skipped := map[string]string{}
	for _, d := range deployments {
		if d.Status == "running" {
			skipped[d.TemplateID] = "already runs"
		}
	}
	ids := slices.DeleteFunc(templateIDs(matched), func(id string) bool { return skipped[id] != "" })

	listed, err := planOnly(cmd, "start", ids, matched, skipped)
	if listed || err != nil {
		return nil, err
	}
	for _, template := range matched {
		if skipped[template.ID] != "" {
			log.Info().Msgf("%s already runs", template.ID)
		}
	}
	return ids, nil
}

// startTemplate starts the template with the given ID and prints its
// addresses, its post-install notes and the command that stops it. The templates must be loaded.
func (c *CLI) startTemplate(ctx context.Context, prov provider.Provider, id string) error {
	template, err := tmpl.GetByID(c.app.Templates, id)
	if err != nil {
		return err
	}
	if err := prov.Start(ctx, template); err != nil {
		return err
	}

	// Docker picks the host port of most labs, so only the running
	// deployment knows its address.
	deployments, err := prov.List(ctx)
	if err != nil {
		log.Warn().Msgf("%s is running, but vt cannot read its address, run 'vt ps': %v", id, err)
		return nil
	}
	// List leaves out a deployment whose containers it cannot read.
	i := slices.IndexFunc(deployments, func(d provider.ListDeployment) bool {
		return d.TemplateID == id
	})
	if i < 0 {
		log.Warn().Msgf("%s is running, but vt cannot read its address, run 'vt ps'", id)
		return nil
	}
	fmt.Print(started(ui.NewStyle(os.Stdout), ui.Width(os.Stdout), prov.Name(), deployments[i].Addresses, *template))
	return nil
}

// started returns what start prints for a lab that runs: where to reach it,
// the notes of its template, the command that stops it and, when the template has
// them, where to read the exploitation steps. It fits width columns, and a width
// of 0 means no limit.
func started(style ui.Style, width int, providerName string, addresses []string, template tmpl.Template) string {
	reach := []string{"the template publishes no port"}
	if len(addresses) > 0 {
		reach = nil
	}
	for _, address := range addresses {
		reach = append(reach, style.Address(address))
	}
	steps := ""
	if template.Vulnerabilities.HasSteps() {
		steps = "  See the exploitation steps: " + style.Name("vt inspect "+template.ID) + "\n\n"
	}
	return fmt.Sprintf("\n  %s %s is running\n\n%s\n\n%s",
		style.Good("✓"), style.Heading(template.ID),
		ui.DetailsWidth(style, width,
			[2]string{"Address", strings.Join(reach, "\n")},
			[2]string{"Provider", providerName},
			[2]string{"Notes", strings.Join(template.PostInstall, "\n")},
			[2]string{"Stop", "vt stop --id " + template.ID},
		), steps)
}
