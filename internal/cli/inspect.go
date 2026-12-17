package cli

import (
	"fmt"

	templ "github.com/happyhackingspace/vt/pkg/template"
	"github.com/spf13/cobra"
)

func (c *CLI) newInspectCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "inspect",
		Args:    cobra.NoArgs,
		PreRunE: requireID,
		Short:   "Show the details of a template or playbook",
		Example: `  vt inspect --id vt-juice-shop
  vt inspect --id vt-pb-0001`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			templateID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}

			if template, err := templ.GetByID(c.app.Templates, templateID); err == nil {
				fmt.Println(template.String())
				return nil
			}

			if pb, err := templ.GetPlaybookByID(c.app.Playbooks, templateID); err == nil {
				fmt.Println(pb.String())
				return nil
			}

			return fmt.Errorf("'%s' not found as a template or playbook", templateID)
		},
	}
	cmd.Flags().String("id", "", "Specify a template or playbook ID")
	err := cmd.MarkFlagRequired("id")
	if err != nil {
		panic(err)
	}
	completeFlag(cmd, "id", func(cmd *cobra.Command, toComplete string) []cobra.Completion {
		return append(c.completeTemplateID(cmd, toComplete), c.completePlaybookID(cmd, toComplete)...)
	})
	return cmd
}
