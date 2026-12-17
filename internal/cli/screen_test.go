package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testStyle adds no color, so that a test can compare text.
var testStyle = ui.Style{}

var wide = tea.WindowSizeMsg{Width: 120, Height: 30}

// testData holds two templates, one playbook and a deployed vt-beta.
func testData() screenData {
	return screenData{
		templates: []tmpl.Template{
			{ID: "vt-alpha", Info: tmpl.Info{Name: "Alpha Shop", Description: "first lab", Tags: []string{"sqli"}, Difficulty: "Easy"}},
			{ID: "vt-beta", Info: tmpl.Info{
				Name: "Beta Blog", Description: "second lab", Tags: []string{"xss"}, Type: "CVE",
				Cve: "CVE-2025-1", Cvss: tmpl.Cvss{Score: "9.8", Severity: "Critical"},
			}},
		},
		playbooks: []tmpl.Playbook{{ID: "vt-pb-1", Info: tmpl.PlaybookInfo{Name: "Everything"}, Templates: []string{"vt-alpha", "vt-beta"}}},
		deployments: func() ([]provider.ListDeployment, error) {
			return []provider.ListDeployment{{
				TemplateID: "vt-beta", Status: "running", CreatedAt: time.Now(), ProviderName: "docker-compose",
				Addresses: []string{"127.0.0.1:8080 -> 80/tcp (web)"},
			}}, nil
		},
	}
}

// openScreen returns a screen that has its size and its first deployments.
func openScreen(t *testing.T, data screenData, first page, size tea.WindowSizeMsg) screen {
	t.Helper()
	s := newScreen(data, first, testStyle)
	return send(t, s, size, s.refresh())
}

// send gives the messages to the screen one after the other.
func send(t *testing.T, s screen, msgs ...tea.Msg) screen {
	t.Helper()
	for _, msg := range msgs {
		s, _ = update(t, s, msg)
	}
	return s
}

func update(t *testing.T, s screen, msg tea.Msg) (screen, tea.Cmd) {
	t.Helper()
	model, cmd := s.Update(msg)
	s, ok := model.(screen)
	require.True(t, ok, "Update must return a screen")
	return s, cmd
}

// openDetails is openScreen with the detail pane open.
func openDetails(t *testing.T, data screenData, first page, size tea.WindowSizeMsg) screen {
	t.Helper()
	return send(t, openScreen(t, data, first, size), press(tea.KeyRight))
}

