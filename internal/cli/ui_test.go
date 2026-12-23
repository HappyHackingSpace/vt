package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/happyhackingspace/vt/pkg/provider"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeTerminal makes the commands believe that a person sits at a terminal. The
// null device takes what they print.
func fakeTerminal(t *testing.T) {
	t.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	require.NoError(t, err)
	stdin, stdout, original := os.Stdin, os.Stdout, isTerminal
	os.Stdin, os.Stdout = null, null
	isTerminal = func(*os.File) bool { return true }
	t.Cleanup(func() {
		os.Stdin, os.Stdout, isTerminal = stdin, stdout, original
		assert.NoError(t, null.Close())
	})

	t.Setenv("TERM", "xterm")
	t.Setenv("CI", "")
	t.Setenv("VT_NO_TUI", "")
}

// fakeScreen replaces the screen. Each time the screen opens, the next function
// gets it and returns what the user chose.
func fakeScreen(t *testing.T, visits ...func(s screen) action) {
	t.Helper()
	original, count := showScreen, 0
	showScreen = func(_ context.Context, s screen, _ ...tea.ProgramOption) (action, error) {
		require.Less(t, count, len(visits), "the screen opened too often")
		count++
		return visits[count-1](s), nil
	}
	t.Cleanup(func() {
		showScreen = original
		assert.Len(t, visits, count, "the screen did not open often enough")
	})
}

// TestCommandsOpenTheScreen checks which page each command opens, that the
// filters of list count there too, and that --plain keeps the screen away.
func TestCommandsOpenTheScreen(t *testing.T) {
	deployed := []provider.ListDeployment{{TemplateID: "vt-a", Status: "running"}}
	for args, want := range map[string]struct {
		page      page
		templates int
	}{
		"ui":                    {pageTemplates, 1},
		"list":                  {pageTemplates, 1},
		"list --filter vt-a":    {pageTemplates, 1},
		"list --tags t":         {pageTemplates, 1},
		"ps":                    {pageRunning, 1},
		"status":                {pageRunning, 1},
		"playbook list":         {pagePlaybooks, 1},
		"list --plain":          {templates: -1},
		"list --filter nope":    {templates: -1},
		"ps --plain":            {templates: -1},
		"playbook list --plain": {templates: -1},
	} {
		t.Run(args, func(t *testing.T) {
			fakeTerminal(t)
			if want.templates < 0 {
				fakeScreen(t)
			} else {
				fakeScreen(t, func(s screen) action {
					assert.Equal(t, want.page, s.page)
					assert.Len(t, s.data.templates, want.templates)
					assert.Len(t, s.data.playbooks, 1)
					return action{}
				})
			}
			root := newRoot(t, &fakeProvider{deployments: deployed})
			root.SetArgs(strings.Fields(args))
			assert.NoError(t, root.Execute())
		})
	}
}

// TestPsOpensWithoutTemplates checks that ps shows the labs when the templates
// are not on the disk, and that it does not download them.
func TestPsOpensWithoutTemplates(t *testing.T) {
	fakeTerminal(t)
	fakeScreen(t, func(s screen) action {
		assert.Empty(t, s.data.templates)
		return action{}
	})
	path := filepath.Join(t.TempDir(), "missing")
	root := newRootAt(path, &fakeProvider{deployments: []provider.ListDeployment{{TemplateID: "vt-a"}}})
	root.SetArgs([]string{"ps"})
	require.NoError(t, root.Execute())
	assert.NoDirExists(t, path)
}

// fakeVT replaces the vt that the screen runs with a shell script.
func fakeVT(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake vt is a shell script")
	}
	path := filepath.Join(t.TempDir(), "vt")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700)) // #nosec G306 -- it must be executable
	original := executable
	executable = func() (string, error) { return path, nil }
	t.Cleanup(func() { executable = original })
}

func TestRunVT(t *testing.T) {
	fakeVT(t, `echo "args: $*"; echo problem >&2; printf 'no line break'; exit 3`)
	var lines []string
	err := runVT(t.Context(), []string{"start", "--id=vt-a"}, func(text string) { lines = append(lines, text) })
	assert.ErrorContains(t, err, "exit status 3")
	assert.Equal(t, []string{"args: start --id=vt-a", "problem", "no line break"}, lines)
}

