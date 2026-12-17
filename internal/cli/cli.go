// Package cli provides command-line interface functionality for the vulnerable target application.
package cli

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/internal/banner"
	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// logLevels defines the valid log levels supported by the application.
var logLevels = map[string]bool{
	zerolog.DebugLevel.String(): true,
	zerolog.InfoLevel.String():  true,
	zerolog.WarnLevel.String():  true,
	zerolog.ErrorLevel.String(): true,
	zerolog.FatalLevel.String(): true,
	zerolog.PanicLevel.String(): true,
}

// CLI encapsulates the command-line interface with its dependencies.
type CLI struct {
	app     *app.App
	rootCmd *cobra.Command
}

// New creates a new CLI instance with the given application context.
func New(application *app.App) *CLI {
	c := &CLI{
		app: application,
	}
	c.setupCommands()
	return c
}

// setupCommands initializes all CLI commands and their configurations.
func (c *CLI) setupCommands() {
	c.rootCmd = &cobra.Command{
		Use:     "vt",
		Short:   "Create vulnerable environment",
		Version: banner.AppVersion,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			banner.Print()
			verbosityLevel, err := cmd.Flags().GetString("verbosity")
			if err != nil {
				log.Fatal().Msgf("%v", err)
			}
			logger.InitWithLevel(verbosityLevel)
			// The arguments are valid here: an error from now on is not a usage error.
			cmd.SilenceUsage = true
		},
		SilenceErrors: true,
	}

	// Custom help function that prints animated banner first
	defaultHelp := c.rootCmd.HelpFunc()
	c.rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		banner.Print()
		fmt.Println()
		defaultHelp(cmd, args)
	})

	// Setup root flags
	c.rootCmd.PersistentFlags().StringP("verbosity", "v", zerolog.InfoLevel.String(),
		fmt.Sprintf("Set the verbosity level for logs (%s)",
			strings.Join(slices.Collect(maps.Keys(logLevels)), ", ")))

	// Register all subcommands
	c.rootCmd.AddCommand(c.newStartCommand())
	c.rootCmd.AddCommand(c.newStopCommand())
	c.rootCmd.AddCommand(c.newPsCommand())
	c.rootCmd.AddCommand(c.newListCommand())
	c.rootCmd.AddCommand(c.newTemplateCommand())
	c.rootCmd.AddCommand(c.newInspectCommand())
	c.rootCmd.AddCommand(c.newPlaybookCommand())
}

// Run executes the CLI and returns any error.
func (c *CLI) Run() error {
	return c.rootCmd.Execute()
}

// providerNames returns a slice of registered provider names.
func (c *CLI) providerNames() []string {
	return slices.Collect(maps.Keys(c.app.Providers))
}

// requireID rejects an empty --id before the command runs, so that a script
// which passes an unset variable gets an error and not exit code 0.
func requireID(cmd *cobra.Command, _ []string) error {
	id, err := cmd.Flags().GetString("id")
	if err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		cmd.SilenceUsage = false
		return errors.New("--id is empty")
	}
	return nil
}
