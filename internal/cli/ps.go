package cli

import (
	"cmp"
	"os"
	"strings"
	"time"

	"github.com/docker/go-units"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newPsCommand creates the ps command.
func (c *CLI) newPsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "ps",
		Aliases: []string{"status"},
		Args:    cobra.NoArgs,
		Short:   "List deployments with their status and addresses",
		Long: `List deployments with their status and addresses.

On a terminal the list opens as a screen that refreshes by itself, see
"vt ui --help". Output that goes to a pipe or a file is a plain table.`,
		Example: `  vt ps
  vt ps --plain    # the table, also on a terminal`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			onScreen, err := wantsScreen(cmd)
			if err != nil {
				return err
			}

			deployments, err := c.deployments(cmd.Context())
			if len(deployments) == 0 {
				if err == nil {
					log.Info().Msg("there is no deployment")
				}
				return err
			}

			if onScreen && err == nil {
				// The templates only add their names here: ps also works
				// without them, and it does not download them.
				c.loadLocal(cmd)
				return c.runScreen(cmd.Context(), pageRunning, "", nil)
			}

			printDeployments(deployments)
			return err
		},
	}

	addPlainFlag(cmd)
	return cmd
}

// printDeployments prints deployments as a table.
func printDeployments(deployments []provider.ListDeployment) {
	style := ui.NewStyle(os.Stdout)
	// A narrow terminal cuts the end of a row, and nobody can do without
	// the address.
	t := ui.NewTable(os.Stdout, "Template ID", "Status", "Health", "Addresses", "Created", "Provider")
	for _, deployment := range deployments {
		t.AppendRow(table.Row{
			deployment.TemplateID,
			style.Status(deployment.Status),
			cmp.Or(deployment.Health, "-"),
			strings.Join(deployment.Addresses, "\n"),
			age(deployment.CreatedAt, time.Now()),
			deployment.ProviderName,
		})
	}
	t.Render()
}

// age says how long ago created was, in the words of "docker ps".
func age(created, now time.Time) string {
	return units.HumanDuration(now.Sub(created)) + " ago"
}
