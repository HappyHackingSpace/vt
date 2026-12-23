package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/happyhackingspace/vt/internal/banner"
	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

// newUICommand creates the ui command.
func (c *CLI) newUICommand() *cobra.Command {
	return &cobra.Command{
		Use:   "ui",
		Args:  cobra.NoArgs,
		Short: "Find, start and stop labs on one screen",
		Long: `Find, start and stop labs on one screen.

Type to search, move with the arrow keys and press enter for the actions of the
selected lab: start, stop, logs, open in the browser, copy the address. Press
tab for the running labs and the playbooks. The screen stays open while a lab
starts or stops. Leaving it cancels a start that is not finished.

The right arrow opens the details of the selected lab, and the left arrow closes
them. ctrl+d and ctrl+u scroll the details and the logs.

The search looks for each word in the ID, the name and the tags. A word can also
name one field: severity:high, difficulty:easy, type:lab, cve:cve-2025,
status:running, health:unhealthy. ctrl+s sorts by severity, and ctrl+r downloads
the newest templates.

"vt list", "vt ps" and "vt playbook list" open the same screen on a terminal. Set VT_NO_TUI=1 to get their plain tables instead.`,
		Example: `  vt ui`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !interactive() {
				return errors.New("vt ui needs a terminal, use 'vt list --plain' or 'vt ps --plain' in a script")
			}
			if err := c.app.LoadTemplates(cmd.Context()); err != nil {
				return err
			}
			return c.runScreen(cmd.Context(), pageTemplates, "", nil)
		},
	}
}

// addPlainFlag adds the flag that keeps a list command out of the screen.
func addPlainFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("plain", false, "Print the table and do not open the screen")
}

// wantsScreen reports whether a list command opens the screen.
func wantsScreen(cmd *cobra.Command) (bool, error) {
	plain, err := cmd.Flags().GetBool("plain")
	return !plain && interactive(), err
}

// isTerminal is a variable so that a test can open the screen without a
// terminal.
var isTerminal = logger.IsTerminal

// interactive reports whether a person sits at the terminal: the input and
// the output are both terminals and the terminal can move the cursor.
func interactive() bool {
	return isTerminal(os.Stdin) && isTerminal(os.Stdout) &&
		os.Getenv("TERM") != "dumb" && os.Getenv("CI") == "" && os.Getenv("VT_NO_TUI") == ""
}

// runScreen shows the screen with the templates that match filter and tags. The
// labs start and stop in the background while it is open. Leaving the screen
// cancels what still runs and waits for its cleanup.
func (c *CLI) runScreen(ctx context.Context, first page, filter string, tags []string) error {
	jobsCtx, cancel := context.WithCancel(ctx)
	var jobs sync.WaitGroup
	var running atomic.Int32
	defer func() {
		cancel()
		if running.Load() > 0 {
			log.Info().Msg("canceling, this removes what the start created")
		}
		jobs.Wait()
	}()

	data := screenData{
		deployments: func() ([]provider.ListDeployment, error) { return c.deployments(ctx) },
		logs:        func(d provider.ListDeployment) (string, error) { return c.logs(ctx, d) },
		open:        openBrowser,
		start: func(args []string, messages chan<- jobMsg) {
			// Nobody reads the messages after the screen is closed.
			send := func(msg jobMsg) {
				select {
				case messages <- msg:
				case <-jobsCtx.Done():
				}
			}
			running.Add(1)
			jobs.Go(func() {
				err := runVT(jobsCtx, args, func(text string) { send(jobMsg{text: text}) })
				send(jobMsg{ended: true, err: err})
				running.Add(-1)
			})
		},
	}
	style := ui.NewStyle(os.Stdout)
	if style != (ui.Style{}) {
		data.logo = banner.Logo(2 * logoLines)
	}

	for {
		// An update changes the templates and the playbooks.
		data.templates = tmpl.GetFiltered(c.app.Templates, filter, tags)
		data.playbooks = nil
		for _, id := range slices.Sorted(maps.Keys(c.app.Playbooks)) {
			data.playbooks = append(data.playbooks, c.app.Playbooks[id])
		}

		chosen, err := showScreen(ctx, newScreen(data, first, style))
		if err != nil {
			return err
		}
		again, err := c.act(ctx, chosen)
		data.notice = ""
		if err != nil && chosen.kind == actionUpdate && ctx.Err() == nil {
			// The templates on the disk are as they were, so the screen stays.
			data.notice, err = "update failed: "+err.Error(), nil
		}
		if err != nil || !again {
			return err
		}
		first = chosen.page
	}
}

