package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// newStartCommand creates the start command.
func (c *CLI) newStartCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "start",
		Args:    cobra.NoArgs,
		PreRunE: requireID,
		Short:   "Runs selected template on chosen provider",
		RunE: func(cmd *cobra.Command, _ []string) error {
			providerName, err := cmd.Flags().GetString("provider")
			if err != nil {
				return err
			}

			templateID, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}

			prov, ok := c.app.GetProvider(providerName)
			if !ok {
				return fmt.Errorf("provider %s not found", providerName)
			}

			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}

			template, err := tmpl.GetByID(c.app.Templates, templateID)
			if err != nil {
				return err
			}

			err = prov.Start(cmd.Context(), template)
			if err != nil {
				return err
			}

			if len(template.PostInstall) > 0 {
				log.Info().Msg("Post-installation instructions:")
				for _, instruction := range template.PostInstall {
					fmt.Printf("  %s\n", instruction)
				}
			}

			log.Info().Msgf("%s template is running on %s", templateID, providerName)

			// Docker picks the host port of most labs, so only the running
			// deployment knows its address.
			deployments, err := prov.List(cmd.Context())
			if err != nil {
				log.Warn().Msgf("cannot read the address, run 'vt ps': %v", err)
				return nil
			}
			// List leaves out a deployment whose containers it cannot read.
			i := slices.IndexFunc(deployments, func(d provider.ListDeployment) bool {
				return d.TemplateID == templateID
			})
			if i < 0 {
				log.Warn().Msg("cannot read the address, run 'vt ps'")
				return nil
			}
			if len(deployments[i].Addresses) == 0 {
				log.Info().Msg("the template publishes no port")
			}
			for _, address := range deployments[i].Addresses {
				fmt.Printf("  %s\n", address)
			}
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
