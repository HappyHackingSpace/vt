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
		Run: func(cmd *cobra.Command, _ []string) {
			providerName, err := cmd.Flags().GetString("provider")
			if err != nil {
				log.Fatal().Msgf("%v", err)
			}

			templateID, err := cmd.Flags().GetString("id")
			if err != nil {
				log.Fatal().Msgf("%v", err)
			}

			provider, ok := c.app.GetProvider(providerName)
			if !ok {
				log.Fatal().Msgf("provider %s not found", providerName)
			}

			// Stop needs only the ID: a lab must stay stoppable after its
			// template is deleted or changed.
			err = provider.Stop(&tmpl.Template{ID: templateID})
			if err != nil {
				log.Fatal().Msgf("%v", err)
			}

			log.Info().Msgf("%s template stopped on %s", templateID, providerName)
		},
	}

	cmd.Flags().StringP("provider", "p", "docker-compose",
		fmt.Sprintf("Specify the provider for building a vulnerable environment (%s)",
			strings.Join(c.providerNames(), ", ")))

	cmd.Flags().String("id", "",
		"Specify a template ID for targeted vulnerable environment")

	if err := cmd.MarkFlagRequired("id"); err != nil {
		log.Fatal().Msgf("%v", err)
	}

	return cmd
}
