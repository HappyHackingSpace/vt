package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// addTargetFlags adds the flags that select the templates of start and stop:
// either --id or --tags. Pair it with requireTarget.
func addTargetFlags(cmd *cobra.Command) {
	cmd.Flags().String("id", "",
		"Specify a template ID for targeted vulnerable environment")
	cmd.Flags().StringP("tags", "t", "",
		"Select templates by comma-separated tags (exact case-insensitive match, a template matches if it has any of the tags)")
	cmd.Flags().BoolP("yes", "y", false, "Accept --tags that match more than one template")

	cmd.MarkFlagsOneRequired("id", "tags")
	cmd.MarkFlagsMutuallyExclusive("id", "tags")
}

// requireTarget rejects wrong target flags before the command runs. Like
// requireID, it does not accept an empty value.
func requireTarget(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = false
	if err := cmd.ValidateFlagGroups(); err != nil {
		return err
	}
	if cmd.Flags().Changed("id") {
		if err := requireID(cmd, args); err != nil {
			return err
		}
	} else if _, err := targetTags(cmd); err != nil {
		return err
	}
	cmd.SilenceUsage = true
	return nil
}

// targetTags returns the tags of --tags, at least one.
func targetTags(cmd *cobra.Command) ([]string, error) {
	value, err := cmd.Flags().GetString("tags")
	if err != nil {
		return nil, err
	}
	tags, err := parseTags(value)
	if err == nil && len(tags) == 0 {
		err = errors.New(`--tags "" contains no tag`)
	}
	return tags, err
}

// confirmMany returns an error that lists ids when there is more than one and
// --yes is not set: one tag can match a hundred vulnerable labs.
func confirmMany(cmd *cobra.Command, ids []string) error {
	yes, err := cmd.Flags().GetBool("yes")
	if err != nil || yes || len(ids) < 2 {
		return err
	}
	return fmt.Errorf("%d templates match (%s): add --yes to %s all of them",
		len(ids), strings.Join(ids, ", "), cmd.Name())
}

// templateIDs returns the IDs of templates in the same order.
func templateIDs(templates []tmpl.Template) []string {
	ids := make([]string, 0, len(templates))
	for _, template := range templates {
		ids = append(ids, template.ID)
	}
	return ids
}

// forEachTemplate calls run for each ID. A failure does not block the next
// template, but the returned error names every template that failed. A canceled
// ctx ends the loop.
func forEachTemplate(ctx context.Context, action string, ids []string, run func(id string) error) error {
	var failed []string
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		log.Info().Msgf("%s: %s", action, id)
		if err := run(id); err != nil {
			log.Error().Msgf("%s failed: %s: %v", action, id, err)
			failed = append(failed, id)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("failed templates: %s", strings.Join(failed, ", "))
	}
	return nil
}
