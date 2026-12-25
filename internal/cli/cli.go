// Package cli provides command-line interface functionality for the vulnerable target application.
package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/app"
	"github.com/happyhackingspace/vt/internal/banner"
	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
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

// printBanner is a variable so that a test can count the calls.
var printBanner = banner.Print

// CLI encapsulates the command-line interface with its dependencies.
type CLI struct {
	app     *app.App
	rootCmd *cobra.Command
	// notice gets the update notice of the running command, see startNotice.
	notice <-chan string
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
	c.rootCmd = &cobra.Command{
		Use:   "vt",
		Short: "Start, list and stop vulnerable labs",
		Long: `Start, list and stop vulnerable labs.

Documentation: https://github.com/HappyHackingSpace/vt/wiki`,
		Example: `  vt list                        # find a target
  vt start vt-juice-shop         # start it and print its address
  vt ps                          # see what runs and where it listens
  vt stop vt-juice-shop          # remove it and its data`,
		Version: banner.AppVersion,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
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
			c.notice = c.startNotice(cmd.Context(), cmd.Annotations)
			return nil
		},
		// The notice comes after the output and only when the command succeeds.
		PersistentPostRun: func(*cobra.Command, []string) {
			if c.notice == nil {
				return
			}
			if notice := <-c.notice; notice != "" {
				fmt.Fprintln(os.Stderr, notice)
			}
		},
		SilenceErrors: true,
		// Run prints the usage: cobra would not fit it to the terminal.
		SilenceUsage: true,
	}

	defaultHelp := c.rootCmd.HelpFunc()
	c.rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if cmd == c.rootCmd {
			printBanner()
		}
		out := cmd.OutOrStdout()
		var help strings.Builder
		cmd.SetOut(&help)
		defaultHelp(cmd, args)
		cmd.SetOut(out)
		cmd.Print(styledHelp(help.String(), ui.NewStyle(out), ui.Width(out)))
	})

	// Setup root flags
	c.rootCmd.PersistentFlags().StringP("verbosity", "v", zerolog.InfoLevel.String(),
		fmt.Sprintf("Set the verbosity level for logs (%s)", levels))
	completeFlag(c.rootCmd, "verbosity", func(*cobra.Command, string) []cobra.Completion { return logLevels })

	c.addGroup("find", "Find a lab:", c.newListCommand(), c.newInspectCommand(), c.newUICommand())
	c.addGroup("run", "Run a lab:", c.newStartCommand(), c.newPsCommand(), c.newLogsCommand(), c.newStopCommand(), c.newSubmitCommand())
	c.addGroup("more", "More:", c.newPlaybookCommand(), c.newTemplateCommand())
	c.rootCmd.SetHelpCommandGroupID("more")
	c.rootCmd.SetCompletionCommandGroupID("more")
}

// addGroup registers commands that the help shows together under title.
func (c *CLI) addGroup(id, title string, commands ...*cobra.Command) {
	c.rootCmd.AddGroup(&cobra.Group{ID: id, Title: title})
	for _, command := range commands {
		command.GroupID = id
		c.rootCmd.AddCommand(command)
	}
}

// Run executes the CLI and returns any error. Canceling ctx stops the command.
func (c *CLI) Run(ctx context.Context) error {
	cmd, err := c.rootCmd.ExecuteContextC(ctx)
	switch {
	case err == nil:
	case cmd == c.rootCmd:
		fmt.Fprintln(os.Stderr, "Run 'vt --help' for usage.")
	case !cmd.SilenceUsage:
		fmt.Fprintln(os.Stderr, styledHelp(cmd.UsageString(), ui.NewStyle(os.Stderr), ui.Width(os.Stderr)))
	}
	return err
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

// idArg makes the one argument of a command its --id, so that
// "vt start vt-juice-shop" is "vt start --id vt-juice-shop". The command must
// accept the argument with cobra.MaximumNArgs(1) and call idArg before it
// reads --id.
func idArg(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if cmd.Flags().Changed("id") {
		cmd.SilenceUsage = false
		return errors.New("the ID is given twice: as an argument and with --id")
	}
	return cmd.Flags().Set("id", args[0])
}

// optionalID is requireID for a command that also runs without an ID: only an
// ID that the user wrote, as the argument or with --id, must have a value.
func optionalID(cmd *cobra.Command, args []string) error {
	if err := idArg(cmd, args); err != nil {
		return err
	}
	if !cmd.Flags().Changed("id") {
		return nil
	}
	return requireID(cmd, args)
}

// listForID is what a command prints when it needs --id and has none: the
// table of "vt ps", and on stderr the command to type next. hint is that
// command without the ID, and the first deployment completes it.
func (c *CLI) listForID(ctx context.Context, hint string) error {
	deployments, err := c.deployments(ctx)
	if len(deployments) == 0 {
		if err == nil {
			log.Info().Msg("there is no deployment")
			log.Info().Msg("to find a lab, run: vt list")
		}
		return err
	}
	printDeployments(deployments)
	log.Info().Msg(hint + " " + deployments[0].TemplateID)
	return err
}

// helpEntry matches a help line with two columns: a command, a flag or an
// example, and the text that explains it.
var helpEntry = regexp.MustCompile(`^( +)(\S.*?)( {2,}.*)$`)

// styledHelp adds color to the help text of cobra: section titles are bold, and
// commands, flags and examples stand out from the text that explains them. Text
// that does not fit in width columns continues under its own column. A width of
// 0 means that the output is not a terminal.
func styledHelp(help string, style ui.Style, width int) string {
	lines := strings.Split(help, "\n")
	section := ""
	for i, line := range lines {
		if strings.HasSuffix(line, ":") && !strings.HasPrefix(line, " ") {
			section = line
			lines[i] = style.Heading(line)
			continue
		}
		entry := helpEntry.FindStringSubmatch(line)
		if section == "" || entry == nil {
			if !strings.HasPrefix(line, " ") {
				lines[i] = ui.Wrap(line, width, 0)
			}
			continue
		}
		text := strings.TrimLeft(entry[3], " ")
		gap := entry[3][:len(entry[3])-len(text)]
		text = ui.Wrap(text, width, len(line)-len(text))
		if section == "Examples:" {
			text = style.Faint(text)
		}
		lines[i] = entry[1] + style.Name(entry[2]) + gap + text
	}
	return strings.Join(lines, "\n")
}
