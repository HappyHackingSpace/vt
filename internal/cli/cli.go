// Package cli provides command-line interface functionality for the vulnerable target application.
package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/internal/banner"
	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

// logLevels holds the valid values of --verbosity.
var logLevels = []string{
	zerolog.DebugLevel.String(),
	zerolog.InfoLevel.String(),
	zerolog.WarnLevel.String(),
	zerolog.ErrorLevel.String(),
	zerolog.FatalLevel.String(),
	zerolog.PanicLevel.String(),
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
	levels := strings.Join(logLevels, ", ")
	// Help can run inside a command, and the banner must not appear twice.
	printBanner := sync.OnceFunc(banner.Print)

	c.rootCmd = &cobra.Command{
		Use:     "vt",
		Short:   "Create vulnerable environment",
		Version: banner.AppVersion,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			printBanner()
			level, err := cmd.Flags().GetString("verbosity")
			if err != nil {
				return err
			}
			if !slices.Contains(logLevels, level) {
				return fmt.Errorf("invalid verbosity level %q, use one of: %s", level, levels)
			}
			logger.SetGlobal(logger.NewWithLevel(level))
			// The arguments are valid here: an error from now on is not a usage error.
			cmd.SilenceUsage = true
			return nil
		},
		SilenceErrors: true,
	}

	defaultHelp := c.rootCmd.HelpFunc()
	c.rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		printBanner()
		defaultHelp(cmd, args)
	})

	// Setup root flags
	c.rootCmd.PersistentFlags().StringP("verbosity", "v", zerolog.InfoLevel.String(),
		fmt.Sprintf("Set the verbosity level for logs (%s)", levels))

	// Register all subcommands
	c.rootCmd.AddCommand(c.newStartCommand())
	c.rootCmd.AddCommand(c.newStopCommand())
	c.rootCmd.AddCommand(c.newPsCommand())
	c.rootCmd.AddCommand(c.newListCommand())
	c.rootCmd.AddCommand(c.newTemplateCommand())
	c.rootCmd.AddCommand(c.newInspectCommand())
	c.rootCmd.AddCommand(c.newPlaybookCommand())
}

// Run executes the CLI and returns any error. Canceling ctx stops the command.
func (c *CLI) Run(ctx context.Context) error {
	return c.rootCmd.ExecuteContext(ctx)
}

// providerNames returns the names of the registered providers, sorted.
func (c *CLI) providerNames() []string {
	return slices.Sorted(maps.Keys(c.app.Providers))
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
