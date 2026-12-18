package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/spf13/cobra"
)

// logLineCount is how many lines of each container the logs show by default.
const logLineCount = 200

// newLogsCommand creates the logs command.
func (c *CLI) newLogsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logs [ID]",
		Args:  cobra.MaximumNArgs(1),
		Short: "Show the last log lines of a deployment",
		Long: `Show the last log lines of a deployment, also of one that exited.

Each line starts with the name of its container.

Without an ID, logs lists the deployments.`,
		Example: `  vt logs vt-juice-shop
  vt logs --id vt-juice-shop               # the same
  vt logs --id vt-juice-shop --lines 20
  vt logs                                  # list the deployments`,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			lines, err := cmd.Flags().GetInt("lines")
			if err != nil {
				return err
			}
			if lines < 1 {
				cmd.SilenceUsage = false
				return errors.New("--lines must be 1 or more")
			}
			return optionalID(cmd, args)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !cmd.Flags().Changed("id") {
				return c.listForID(cmd.Context(), "to read the logs of a lab, run: vt logs --id")
			}
			id, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}
			lines, err := cmd.Flags().GetInt("lines")
			if err != nil {
				return err
			}
			providerName, err := cmd.Flags().GetString("provider")
			if err != nil {
				return err
			}

			prov, ok := c.app.GetProvider(providerName)
			if !ok {
				return fmt.Errorf("provider %s not found", providerName)
			}
			reader, ok := prov.(provider.LogReader)
			if !ok {
				return fmt.Errorf("provider %s has no logs", providerName)
			}
			text, err := reader.Logs(cmd.Context(), id, lines)
			if err != nil {
				return err
			}
			// A file or a pipe gets the bytes of the lab unchanged.
			if logger.IsTerminal(os.Stdout) {
				text = printable(text)
			}
			fmt.Print(text)
			return nil
		},
	}

	cmd.Flags().String("id", "", "Specify the template ID of the deployment, list the deployments without it")
	cmd.Flags().IntP("lines", "n", logLineCount, "Number of lines to show for each container")
	cmd.Flags().StringP("provider", "p", tmpl.DockerComposeProvider, "Specify the provider of the deployment")
	completeFlag(cmd, "id", c.completeDeployedID)
	completeIDArg(cmd, c.completeDeployedID)
	completeFlag(cmd, "provider", c.completeProvider)

	return cmd
}
