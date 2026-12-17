package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newPsCommand creates the ps command.
func (c *CLI) newPsCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "ps",
		Args:    cobra.NoArgs,
		Short:   "List deployments with their status and addresses",
		Example: `  vt ps`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t := table.NewWriter()
			t.SetStyle(table.StyleDefault)
			t.SetOutputMirror(os.Stdout)
			t.AppendHeader(table.Row{"Provider Name", "Template ID", "Status", "Created At", "Addresses"})

			var errs error
			count := 0
			for _, provider := range c.app.Providers {
				deployments, err := provider.List(cmd.Context())
				if err != nil {
					errs = errors.Join(errs, fmt.Errorf("failed to list deployments from %s: %w", provider.Name(), err))
					continue
				}

				for _, deployment := range deployments {
					t.AppendRow(table.Row{
						deployment.ProviderName,
						deployment.TemplateID,
						deployment.Status,
						deployment.CreatedAt.Format(time.DateTime),
						strings.Join(deployment.Addresses, "\n"),
					})
					count++
				}
			}

			if count > 0 {
				t.Render()
			} else if errs == nil {
				log.Info().Msg("there is no deployment")
			}

			return errs
		},
	}
}