// showScreen is a variable so that a test can choose an action without a
// terminal.
var showScreen = runProgram

// runProgram runs the screen until the user leaves it. Nothing else may write
// to the terminal meanwhile, so the logs are off.
func runProgram(ctx context.Context, s screen, options ...tea.ProgramOption) (action, error) {
	previous, warnings := log.Logger, logrus.StandardLogger().Out
	log.Logger = zerolog.Nop()
	logrus.SetOutput(io.Discard)
	defer func() {
		log.Logger = previous
		logrus.SetOutput(warnings)
	}()

	final, err := tea.NewProgram(s, append(options, tea.WithContext(ctx))...).Run()
	if err != nil {
		return action{}, err
	}
	s, ok := final.(screen)
	if !ok {
		return action{}, fmt.Errorf("the screen ended with a %T", final)
	}
	return s.result, nil
}

// act does what the user chose on the screen. again is true when the screen
// must come back.
func (c *CLI) act(ctx context.Context, chosen action) (again bool, err error) {
	switch chosen.kind {
	case actionUpdate:
		return true, c.updateTemplates(ctx)
	case actionPrint:
		fmt.Println(ui.DetailsWidth(ui.NewStyle(os.Stdout), ui.Width(os.Stdout), chosen.item.fields...))
	}
	return false, nil
}

// executable is a variable so that a test can replace vt.
var executable = os.Executable

// cancelTimeout is how long a canceled start has for its cleanup.
const cancelTimeout = time.Minute

// runVT runs vt itself with args and gives each line that it prints to line. A
// separate process keeps the output of Compose and of the image builds, which
// write to the terminal on their own, out of the screen.
func runVT(ctx context.Context, args []string, line func(text string)) error {
	path, err := executable()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, path, args...) // #nosec G204 -- vt itself, and the ID is one argument
	// shortcut: Windows cannot send an interrupt, so there a canceled start is
	// killed and leaves its containers. Use a console event when a user needs it.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = cancelTimeout
	output := &lineWriter{line: line}
	cmd.Stdout, cmd.Stderr = output, output
	err = cmd.Run()
	output.flush()
	return err
}

// lineWriter gives each full line to line.
type lineWriter struct {
	line    func(text string)
	partial []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.partial = append(w.partial, p...)
	for {
		text, rest, found := bytes.Cut(w.partial, []byte("\n"))
		if !found {
			return len(p), nil
		}
		w.partial = rest
		w.line(string(text))
	}
}

// flush gives the last line, which can have no line break.
func (w *lineWriter) flush() {
	if len(w.partial) > 0 {
		w.line(string(w.partial))
		w.partial = nil
	}
}

// deployments returns the deployments of every provider. An error of one
// provider does not hide the deployments of the others.
func (c *CLI) deployments(ctx context.Context) ([]provider.ListDeployment, error) {
	var all []provider.ListDeployment
	var errs error
	for _, prov := range c.app.Providers {
		deployments, err := prov.List(ctx)
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("failed to list deployments from %s: %w", prov.Name(), err))
			continue
		}
		all = append(all, deployments...)
	}
	slices.SortFunc(all, func(a, b provider.ListDeployment) int { return strings.Compare(a.TemplateID, b.TemplateID) })
	return all, errs
}

func (c *CLI) logs(ctx context.Context, deployment provider.ListDeployment) (string, error) {
	prov, _ := c.app.GetProvider(deployment.ProviderName)
	reader, ok := prov.(provider.LogReader)
	if !ok {
		return "", fmt.Errorf("provider %s has no logs", deployment.ProviderName)
	}
	return reader.Logs(ctx, deployment.TemplateID, logLineCount)
}