func press(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

func typed(text string) []tea.Msg {
	var msgs []tea.Msg
	for _, r := range text {
		msgs = append(msgs, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return msgs
}

func content(s screen) string { return ansi.Strip(s.View().Content) }

func assertQuits(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	require.NotNil(t, cmd)
	assert.IsType(t, tea.QuitMsg{}, cmd())
}

// TestScreenTogglesTheDetails checks that the list starts with the whole
// terminal, and that the arrows open and close the details.
func TestScreenTogglesTheDetails(t *testing.T) {
	s := openScreen(t, testData(), pageTemplates, wide)
	assert.NotContains(t, content(s), "first lab")
	assert.NotContains(t, content(s), "│")

	s = send(t, s, press(tea.KeyRight))
	assert.Contains(t, content(s), "first lab")
	assert.Contains(t, content(s), "← close")
	assert.NotContains(t, content(send(t, s, press(tea.KeyLeft))), "first lab")

	// esc closes the details before it clears the search.
	s, cmd := update(t, send(t, s, typed("alpha")...), press(tea.KeyEscape))
	assert.Nil(t, cmd)
	assert.NotContains(t, content(s), "first lab")
	assert.Equal(t, "alpha", s.search.Value())

	// There is nothing to open without a selected item.
	s = send(t, send(t, s, typed("zzz")...), press(tea.KeyRight))
	assert.False(t, s.details)
}

// TestScreenColumns checks that the columns stand under their titles, that they
// do not move during a search and that an empty column is left out.
func TestScreenColumns(t *testing.T) {
	s := openScreen(t, testData(), pageTemplates, wide)
	for range 2 {
		lines := strings.Split(content(s), "\n")
		assert.Equal(t, "    ID        SEVERITY  NAME        LEVEL  TAGS", lines[2])
		s = send(t, s, typed("alpha")...)
	}
	lines := strings.Split(content(openScreen(t, testData(), pageTemplates, wide)), "\n")
	assert.Equal(t, "›   vt-alpha            Alpha Shop  easy   sqli", strings.TrimRight(lines[3], " "))
	assert.Equal(t, "  ● vt-beta   critical  Beta Blog          xss", strings.TrimRight(lines[4], " "))

	data := testData()
	data.templates = data.templates[:1]
	assert.Contains(t, content(openScreen(t, data, pageTemplates, wide)), "    ID        NAME")

	data = testData()
	data.templates[0].Info.Name = strings.Repeat("long ", 30)
	assert.Regexp(t, `long lo…  easy   sqli`, content(openScreen(t, data, pageTemplates, wide)))
}

// TestScreenShowsTheSelectedItem checks that the open details follow the
// selection, and where a narrow terminal shows them.
func TestScreenShowsTheSelectedItem(t *testing.T) {
	s := openDetails(t, testData(), pageTemplates, wide)
	assert.Contains(t, content(s), "first lab")
	assert.NotContains(t, content(s), "second lab")
	assert.True(t, s.View().AltScreen, "the screen must not stay in the scrollback")

	s = send(t, s, press(tea.KeyDown))
	assert.Contains(t, content(s), "second lab")
	assert.Contains(t, content(s), "127.0.0.1:8080", "a deployed template shows its address")

	s = send(t, s, tea.WindowSizeMsg{Width: 60, Height: 23})
	assert.Contains(t, content(s), "second lab")
	assert.NotContains(t, content(s), "Alpha Shop", "the details take the place of the list")

	// With enough lines the details are under the list.
	s = send(t, s, tea.WindowSizeMsg{Width: 60, Height: 24})
	list, details, found := strings.Cut(content(s), strings.Repeat("─", 60))
	require.True(t, found)
	assert.Contains(t, list, "vt-beta")
	assert.Contains(t, details, "second lab")
}

// TestScreenSearch checks that the first key starts the search and that no
// letter is a command.
func TestScreenSearch(t *testing.T) {
	open := openDetails(t, testData(), pageTemplates, wide)
	assert.Contains(t, content(open), "2/2")

	s := send(t, open, typed("xss")...)
	assert.Contains(t, content(s), "1/2")
	assert.Contains(t, content(s), "second lab", "the details follow the result")
	assert.NotContains(t, content(s), "vt-alpha")

	// Each word must match, in any order and any field.
	assert.Contains(t, content(send(t, open, typed("BLOG vt-b")...)), "1/2")
	assert.Contains(t, content(send(t, open, typed("blog sqli")...)), "0/2")

	// A new search selects its first result.
	s = send(t, send(t, open, press(tea.KeyDown)), typed("vt")...)
	assert.Contains(t, content(s), "first lab")

	// These letters are actions in the menu, but text here.
	s = send(t, open, typed("/qsxlop")...)
	assert.Contains(t, content(s), "/qsxlop")
	assert.Contains(t, content(s), "nothing matches")
	s = send(t, s, press(tea.KeyEnter))
	assert.False(t, s.menu, "there is nothing to act on")

	// The first esc closes the details, the next one clears the search, and the
	// last one leaves.
	s = send(t, s, press(tea.KeyEscape))
	s, cmd := update(t, s, press(tea.KeyEscape))
	assert.Nil(t, cmd)
	assert.Contains(t, content(s), "2/2")
	s, cmd = update(t, s, press(tea.KeyEscape))
	assertQuits(t, cmd)
	assert.Equal(t, actionNone, s.result.kind)
}

// TestScreenSearchesFields checks that "name:value" looks in one field, that the
// value alone works too and that a field name alone does not match everything.
func TestScreenSearchesFields(t *testing.T) {
	open := openScreen(t, testData(), pageTemplates, wide)
	for query, want := range map[string]string{
		"severity:critical": "vt-beta", "critical": "vt-beta", "cve": "vt-beta", "cve:cve-2025": "vt-beta",
		"type:cve severity:crit": "vt-beta", "status:running": "vt-beta", "difficulty:easy": "vt-alpha", "EASY": "vt-alpha",
	} {
		s := send(t, open, typed(query)...)
		assert.Contains(t, content(s), "1/2", query)
		assert.Equal(t, want, s.selected().id, query)
	}
}

// TestScreenSortsBySeverity checks that ctrl+s puts the worst one first, and that
// a second ctrl+s brings the order of the IDs back.
func TestScreenSortsBySeverity(t *testing.T) {
	ctrlS := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	s := openScreen(t, testData(), pageTemplates, wide)
	assert.Equal(t, "vt-alpha", s.selected().id)

	s = send(t, s, ctrlS)
	assert.Equal(t, "vt-beta", s.selected().id)
	assert.Contains(t, content(s), "by severity")
	assert.Contains(t, content(s), "vt-beta   critical  Beta Blog")

	// A refresh keeps the order.
	s = send(t, s, s.refresh(), press(tea.KeyDown))
	assert.Equal(t, "vt-alpha", s.selected().id)
	s = send(t, s, ctrlS)
	assert.Equal(t, "vt-alpha", s.selected().id)
	assert.NotContains(t, content(s), "by severity")
}

// TestSeverity checks that a template with only a score or only a severity is
// sorted and labeled like the others.
func TestSeverity(t *testing.T) {
	for cvss, want := range map[tmpl.Cvss]struct {
		name  string
		score float64
	}{
		{Score: "9.8", Severity: "Critical"}: {"critical", 9.8},
		{Score: " 5.3 "}:                     {"medium", 5.3},
		{Score: "7.0"}:                       {"high", 7},
		{Score: "0.1"}:                       {"low", 0.1},
		{Severity: "High"}:                   {"high", 7},
		{Score: "5.3", Severity: "critical"}: {"critical", 5.3},
		{Score: "n/a"}:                       {"", 0},
		{}:                                   {"", 0},
	} {
		name, score := severity(cvss)
		assert.Equal(t, want.name, name, "%+v", cvss)
		assert.InDelta(t, want.score, score, 0.001, "%+v", cvss)
	}
}

// TestScreenIsCompact checks that each item takes one line, that the screen is
// exactly as high as the terminal and that the keys stay visible.
func TestScreenIsCompact(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{wide, {Width: 60, Height: 10}, {Width: 40, Height: 40}, {Width: 20, Height: 6}} {
		lines := strings.Split(content(openScreen(t, testData(), pageTemplates, size)), "\n")
		assert.Len(t, lines, size.Height)
		assert.Contains(t, lines[3], "vt-alpha")
		assert.Contains(t, lines[4], "vt-beta")
		assert.Contains(t, lines[size.Height-1], "enter")
		for _, line := range lines {
			assert.LessOrEqual(t, ansi.StringWidth(line), size.Width, "%q", line)
		}
	}
}

// fakeStart records what the screen starts. The messages of a job come from the
// test.
func fakeStart(data *screenData) *[]string {
	var started []string
	data.start = func(args []string, _ chan<- jobMsg) { started = append(started, strings.Join(args, " ")) }
	return &started
}

// TestScreenActions checks which actions the menu offers and what they run. The
// screen stays open. An action that does not fit the state of the lab must do
// nothing.
func TestScreenActions(t *testing.T) {
	for name, tt := range map[string]struct {
		page  page
		moves int
		key   string
		want  []string
	}{
		"start a template":           {pageTemplates, 0, "s", []string{"start --id=vt-alpha"}},
		"stop needs a deployment":    {pageTemplates, 0, "x", nil},
		"stop from the templates":    {pageTemplates, 1, "x", []string{"stop --id=vt-beta --provider=docker-compose"}},
		"no start for a running lab": {pageTemplates, 1, "s", nil},
		"stop a running lab":         {pageRunning, 0, "x", []string{"stop --id=vt-beta --provider=docker-compose"}},
		"start a playbook":           {pagePlaybooks, 0, "s", []string{"playbook run --id=vt-pb-1"}},
		"stop a playbook":            {pagePlaybooks, 0, "x", []string{"playbook stop --id=vt-pb-1"}},
		"no address to copy":         {pageTemplates, 0, "y", nil},
		"an unknown key":             {pageRunning, 0, "z", nil},
	} {
		data := testData()
		started := fakeStart(&data)
		s := openScreen(t, data, tt.page, wide)
		for range tt.moves {
			s = send(t, s, press(tea.KeyDown))
		}
		s = send(t, s, press(tea.KeyEnter))
		require.True(t, s.menu, name)

		s = send(t, s, typed(tt.key)[0])
		assert.False(t, s.menu, name)
		assert.Empty(t, s.search.Value(), "%s: the key of an action is not text", name)
		assert.Equal(t, tt.want, *started, name)
		assert.Equal(t, actionNone, s.result.kind, "%s: the screen stays", name)
	}
}

func TestScreenPrints(t *testing.T) {
	s, cmd := update(t, send(t, openScreen(t, testData(), pageTemplates, wide), press(tea.KeyEnter)), typed("p")[0])
	assertQuits(t, cmd)
	assert.Equal(t, actionPrint, s.result.kind)
	assert.Equal(t, "vt-alpha", s.result.item.id)
}

// startAlpha returns a screen where vt-alpha starts.
func startAlpha(t *testing.T) screen {
	t.Helper()
	data := testData()
	fakeStart(&data)
	s := send(t, openScreen(t, data, pageTemplates, wide), press(tea.KeyEnter), typed("s")[0])
	require.Contains(t, s.jobs, "vt-alpha")
	return s
}

// TestScreenShowsAJob checks a start from the key to the address: the list stays
// usable, the last line shows the step and the lab cannot start twice.
func TestScreenShowsAJob(t *testing.T) {
	s := startAlpha(t)
	assert.Contains(t, content(s), "› ◌ vt-alpha")
	assert.Contains(t, content(s), "starting vt-alpha")

	s = send(t, s, jobMsg{id: "vt-alpha", text: "22:00:31 INF pulling images\x1b[2J"}, jobMsg{id: "vt-alpha", text: "  "})
	assert.Contains(t, content(s), "starting vt-alpha: pulling images")
	assert.NotContains(t, s.View().Content, "\x1b[2J")

	s = send(t, s, press(tea.KeyEnter))
	assert.NotContains(t, content(s), "s start")
	assert.NotContains(t, content(s), "p print", "print would leave the screen")
	s = send(t, send(t, s, press(tea.KeyEscape)), typed("beta")...)
	assert.Contains(t, content(s), "1/2", "the search works meanwhile")
	assert.Contains(t, content(s), "starting vt-alpha")

	s.data.deployments = func() ([]provider.ListDeployment, error) {
		return []provider.ListDeployment{{TemplateID: "vt-alpha", Status: "running", Addresses: []string{"127.0.0.1:3000 -> 80/tcp (web)"}}}, nil
	}
	s, cmd := update(t, s, jobMsg{id: "vt-alpha", ended: true})
	assert.Empty(t, s.jobs)
	require.NotNil(t, cmd)
	s, cmd = update(t, s, cmd())
	assert.Nil(t, cmd, "the refresh that repeats goes on alone")
	assert.Contains(t, content(s), "vt-alpha is running at http://127.0.0.1:3000")
	assert.Contains(t, content(s), "Running 1")
}

// TestScreenShowsAFailedJob checks that the user sees why a start failed.
func TestScreenShowsAFailedJob(t *testing.T) {
	failed := []tea.Msg{
		jobMsg{id: "vt-alpha", text: "22:00:31 ERR port 80 is taken"},
		jobMsg{id: "vt-alpha", text: "22:00:32 FTL cannot start"},
		jobMsg{id: "vt-alpha", ended: true, err: errors.New("exit status 1")},
	}
	s := send(t, startAlpha(t), failed...)
	assert.Contains(t, content(s), "starting vt-alpha failed: cannot start")
	assert.Contains(t, content(s), "port 80 is taken")
	assert.NotContains(t, content(send(t, s, press(tea.KeyEscape))), "port 80 is taken")

	// The output does not replace what the user looks at now.
	s = send(t, send(t, startAlpha(t), press(tea.KeyDown)), failed...)
	assert.Contains(t, content(s), "starting vt-alpha failed: cannot start")
	assert.NotContains(t, content(s), "port 80 is taken")

	s = send(t, startAlpha(t), jobMsg{id: "vt-alpha", ended: true, err: errors.New("no such file")})
	assert.Contains(t, content(s), "failed: no such file", "vt itself did not run")
}

// TestScreenAsksBeforeItCancelsAJob checks that one key cannot cancel a start.
func TestScreenAsksBeforeItCancelsAJob(t *testing.T) {
	for name, leave := range map[string]tea.KeyPressMsg{
		"esc": press(tea.KeyEscape), "ctrl+c": {Code: 'c', Mod: tea.ModCtrl}, "ctrl+r": {Code: 'r', Mod: tea.ModCtrl},
	} {
		s, cmd := update(t, startAlpha(t), leave)
		assert.Nil(t, cmd, name)
		assert.Contains(t, content(s), "press "+name+" again", name)

		// Another key means that the user stays.
		_, cmd = update(t, send(t, s, press(tea.KeyDown)), leave)
		assert.Nil(t, cmd, name)

		_, cmd = update(t, s, leave)
		assertQuits(t, cmd)
	}
}

func TestScreenStops(t *testing.T) {
	data := testData()
	fakeStart(&data)
	s := send(t, openScreen(t, data, pageRunning, wide), press(tea.KeyEnter), typed("x")[0])
	assert.Contains(t, content(s), "stopping vt-beta")
	s.data.deployments = func() ([]provider.ListDeployment, error) { return nil, nil }
	s, cmd := update(t, s, jobMsg{id: "vt-beta", ended: true})
	s = send(t, s, cmd())
	assert.Contains(t, content(s), "vt-beta is stopped")
	assert.Contains(t, content(s), "[Running 0]")
}

// TestScreenLogo checks that the logo and the keys stand above the list, and
// that a small terminal keeps its lines for the list.
func TestScreenLogo(t *testing.T) {
	data := testData()
	data.logo = []string{"L0", "L1", "L2", "L3", "L4"}
	lines := strings.Split(content(openScreen(t, data, pageTemplates, wide)), "\n")
	assert.Len(t, lines, wide.Height)
	assert.Contains(t, lines[0], " L0  vt")
	assert.Contains(t, lines[1], "enter actions")
	assert.Contains(t, lines[3], "[Templates]")
	assert.Contains(t, lines[4], "type to search")
	assert.Contains(t, lines[6], "vt-alpha")
	assert.Empty(t, strings.TrimSpace(lines[wide.Height-1]), "the keys are shown once")

	for _, small := range []tea.WindowSizeMsg{{Width: 89, Height: 40}, {Width: 120, Height: 23}} {
		assert.NotContains(t, content(openScreen(t, data, pageTemplates, small)), "L0")
	}
}

// TestScreenMenuFitsANarrowTerminal checks that the actions stay visible there.
func TestScreenMenuFitsANarrowTerminal(t *testing.T) {
	s := send(t, openScreen(t, testData(), pageRunning, tea.WindowSizeMsg{Width: 64, Height: 12}), press(tea.KeyEnter))
	assert.Contains(t, s.footer(), "x stop, delete data  p print")
	assert.LessOrEqual(t, ansi.StringWidth(s.footer()), 72)
	assert.Contains(t, content(s), "x stop, delete data")
	assert.Contains(t, send(t, s, wide).footer(), "vt-beta  o open")
}

// TestScreenMenuClosesWhenTheLabEnds checks that a refresh cannot put another
// lab under an open menu: "x" would then delete the wrong data.
func TestScreenMenuClosesWhenTheLabEnds(t *testing.T) {
	other := provider.ListDeployment{TemplateID: "vt-other", Status: "running"}
	beta := provider.ListDeployment{TemplateID: "vt-beta", Status: "running"}

	s := openScreen(t, testData(), pageRunning, wide)
	s = send(t, s, press(tea.KeyEnter), deploymentsMsg{deployments: []provider.ListDeployment{other}})
	assert.False(t, s.menu)

	// The selection follows the lab when another one appears above it.
	s = openScreen(t, testData(), pageRunning, wide)
	above := provider.ListDeployment{TemplateID: "vt-aaa", Status: "running"}
	s = send(t, s, press(tea.KeyEnter), deploymentsMsg{deployments: []provider.ListDeployment{above, beta}})
	assert.True(t, s.menu)
	assert.Equal(t, "vt-beta", s.selected().id)
}

// TestScreenPages checks that tab goes through the pages and that a lab whose
// template was deleted is still listed.
func TestScreenPages(t *testing.T) {
	data := testData()
	data.templates = data.templates[:1]
	s := openScreen(t, data, pageTemplates, wide)
	assert.Contains(t, content(s), "[Templates]")

	s = send(t, send(t, s, typed("alpha")...), press(tea.KeyTab))
	assert.Contains(t, content(s), "[Running 1]")
	assert.Contains(t, content(s), "vt-beta  127.0.0.1:8080", "the search of the other page is gone")

	s = send(t, s, press(tea.KeyTab))
	assert.Contains(t, content(s), "[Playbooks]")
	assert.Contains(t, content(s), "vt-pb-1  Everything  vt-alpha, vt-beta")
	assert.Contains(t, content(send(t, s, press(tea.KeyTab))), "[Templates]")
}

// TestScreenWithoutDocker checks that the templates stay usable and that the
// running page says what to do.
func TestScreenWithoutDocker(t *testing.T) {
	data := testData()
	data.deployments = func() ([]provider.ListDeployment, error) {
		return nil, errors.New("cannot connect to the Docker daemon")
	}
	s := openScreen(t, data, pageTemplates, wide)
	assert.Contains(t, content(s), "vt-alpha")

	s = send(t, s, press(tea.KeyTab))
	assert.Contains(t, content(s), "Start Docker")
	assert.Contains(t, content(s), "cannot connect to the Docker")
}

// TestScreenLogs checks that the logs replace the details, that esc brings the
// details back and that a lab cannot send escape codes to the terminal.
func TestScreenLogs(t *testing.T) {
	data := testData()
	data.logs = func(d provider.ListDeployment) (string, error) {
		return d.TemplateID + " says\t\x1b[31mhi\x1b]0;title\x07\x1b[0m\r\x9b2J", nil
	}
	for _, size := range []tea.WindowSizeMsg{wide, {Width: 60, Height: 20}} {
		s := openScreen(t, data, pageRunning, size)
		s, cmd := update(t, send(t, s, press(tea.KeyEnter)), typed("l")[0])
		require.NotNil(t, cmd)
		s = send(t, s, cmd())

		assert.Contains(t, s.View().Content, "vt-beta says hi")
		assert.NotContains(t, s.View().Content, "title")
		assert.NotContains(t, s.View().Content, "\x9b")
		assert.Len(t, strings.Split(content(s), "\n"), size.Height)

		// A refresh keeps the logs.
		s = send(t, s, s.refresh())
		assert.Contains(t, content(s), "vt-beta says")
		s = send(t, s, press(tea.KeyEscape))
		assert.NotContains(t, content(s), "says")
		assert.Contains(t, content(s), "[Running 1]")
	}
}

// TestScreenWithoutLogs checks the answers that are not logs: an error, a lab
// that printed nothing and logs that arrive after the user moved on.
func TestScreenWithoutLogs(t *testing.T) {
	for _, tt := range []struct {
		msg      logsMsg
		want     string
		logsOpen bool
	}{
		{logsMsg{id: "vt-beta", err: errors.New("daemon\nis down")}, "cannot read the logs: daemon is down", false},
		{logsMsg{id: "vt-beta", text: " \n"}, "the lab printed nothing", true},
		{logsMsg{id: "vt-alpha", text: "too late"}, "vt-beta", false},
	} {
		s := send(t, openScreen(t, testData(), pageRunning, wide), tt.msg)
		assert.Contains(t, content(s), tt.want)
		assert.Equal(t, tt.logsOpen, s.logsOf != "")
		assert.NotContains(t, content(s), "too late")
	}
}

// TestScreenScrollsTheDetails checks ctrl+d and ctrl+u, and that the next item
// starts at the top again.
func TestScreenScrollsTheDetails(t *testing.T) {
	data := testData()
	data.templates[0].Info.Description = strings.Repeat("a long line of text ", 200) + "the end"
	s := openDetails(t, data, pageTemplates, wide)
	assert.NotContains(t, content(s), "the end")

	for range 10 {
		s = send(t, s, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	}
	assert.Contains(t, content(s), "sqli")
	for range 10 {
		s = send(t, s, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	}
	assert.Zero(t, s.detail.YOffset())

	s = send(t, s, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}, press(tea.KeyDown))
	assert.Contains(t, content(s), "Beta Blog")
	assert.Zero(t, s.detail.YOffset())
}

// TestScreenWhenEmpty checks that each empty page says what to do next.
func TestScreenWhenEmpty(t *testing.T) {
	none := func() ([]provider.ListDeployment, error) { return nil, nil }
	for page, want := range map[page]string{
		pageTemplates: "press ctrl+r", pageRunning: "press tab to pick one", pagePlaybooks: "press ctrl+r",
	} {
		s := openScreen(t, screenData{deployments: none}, page, wide)
		assert.Contains(t, content(s), want)
		assert.Contains(t, content(s), "0/0")
	}
}

// TestScreenKeepsTheLastDeployments checks that a short failure of Docker does
// not empty the page, and that the next answer clears the error.
func TestScreenKeepsTheLastDeployments(t *testing.T) {
	s := openScreen(t, testData(), pageRunning, wide)
	s, cmd := update(t, s, deploymentsMsg{err: errors.New("timeout")})
	assert.NotNil(t, cmd, "the refresh goes on")
	assert.Contains(t, content(s), "[Running ?]")
	assert.Contains(t, content(s), "vt-beta")

	s = send(t, s, s.refresh())
	assert.Contains(t, content(s), "[Running 1]")
}

func TestScreenOpensTheBrowser(t *testing.T) {
	data := testData()
	var opened string
	data.open = func(url string) error { opened = url; return errors.New("no browser found") }
	s := send(t, openScreen(t, data, pageRunning, wide), press(tea.KeyEnter))

	s, cmd := update(t, s, typed("o")[0])
	require.NotNil(t, cmd)
	s = send(t, s, cmd())
	assert.Equal(t, "http://127.0.0.1:8080", opened)
	assert.Contains(t, content(s), "no browser found")
}

// TestScreenCopiesTheAddress checks that an address that is not a web page is
// copied too, without the part that names the container port.
func TestScreenCopiesTheAddress(t *testing.T) {
	for address, want := range map[string]string{
		"127.0.0.1:8080 -> 80/tcp (web)": "http://127.0.0.1:8080",
		"127.0.0.1:5353 -> 53/udp (dns)": "127.0.0.1:5353",
	} {
		data := testData()
		data.deployments = func() ([]provider.ListDeployment, error) {
			return []provider.ListDeployment{{TemplateID: "vt-beta", Status: "running", Addresses: []string{address}}}, nil
		}
		s, cmd := update(t, send(t, openScreen(t, data, pageRunning, wide), press(tea.KeyEnter)), typed("y")[0])
		require.NotNil(t, cmd)
		assert.Equal(t, want, fmt.Sprint(cmd()))
		assert.Contains(t, content(s), "clipboard: "+want)
	}
}

// TestScreenShowsHealth checks that a lab that is not ready says so in the list.
func TestScreenShowsHealth(t *testing.T) {
	for _, health := range []string{"unhealthy", "starting", "healthy"} {
		data := testData()
		data.deployments = func() ([]provider.ListDeployment, error) {
			return []provider.ListDeployment{{TemplateID: "vt-beta", Status: "running", Health: health}}, nil
		}
		s := openScreen(t, data, pageRunning, wide)
		assert.Regexp(t, `vt-beta +`+health, content(s))
		assert.Regexp(t, `Health +`+health, content(send(t, s, press(tea.KeyRight))))
	}
}

func TestBrowserURL(t *testing.T) {
	for want, addresses := range map[string][]string{
		"http://127.0.0.1:32768": {"127.0.0.1:53 -> 53/udp (dns)", "127.0.0.1:32768 -> 80/tcp (web)"},
		"https://[::1]:9443":     {"[::1]:9443 -> 8443/tcp (web)"},
		"":                       {"127.0.0.1:53 -> 53/udp (dns)"},
	} {
		assert.Equal(t, want, browserURL(addresses))
	}
}

// TestScreenUpdates checks that ctrl+r leaves the screen to download the
// templates, and that the screen then comes back with the new ones.
func TestScreenUpdates(t *testing.T) {
	s, cmd := update(t, openScreen(t, testData(), pagePlaybooks, wide), tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	assertQuits(t, cmd)
	assert.Equal(t, action{kind: actionUpdate, page: pagePlaybooks}, s.result)

	// The templates of the test are no git repository: the download must fail
	// before it changes them.
	c := newCLI(t, &fakeProvider{})
	_, err := c.act(t.Context(), s.result)
	assert.ErrorContains(t, err, "is not a git repository")
}

// TestUIWithoutTerminal checks that a script gets an error and never a screen.
func TestUIWithoutTerminal(t *testing.T) {
	root := newRoot(t, &fakeProvider{})
	root.SetArgs([]string{"ui"})
	captureStdout(t, func() { assert.ErrorContains(t, root.Execute(), "needs a terminal") })
}

// TestNoScreen checks the switches that keep the screen away on a terminal.
func TestNoScreen(t *testing.T) {
	fakeTerminal(t)
	require.True(t, interactive())
	for name, value := range map[string]string{"TERM": "dumb", "CI": "true", "VT_NO_TUI": "1"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			assert.False(t, interactive())
		})
	}
}

// TestJobOutputIsLimited checks that a job keeps the last lines only.
func TestJobOutputIsLimited(t *testing.T) {
	var j job
	for i := range jobOutputLines + 5 {
		j.add(strconv.Itoa(i))
	}
	assert.Len(t, j.output, jobOutputLines)
	assert.Equal(t, "5", j.output[0])
	assert.Equal(t, strconv.Itoa(jobOutputLines+4), j.step)
}
