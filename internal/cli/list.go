package cli

import (
	"fmt"
	"strings"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newListCommand creates the list command.
func (c *CLI) newListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Args:  cobra.NoArgs,
		Short: "List available templates",
		Run: func(cmd *cobra.Command, _ []string) {
			filter, err := cmd.Flags().GetString("filter")
			if err != nil {
				log.Error().Err(err).Msg("failed to get filter flag")
				return
			}

			tagsValue, err := cmd.Flags().GetString("tags")
			if err != nil {
				log.Error().Err(err).Msg("failed to get tags flag")
				return
			}

			tags, err := parseTags(tagsValue)
			if err != nil {
				log.Fatal().Msgf("%v", err)
			}

			tmpl.ListFilteredTemplates(c.app.Templates, filter, tags)
		},
	}

	cmd.Flags().StringP("filter", "f", "",
		"Filter templates by case-insensitive substring match on template ID and name")
	cmd.Flags().StringP("tags", "t", "",
		"Filter templates by comma-separated tags (exact case-insensitive match, a template matches if it has any of the tags)")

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
