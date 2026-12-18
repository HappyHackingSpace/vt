package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newTemplateCommand creates the template command with its subcommands.
func (c *CLI) newTemplateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "template",
		Args:    cobra.NoArgs,
		PreRunE: requireTemplateFlags,
		Short:   "Update or list the templates on this machine",
		Long: `Update or list the templates on this machine.

To search the templates use "vt list".`,
		Example: `  vt template update
  vt template schema > index.schema.json   # for editors and CI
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

			schema, err := cmd.Flags().GetBool("schema")
			if err != nil {
				return err
			}
			if schema {
				return printSchema(cmd)
			}

			if !list && !update {
				return cmd.Help()
			}

			if update {
				return c.runUpdate(cmd.Context())
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}
			printTemplates(tmpl.GetFiltered(c.app.Templates, filter, nil))
			return nil
		},
	}

	cmd.Flags().BoolP("list", "l", false, "List available templates")
	cmd.Flags().BoolP("update", "u", false, "Download the newest templates, the same as \"vt template update\"")
	cmd.Flags().StringP("filter", "f", "", "Filter templates by a part of the ID, name or a tag (only works with --list)")
	cmd.Flags().Bool("schema", false, "Print the JSON Schema of a template file (index.yaml), the same as \"vt template schema\"")
	cmd.MarkFlagsMutuallyExclusive("list", "update", "schema")

	cmd.AddCommand(c.newTemplateUpdateCommand())
	cmd.AddCommand(newTemplateSchemaCommand())
	return cmd
}

// newTemplateUpdateCommand creates the template update subcommand.
func (c *CLI) newTemplateUpdateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Args:  cobra.NoArgs,
		Short: "Download the newest templates",
		Long: `Download the newest templates.

An update keeps your own files. It stops, and changes nothing, when it would replace one of them or when the download
fails. An update that was interrupted is undone by the next one.`,
		Example: `  vt template update`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.runUpdate(cmd.Context())
		},
	}
}

// newTemplateSchemaCommand creates the template schema subcommand.
func newTemplateSchemaCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "schema",
		Args:    cobra.NoArgs,
		Short:   "Print the JSON Schema of a template file (index.yaml)",
		Example: `  vt template schema > index.schema.json   # for editors and CI`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return printSchema(cmd)
		},
	}
}

// printSchema writes the JSON Schema of a template file to stdout.
func printSchema(cmd *cobra.Command) error {
	data, err := tmpl.Schema()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return err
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

// runUpdate updates the templates and prints what the update changed.
func (c *CLI) runUpdate(ctx context.Context) error {
	before, _, err := tmpl.LoadRepo(ctx, c.app.Config.TemplatesPath)
	if err != nil {
		before = nil // the first download has no templates to compare with
	}
	if err := c.updateTemplates(ctx); err != nil {
		return err
	}
	fmt.Print(updated(ui.NewStyle(os.Stdout), before, c.app.Templates))
	return nil
}

// listedChanges is how many new or removed templates an update names.
const listedChanges = 10

// updated returns what an update prints: how many templates there are now, and
// which ones are new, changed or removed since before.
func updated(style ui.Style, before, after map[string]tmpl.Template) string {
	var added, removed []string
	changed := 0
	for _, id := range slices.Sorted(maps.Keys(after)) {
		switch old, ok := before[id]; {
		case !ok:
			added = append(added, id)
		case !reflect.DeepEqual(old, after[id]):
			changed++
		}
	}
	for _, id := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[id]; !ok {
			removed = append(removed, id)
		}
	}

	count := fmt.Sprintf("%d templates", len(after))
	if len(after) == 1 {
		count = "1 template"
	}
	var out strings.Builder
	switch {
	case len(before) == 0:
		fmt.Fprintf(&out, "\n  %s %s downloaded\n", style.Good("✓"), style.Heading(count))
	case len(added)+len(removed)+changed == 0:
		fmt.Fprintf(&out, "\n  %s %s, nothing changed\n", style.Good("✓"), style.Heading(count))
	default:
		fmt.Fprintf(&out, "\n  %s %s  %s\n", style.Good("✓"), style.Heading(count),
			style.Faint(fmt.Sprintf("%d new, %d changed, %d removed", len(added), changed, len(removed))))
	}
	if len(before) > 0 {
		list := func(ids []string, mark func(string) string, name func(id string) string) {
			if len(ids) == 0 {
				return
			}
			out.WriteString("\n")
			for _, id := range ids[:min(len(ids), listedChanges)] {
				fmt.Fprintf(&out, "  %s\n", strings.TrimRight(mark(id)+"  "+style.Faint(name(id)), " "))
			}
			if more := len(ids) - listedChanges; more > 0 {
				fmt.Fprintf(&out, "  %s\n", style.Faint(fmt.Sprintf("and %d more", more)))
			}
		}
		list(added, func(id string) string { return style.Good("+ " + id) }, func(id string) string { return after[id].Info.Name })
		list(removed, func(id string) string { return style.Bad("- " + id) }, func(id string) string { return before[id].Info.Name })
	}
	fmt.Fprintf(&out, "\n  %s\n\n", style.Faint("To find a lab, run: vt list"))
	return out.String()
}

// updateTemplates downloads the newest templates and loads them.
func (c *CLI) updateTemplates(ctx context.Context) error {
	log.Info().Msg("downloading the newest templates")
	if err := tmpl.SyncTemplates(ctx, c.app.Config.TemplatesPath); err != nil {
		return err
	}
	return c.app.LoadTemplates(ctx)
}
