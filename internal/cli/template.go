package cli

import (
	"errors"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newTemplateCommand creates the template command.
func (c *CLI) newTemplateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "template",
		Args:  cobra.NoArgs,
		Short: "Update or list the templates on this machine",
		Example: `  vt template --update
  vt template --list --filter wordpress`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			list, err := cmd.Flags().GetBool("list")
			if err != nil {
				return err
			}

			update, err := cmd.Flags().GetBool("update")
			if err != nil {
				return err
			}

			filter, err := cmd.Flags().GetString("filter")
			if err != nil {
				return err
			}

			if filter != "" && !list {
				return errors.New("--filter can only be used with --list")
			}

			if !list && !update {
				return cmd.Help()
			}

			if update {
				if err := tmpl.SyncTemplates(cmd.Context(), c.app.Config.TemplatesPath); err != nil {
					return err
				}
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}

			if list {
				tmpl.ListFilteredTemplates(c.app.Templates, filter, nil)
			} else {
				log.Info().Msg("Templates updated successfully")
			}
			return nil
		},
	}

	cmd.Flags().BoolP("list", "l", false, "List available templates")
	cmd.Flags().BoolP("update", "u", false, "Fetch templates repository to local working directory")
	cmd.Flags().StringP("filter", "f", "", "Filter templates by a part of the ID, name or a tag (only works with --list)")
	cmd.MarkFlagsMutuallyExclusive("list", "update")

	return cmd
}