// TestLeavingCancelsTheJobs checks that a start which is not finished gets an
// interrupt and the time to clean up before vt ends.
func TestLeavingCancelsTheJobs(t *testing.T) {
	done := filepath.Join(t.TempDir(), "cleaned")
	fakeVT(t, `trap 'echo yes > "`+done+`"; exit 1' INT; echo ready; while :; do sleep 0.05; done`)
	fakeScreen(t, func(s screen) action {
		messages := make(chan jobMsg)
		s.data.start([]string{"start"}, messages)
		assert.Equal(t, "ready", (<-messages).text)
		return action{} // the screen closes and nobody reads the messages
	})
	require.NoError(t, newCLI(t, &fakeProvider{}).runScreen(t.Context(), pageTemplates, "", nil))
	assert.FileExists(t, done)
}

// TestScreenEndsAfterPrint checks that print closes the screen and writes the
// details of the item.
func TestScreenEndsAfterPrint(t *testing.T) {
	fakeScreen(t, func(screen) action {
		return action{kind: actionPrint, item: item{id: "vt-a", fields: [][2]string{{"ID", "vt-a"}}}}
	})
	c := newCLI(t, &fakeProvider{})
	var err error
	out := captureStdout(t, func() { err = c.runScreen(t.Context(), pageTemplates, "", nil) })
	assert.NoError(t, err)
	assert.Equal(t, "  ID  vt-a\n", out)
}

// TestScreenStaysAfterFailedUpdate checks that an update that fails does not
// close the screen: the templates on the disk still work. The screen comes
// back on the same page and says why the update failed.
func TestScreenStaysAfterFailedUpdate(t *testing.T) {
	update := func(screen) action { return action{kind: actionUpdate, page: pagePlaybooks} }
	var notices []string
	look := func(next action) func(s screen) action {
		return func(s screen) action {
			assert.Equal(t, pagePlaybooks, s.page)
			assert.NotEmpty(t, s.data.templates, "the templates are still there")
			notices = append(notices, s.notice)
			return next
		}
	}
	fakeScreen(t, update, look(action{kind: actionPrint, item: item{fields: [][2]string{{"ID", "vt-a"}}}}))
	c := newCLI(t, &fakeProvider{})
	require.NoError(t, c.app.LoadTemplates(t.Context()))
	captureStdout(t, func() { assert.NoError(t, c.runScreen(t.Context(), pageTemplates, "", nil)) })
	require.Len(t, notices, 1)
	assert.Contains(t, notices[0], "update failed")
	assert.Contains(t, notices[0], "is not a git repository")

	// A canceled command still ends.
	ctx, cancel := context.WithCancel(t.Context())
	fakeScreen(t, func(screen) action { cancel(); return action{kind: actionUpdate} })
	assert.Error(t, newCLI(t, &fakeProvider{}).runScreen(ctx, pageTemplates, "", nil))
}

// TestScreenReadsTheProvider checks that the screen gets the deployments and
// the logs from the provider, and an error when the provider has no logs.
func TestScreenReadsTheProvider(t *testing.T) {
	listed := []provider.ListDeployment{{TemplateID: "vt-b"}, {TemplateID: "vt-a", ProviderName: "docker-compose"}}
	for name, withLogs := range map[string]bool{"with logs": true, "without logs": false} {
		t.Run(name, func(t *testing.T) {
			fakeScreen(t, func(s screen) action {
				deployments, err := s.data.deployments()
				assert.NoError(t, err)
				require.Len(t, deployments, 2)
				assert.Equal(t, "vt-a", deployments[0].TemplateID, "sorted by ID")

				text, err := s.data.logs(deployments[0])
				if withLogs {
					assert.NoError(t, err)
					assert.Contains(t, text, "hello")
				} else {
					assert.ErrorContains(t, err, "has no logs")
				}
				return action{}
			})
			c := newCLI(t, &fakeProvider{deployments: listed})
			if withLogs {
				c.app.Providers["docker-compose"] = &loggingProvider{fakeProvider: fakeProvider{deployments: listed}}
			}
			assert.NoError(t, c.runScreen(t.Context(), pageTemplates, "", nil))
		})
	}
}

