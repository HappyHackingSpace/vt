package cli

import (
	"context"
	"errors"
	"fmt"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newTemplateCommand creates the template command.
func (c *CLI) newTemplateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "template",
		Args:    cobra.NoArgs,
		PreRunE: requireTemplateFlags,
		Short:   "Update or list the templates on this machine",
		Long: `Update or list the templates on this machine.

An update keeps your own files. It stops, and changes nothing, when it would replace one of them or when the download
fails. To search the templates use "vt list".`,
		Example: `  vt template --update
  vt template --list --filter wordpress
  vt template --schema > index.schema.json   # for editors and CI`,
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

			schema, err := cmd.Flags().GetBool("schema")
			if err != nil {
				return err
			}
			if schema {
				data, err := tmpl.Schema()
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
				return err
			}

			if !list && !update {
				return cmd.Help()
			}

			if update {
				return c.updateTemplates(cmd.Context())
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}
			printTemplates(tmpl.GetFiltered(c.app.Templates, filter, nil))
			return nil
		},
	}

	cmd.Flags().BoolP("list", "l", false, "List available templates")
	cmd.Flags().BoolP("update", "u", false, "Download the newest templates")
	cmd.Flags().StringP("filter", "f", "", "Filter templates by a part of the ID, name or a tag (only works with --list)")
	cmd.Flags().Bool("schema", false, "Print the JSON Schema of a template file (index.yaml)")
	cmd.MarkFlagsMutuallyExclusive("list", "update", "schema")

	return cmd
}

// requireTemplateFlags rejects flags that do not work together before the command
// runs. An empty --filter counts too: a script that passes an unset variable must
// not get exit code 0.
func requireTemplateFlags(cmd *cobra.Command, _ []string) error {
	cmd.SilenceUsage = false
	if err := cmd.ValidateFlagGroups(); err != nil {
		return err
	}
	list, err := cmd.Flags().GetBool("list")
	if err != nil {
		return err
	}
	if cmd.Flags().Changed("filter") && !list {
		return errors.New("--filter can only be used with --list")
	}
	cmd.SilenceUsage = true
	return nil
}

// updateTemplates downloads the newest templates and loads them.
func (c *CLI) updateTemplates(ctx context.Context) error {
	log.Info().Msg("downloading the newest templates")
	if err := tmpl.SyncTemplates(ctx, c.app.Config.TemplatesPath); err != nil {
		return err
	}
	return c.app.LoadTemplates(ctx)
}
