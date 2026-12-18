package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// addTargetFlags adds the flags that select the templates of start and stop:
// either --id or --tags. Pair it with requireTarget, which also takes the ID
// as the argument of the command.
func addTargetFlags(cmd *cobra.Command) {
	cmd.Flags().String("id", "",
		"Specify a template ID for targeted vulnerable environment")
	cmd.Flags().StringP("tags", "t", "",
		"Select templates by comma-separated tags (exact case-insensitive match, a template matches if it has any of the tags)")
	cmd.Flags().BoolP("yes", "y", false, "Accept --tags that match more than one template")
	cmd.Flags().Bool("dry-run", false, "List what the command would do to each selected template, and change nothing")

	cmd.MarkFlagsOneRequired("id", "tags")
	cmd.MarkFlagsMutuallyExclusive("id", "tags")
}

// requireTarget rejects wrong target flags before the command runs. Like
// requireID, it does not accept an empty value.
func requireTarget(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = false
	if err := idArg(cmd, args); err != nil {
		return err
	}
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

// planOnly prints the selected templates as a table and reports true when the
// command must change nothing: with --dry-run, or when ids holds more than one
// template and --yes is not set. The second case is an error, because one tag
// can match a hundred vulnerable labs. skipped gives the reason for each
// template of selected that is not in ids.
func planOnly(cmd *cobra.Command, action string, ids []string, selected []tmpl.Template, skipped map[string]string) (bool, error) {
	dryRun, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return true, err
	}
	yes, err := cmd.Flags().GetBool("yes")
	if err != nil {
		return true, err
	}
	unconfirmed := len(ids) > 1 && !yes
	if !dryRun && !unconfirmed {
		return false, nil
	}
	printPlan(cmd.OutOrStdout(), action, selected, skipped)
	if dryRun {
		dryRunNote(action, len(ids), len(selected)-len(ids))
		return true, nil
	}
	return true, fmt.Errorf("%d templates match: add --yes to %s all of them, or --dry-run to only list them", len(ids), action)
}

// printPlan prints templates as a table with what the command does to each
// one: action, or the reason in skipped.
func printPlan(out io.Writer, action string, templates []tmpl.Template, skipped map[string]string) {
	style := ui.NewStyle(out)
	t := ui.NewTable(out, "ID", "Name", "Type", "Action")
	for _, template := range templates {
		does := style.Good("+ " + action)
		if action == "stop" { // stop deletes the data of the lab
			does = style.Bad("- " + action)
		}
		if reason := skipped[template.ID]; reason != "" {
			does = style.Faint("· " + reason)
		}
		t.AppendRow(table.Row{template.ID, text.Snip(template.Info.Name, nameWidth, "…"), template.Info.Type, does})
	}
	t.Render()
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
// ctx ends the loop. With more than one ID it shows the position of each
// template and ends with a count.
func forEachTemplate(ctx context.Context, action string, ids []string, run func(id string) error) error {
	style := ui.NewStyle(os.Stderr)
	var failed []string
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(ids) > 1 {
			fmt.Fprintf(os.Stderr, "\n%s %s\n", style.Heading(fmt.Sprintf("[%d/%d]", i+1, len(ids))), style.Name(id))
		}
		log.Info().Msgf("%s: %s", action, id)
		if err := run(id); err != nil {
			log.Error().Msgf("%s failed: %s: %v", action, id, err)
			failed = append(failed, id)
		}
	}
	if len(ids) > 1 {
		fmt.Fprintf(os.Stderr, "\n%s\n", bulkSummary(style, action, len(ids), failed))
	}
	if len(failed) > 0 {
		return fmt.Errorf("failed templates: %s", strings.Join(failed, ", "))
	}
	return nil
}

// bulkSummary returns the last lines of a command that ran action on total
// templates: how many worked and which ones failed.
func bulkSummary(style ui.Style, action string, total int, failed []string) string {
	summary := style.Good(fmt.Sprintf("✓ %s: %d of %d templates", action, total-len(failed), total))
	if len(failed) > 0 {
		summary += "\n" + style.Bad("✗ failed: "+strings.Join(failed, ", "))
	}
	return summary
}

// dryRunNote prints what --dry-run left out: how many templates the command
// would change and how many it skips. The note is not a template, so it stays
// out of stdout.
func dryRunNote(action string, changed, skipped int) {
	style := ui.NewStyle(os.Stderr)
	note := fmt.Sprintf("%d to %s", changed, action)
	if skipped > 0 {
		note += fmt.Sprintf(", %d skipped", skipped)
	}
	fmt.Fprintf(os.Stderr, "%s %s\n%s\n", style.Heading("dry run:"), note,
		style.Faint("Nothing changed. Remove --dry-run to "+action+"."))
}
