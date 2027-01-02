package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
)

// nameWidth is the longest template name that the table shows in full.
const nameWidth = 48

// printTemplates prints templates as a table. Without a template it writes
// nothing to stdout: the message is not a template, so it goes to stderr.
func printTemplates(templates []tmpl.Template) {
	if len(templates) == 0 {
		fmt.Fprintln(os.Stderr, "No templates found")
		return
	}

	// The tags come last: they are what a narrow terminal cuts. The author and
	// the targets are in "vt inspect".
	t := ui.NewTable(os.Stdout, "ID", "Name", "Type", "Tags")
	for _, template := range templates {
		t.AppendRow(table.Row{
			template.ID,
			text.Snip(template.Info.Name, nameWidth, "…"),
			template.Info.Type,
			strings.Join(template.Info.Tags, ", "),
		})
	}
	t.Render()
	// The count is not a template, so it stays out of stdout.
	fmt.Fprintf(os.Stderr, "%d templates\n", len(templates))
}

// printPlaybooks prints playbooks as a table, sorted by ID. Without a playbook
// it writes nothing to stdout, like printTemplates.
func printPlaybooks(playbooks map[string]tmpl.Playbook) {
	if len(playbooks) == 0 {
		fmt.Fprintln(os.Stderr, "No playbooks found")
		return
	}

	t := ui.NewTable(os.Stdout, "ID", "Name", "Author", "Templates")
	for _, id := range slices.Sorted(maps.Keys(playbooks)) {
		pb := playbooks[id]
		t.AppendRow(table.Row{pb.ID, pb.Info.Name, pb.Info.Author, strings.Join(pb.Templates, ", ")})
	}
	t.Render()
}
