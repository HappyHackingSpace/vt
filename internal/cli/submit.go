package cli

import (
	"errors"
	"fmt"

	"github.com/happyhackingspace/vt/internal/flag"
	templ "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

func (c *CLI) newSubmitCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "submit [ID]",
		Args:  cobra.MaximumNArgs(1),
		Short: "Check the flag that you found in a lab",
		Long: `Check the flag that you found in a lab. It prints "correct", or it says
"wrong" and exits with status 1.

Each lab has its own flag, the same on every start on this machine and another
one on any other machine. vt never prints it. Only a lab whose template has a
flag field takes a flag: "vt inspect" shows it as the goal of the lab.`,
		Example: `  vt submit vt-xbow-022 --value 'FLAG{...}'
  vt submit --id vt-xbow-022 --value 'FLAG{...}'   # the same`,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if err := idArg(cmd, args); err != nil {
				return err
			}
			if !cmd.Flags().Changed("id") {
				cmd.SilenceUsage = false
				return errors.New("give the ID of the lab, as the argument or with --id")
			}
			return requireID(cmd, args)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			id, err := cmd.Flags().GetString("id")
			if err != nil {
				return err
			}
			value, err := cmd.Flags().GetString("value")
			if err != nil {
				return err
			}
			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}
			template, err := templ.GetByID(c.app.Templates, id)
			if err != nil {
				return err
			}
			if template.Flag == nil {
				return fmt.Errorf("%s has no flag to capture", id)
			}
			correct, err := flag.NewStore(c.app.Config.FlagKeyPath).Check(id, value)
			if err != nil {
				return err
			}
			if !correct {
				return errors.New("wrong")
			}
			fmt.Println("correct")
			return nil
		},
	}
	cmd.Flags().String("id", "", "Specify the ID of the lab")
	cmd.Flags().String("value", "", "The flag that you found")
	if err := cmd.MarkFlagRequired("value"); err != nil {
		log.Fatal().Msgf("%v", err)
	}
	completeFlag(cmd, "id", c.completeTemplateID)
	completeIDArg(cmd, c.completeTemplateID)
	return cmd
}
