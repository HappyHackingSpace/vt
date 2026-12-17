package cli

import (
	"fmt"
	"strings"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newStopCommand creates the stop command.
func (c *CLI) newStopCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "stop",
		Args:    cobra.NoArgs,
		PreRunE: requireID,
		Short:   "Stop vulnerable environment by template id and provider",
		RunE: func(cmd *cobra.Command, _ []string) error {
			providerName, err := cmd.Flags().GetString("provider")
			if err != nil {
				return err
			}

			templateID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			provider, ok := c.app.GetProvider(providerName)
			if !ok {
				return fmt.Errorf("provider %s not found", providerName)
			}

			// Stop needs only the ID: a lab must stay stoppable after its
			// template is deleted or changed.
			err = provider.Stop(cmd.Context(), &tmpl.Template{ID: templateID})
			if err != nil {
				return err
			}

			log.Info().Msgf("%s template stopped on %s", templateID, providerName)
			return nil
		},
	}

	cmd.Flags().StringP("provider", "p", tmpl.DockerComposeProvider,
		fmt.Sprintf("Specify the provider for building a vulnerable environment (%s)",
			strings.Join(c.providerNames(), ", ")))

	cmd.Flags().String("id", "",
		"Specify a template ID for targeted vulnerable environment")

	if err := cmd.MarkFlagRequired("id"); err != nil {
		log.Fatal().Msgf("%v", err)
	}

	return cmd
}
