package cli

import (
	"fmt"
	"strings"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/spf13/cobra"
)

// newListCommand creates the list command.
func (c *CLI) newListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Args:  cobra.NoArgs,
		Short: "List available templates",
		Example: `  vt list
  vt list --tags sqli,xss
  vt list --filter wordpress --tags rce`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			filter, err := cmd.Flags().GetString("filter")
			if err != nil {
				return err
			}

			tagsValue, err := cmd.Flags().GetString("tags")
			if err != nil {
				return err
			}

			tags, err := parseTags(tagsValue)
			if err != nil {
				return err
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}

			tmpl.ListFilteredTemplates(c.app.Templates, filter, tags)
			return nil
		},
	}

	cmd.Flags().StringP("filter", "f", "", "Filter templates by a part of the ID, name or a tag")
	cmd.Flags().StringP("tags", "t", "",
		"Filter templates by comma-separated tags (exact case-insensitive match, a template matches if it has any of the tags)")

	completeFlag(cmd, "tags", c.completeTags)

	return cmd
}

// parseTags splits a comma-separated --tags value. An empty value means no tag
// filter. A value that holds only commas and spaces is an error: it would
// otherwise list every template.
func parseTags(value string) ([]string, error) {
	if value == "" {
		return nil, nil
	}

	var tags []string
	for _, tag := range strings.Split(value, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	if len(tags) == 0 {
		return nil, fmt.Errorf("--tags %q contains no tag", value)
	}

	return tags, nil
}
