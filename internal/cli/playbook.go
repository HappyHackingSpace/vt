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

// newPlaybookCommand creates the playbook command with its subcommands.
func (c *CLI) newPlaybookCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "playbook",
		Args:  cobra.NoArgs,
		Short: "Manage and run playbooks (collections of templates)",
		Example: `  vt playbook list
  vt playbook run --id vt-pb-0001`,
		// Without a run function cobra prints help and exits 0 before it
		// checks Args, so a mistyped subcommand would pass silently.
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(c.newPlaybookRunCommand())
	cmd.AddCommand(c.newPlaybookStopCommand())
	cmd.AddCommand(c.newPlaybookListCommand())
	return cmd
}

// newPlaybookRunCommand creates the playbook run subcommand.
func (c *CLI) newPlaybookRunCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "run",
		Args:    cobra.NoArgs,
		PreRunE: requireID,
		Short:   "Start all templates of a playbook",
		Example: `  vt playbook run --id vt-pb-0001`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			playbookID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			providerName, err := cmd.Flags().GetString("provider")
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

			pb, err := tmpl.GetPlaybookByID(c.app.Playbooks, playbookID)
			if err != nil {
				return err
			}

			log.Info().Msgf("running playbook '%s' [%s] (%d templates)", pb.Info.Name, pb.ID, len(pb.Templates))

			ids, err := playbookLabs(cmd.Context(), prov, pb.Templates, false)
			if err != nil {
				return err
			}
			err = forEachTemplate(cmd.Context(), "start", ids, func(id string) error {
				return c.startTemplate(cmd.Context(), prov, id)
			})
			if err != nil {
				return err
			}

			log.Info().Msgf("playbook '%s' completed successfully", pb.Info.Name)
			return nil
		},
	}

	cmd.Flags().String("id", "", "Specify a playbook ID to run")
	cmd.Flags().StringP("provider", "p", tmpl.DockerComposeProvider,
		fmt.Sprintf("Specify the provider (%s)", strings.Join(c.providerNames(), ", ")))

	if err := cmd.MarkFlagRequired("id"); err != nil {
		log.Fatal().Msgf("%v", err)
	}

	completeFlag(cmd, "id", c.completePlaybookID)
	completeFlag(cmd, "provider", c.completeProvider)

	return cmd
}

// newPlaybookStopCommand creates the playbook stop subcommand.
func (c *CLI) newPlaybookStopCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "stop",
		Args:    cobra.NoArgs,
		PreRunE: requireID,
		Short:   "Stop all templates of a playbook and delete their data",
		Example: `  vt playbook stop --id vt-pb-0001`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			playbookID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			providerName, err := cmd.Flags().GetString("provider")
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

			pb, err := tmpl.GetPlaybookByID(c.app.Playbooks, playbookID)
			if err != nil {
				return err
			}

			log.Info().Msgf("stopping playbook '%s' [%s] (%d templates)", pb.Info.Name, pb.ID, len(pb.Templates))

			ids, err := playbookLabs(cmd.Context(), prov, pb.Templates, true)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return fmt.Errorf("no template of playbook '%s' is deployed", pb.ID)
			}
			err = forEachTemplate(cmd.Context(), "stop", ids, func(id string) error {
				return prov.Stop(cmd.Context(), &tmpl.Template{ID: id})
			})
			if err != nil {
				return err
			}

			log.Info().Msgf("playbook '%s' stopped successfully", pb.Info.Name)
			return nil
		},
	}

	cmd.Flags().String("id", "", "Specify a playbook ID to stop")
	cmd.Flags().StringP("provider", "p", tmpl.DockerComposeProvider,
		fmt.Sprintf("Specify the provider (%s)", strings.Join(c.providerNames(), ", ")))

	if err := cmd.MarkFlagRequired("id"); err != nil {
		log.Fatal().Msgf("%v", err)
	}

	completeFlag(cmd, "id", c.completePlaybookID)
	completeFlag(cmd, "provider", c.completeProvider)

	return cmd
}

// newPlaybookListCommand creates the playbook list subcommand.
func (c *CLI) newPlaybookListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "list",
		Args:    cobra.NoArgs,
		Short:   "List all available playbooks",
		Example: `  vt playbook list`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			onScreen, err := wantsScreen(cmd)
			if err != nil {
				return err
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}

			if onScreen && len(c.app.Playbooks) > 0 {
				return c.runScreen(cmd.Context(), pagePlaybooks, "", nil)
			}
			printPlaybooks(c.app.Playbooks)
			return nil
		},
	}

	addPlainFlag(cmd)
	return cmd
}

// playbookLabs returns the templates of ids that are deployed or, with deployed
// false, the ones that do not run yet. It says which ones it leaves out: they
// are already as the command wants them, so they are not a failure.
func playbookLabs(ctx context.Context, prov provider.Provider, ids []string, deployed bool) ([]string, error) {
	deployments, err := prov.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		i := slices.IndexFunc(deployments, func(d provider.ListDeployment) bool { return d.TemplateID == id })
		switch {
		case deployed && i < 0:
			log.Info().Msgf("%s is not deployed", id)
			return true
		case !deployed && i >= 0 && deployments[i].Status == "running":
			log.Info().Msgf("%s already runs", id)
			return true
		}
		return false
	}), nil
}