// runKeys runs the real Bubble Tea program, types keys and returns the result
// and what the program wrote to the terminal.
func runKeys(ctx context.Context, t *testing.T, data screenData, keys ...string) (action, string, error) {
	t.Helper()
	reader, writer := io.Pipe()
	go func() {
		for _, key := range keys {
			// A pause keeps esc apart from the next key: together they are alt+key.
			time.Sleep(100 * time.Millisecond)
			if _, err := io.WriteString(writer, key); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { assert.NoError(t, writer.Close()) })

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var out bytes.Buffer
	chosen, err := runProgram(ctx, newScreen(data, pageTemplates, testStyle), tea.WithInput(reader), tea.WithOutput(&out),
		tea.WithWindowSize(120, 30), tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	return chosen, out.String(), err
}

// TestProgram checks the screen as the user runs it: bytes from a keyboard go
// in, an action comes out, and the terminal gets its old content back.
func TestProgram(t *testing.T) {
	const enter, esc, tab, down, ctrlC, ctrlR = "\r", "\x1b", "\t", "\x1b[B", "\x03", "\x12"
	for name, tt := range map[string]struct {
		keys []string
		want actionKind
		id   string
	}{
		"search and print":     {[]string{"alpha", enter, "p"}, actionPrint, "vt-alpha"},
		"move and print":       {[]string{down, enter, "p"}, actionPrint, "vt-beta"},
		"second page":          {[]string{tab, enter, "p"}, actionPrint, "vt-beta"},
		"last page":            {[]string{tab, tab, enter, "p"}, actionPrint, "vt-pb-1"},
		"update":               {[]string{ctrlR}, actionUpdate, ""},
		"esc leaves":           {[]string{esc}, actionNone, ""},
		"details, esc, leaves": {[]string{"\x1b[C", esc, esc}, actionNone, ""},
		"esc clears, leaves":   {[]string{"alpha", esc, esc}, actionNone, ""},
		"ctrl+c in the menu":   {[]string{enter, ctrlC}, actionNone, ""},
		"ctrl+c in a search":   {[]string{"al", ctrlC}, actionNone, ""},
	} {
		t.Run(name, func(t *testing.T) {
			chosen, out, err := runKeys(t.Context(), t, testData(), tt.keys...)
			require.NoError(t, err)
			assert.Equal(t, tt.want, chosen.kind)
			assert.Equal(t, tt.id, chosen.item.id)
			assert.Contains(t, out, ansi.SetModeAltScreenSaveCursor)
			assert.Contains(t, out, ansi.ResetModeAltScreenSaveCursor, "the old content of the terminal comes back")
			assert.Contains(t, out, "vt-alpha")
		})
	}
}

// TestProgramRunsAJob starts a lab in the real program. The screen must show its
// end and stay open until the user leaves.
func TestProgramRunsAJob(t *testing.T) {
	data := testData()
	var args []string
	data.start = func(started []string, messages chan<- jobMsg) {
		args = started
		go func() {
			messages <- jobMsg{text: "pulling images"}
			messages <- jobMsg{ended: true}
		}()
	}
	chosen, out, err := runKeys(t.Context(), t, data, "alpha", "\r", "s", "", "", "\x03")
	require.NoError(t, err)
	assert.Equal(t, []string{"start", "--id=vt-alpha"}, args)
	assert.Equal(t, actionNone, chosen.kind)
	assert.Contains(t, out, "is running")
}

// TestProgramSilencesTheLog checks that a log line cannot break the screen, and
// that the log works again afterwards.
func TestProgramSilencesTheLog(t *testing.T) {
	var logs bytes.Buffer
	original := log.Logger
	log.Logger = log.Output(&logs)
	t.Cleanup(func() { log.Logger = original })

	data := testData()
	list := data.deployments
	data.deployments = func() ([]provider.ListDeployment, error) {
		log.Error().Msg("while the screen is open")
		return list()
	}
	_, _, err := runKeys(t.Context(), t, data, "a", "\x03")
	require.NoError(t, err)
	log.Error().Msg("after the screen")
	assert.NotContains(t, logs.String(), "while the screen is open")
	assert.Contains(t, logs.String(), "after the screen")
}

func TestProgramStopsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err := runKeys(ctx, t, testData())
	assert.ErrorIs(t, err, context.Canceled)
}

// TestScreenSurvivesAnyKey presses random keys at random terminal sizes. The
// screen must never panic and never draw more than the terminal holds: a line
// that is too long or too many lines break the whole picture.
func TestScreenSurvivesAnyKey(t *testing.T) {
	keys := []tea.KeyPressMsg{
		press(tea.KeyEnter), press(tea.KeyEscape), press(tea.KeyTab), {Code: tea.KeyTab, Mod: tea.ModShift},
		press(tea.KeyUp), press(tea.KeyDown), press(tea.KeyPgUp), press(tea.KeyPgDown), press(tea.KeyHome), press(tea.KeyEnd),
		press(tea.KeyBackspace), press(tea.KeyLeft), press(tea.KeyRight), press(tea.KeyRight), {Code: 'd', Mod: tea.ModCtrl}, {Code: 'u', Mod: tea.ModCtrl},
		{Code: 's', Mod: tea.ModCtrl}, {Code: 'a', Text: "a"}, {Code: 'l', Text: "l"}, {Code: 'o', Text: "o"},
		{Code: 'y', Text: "y"}, {Code: 's', Text: "s"}, {Code: 'x', Text: "x"}, press(tea.KeyEnter), {Code: 'ş', Text: "ş"}, {Code: '世', Text: "世"}, {Code: ' ', Text: " "},
	}
	data := testData()
	data.logs = func(provider.ListDeployment) (string, error) {
		return strings.Repeat("a long line 世界 ", 40) + "\nshort\n", nil
	}
	data.open = func(string) error { return errors.New("no browser\nfound") }
	data.logo = []string{"logo", "logo", "logo", "logo", "logo"}
	data.start = func([]string, chan<- jobMsg) {}
	list := data.deployments

	for seed := range uint64(12) {
		random := rand.New(rand.NewPCG(seed, 0)) // #nosec G404 -- a test that can be repeated
		data.deployments = func() ([]provider.ListDeployment, error) {
			if random.IntN(3) == 0 {
				return nil, errors.New("Docker is gone")
			}
			return list()
		}
		size := wide
		s := openScreen(t, data, pageTemplates, size)
		var pressed []string
		for range 150 {
			var cmd tea.Cmd
			switch random.IntN(14) {
			case 2, 3:
				for id := range s.jobs {
					msg := jobMsg{id: id, text: "22:00:00 INF a step 世界", ended: random.IntN(3) == 0}
					if random.IntN(2) == 0 {
						msg.err = errors.New("exit status 1")
					}
					s = send(t, s, msg)
					pressed = append(pressed, "job")
				}
			case 0:
				size = tea.WindowSizeMsg{Width: 10 + random.IntN(150), Height: 5 + random.IntN(50)}
				s = send(t, s, size)
				pressed = append(pressed, fmt.Sprintf("%dx%d", size.Width, size.Height))
			case 1:
				s = send(t, s, s.refresh())
				pressed = append(pressed, "refresh")
			default:
				key := keys[random.IntN(len(keys))]
				pressed = append(pressed, key.String())
				s, cmd = update(t, s, key)
			}
			// Logs, the browser and the clipboard answer with a message.
			if s.notice != "" && cmd != nil {
				s = send(t, s, cmd())
			}

			lines := strings.Split(s.View().Content, "\n")
			require.Len(t, lines, size.Height, "seed %d: %v", seed, pressed)
			for _, line := range lines {
				require.LessOrEqual(t, ansi.StringWidth(line), size.Width, "seed %d: %v: %q", seed, pressed, line)
			}
		}
	}
}

// TestOpenBrowser checks that the URL reaches the program of the system that
// opens the browser.
func TestOpenBrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake browser is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	assert.ErrorContains(t, openBrowser("http://127.0.0.1:1"), "no browser found")

	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	script := "#!/bin/sh\necho \"$@\" > \"" + dir + "/url\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700)) // #nosec G306 -- it must be executable
	require.NoError(t, openBrowser("http://127.0.0.1:1"))
	url, err := os.ReadFile(filepath.Join(dir, "url")) // #nosec G304 -- test file
	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:1\n", string(url))
}
