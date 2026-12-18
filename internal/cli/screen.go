package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/happyhackingspace/vt/pkg/provider"
	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/rs/zerolog/log"
)

const (
	// detailMinWidth is the narrowest terminal that shows open details next to
	// the list.
	detailMinWidth = 90
	// detailMinHeight is the lowest narrow terminal that shows open details under
	// the list. A lower one shows them in the place of the list.
	detailMinHeight = 24
	// refreshInterval is the pause between two looks at the deployments.
	refreshInterval = 3 * time.Second
	// keysHelp is the last line of the screen. The most important keys come
	// first: a narrow terminal cuts the rest.
	keysHelp = "enter actions  → details  tab page  esc back  ctrl+s sort  ctrl+r update"
)

// page is one of the lists of the screen.
type page int

const (
	pageTemplates page = iota
	pageRunning
	pagePlaybooks
	pageCount
)

// actionKind is what the user chose to do with an item.
type actionKind int

const (
	actionNone actionKind = iota
	actionPrint
	// actionUpdate downloads the newest templates.
	actionUpdate
)

// action is the result of the screen: what vt does after it is closed.
type action struct {
	kind actionKind
	item item
	page page
}

// columns holds the column titles of each page. The first column is the ID.
var columns = [pageCount][]string{
	pageTemplates: {"ID", "SEVERITY", "NAME", "LEVEL", "TAGS"},
	pageRunning:   {"ID", "HEALTH", "ADDRESS", "AGE", "NAME"},
	pagePlaybooks: {"ID", "NAME", "LABS"},
}

// maxColumnWidth is where a long name is cut, so that the next column stays
// visible. The last column has no limit: the terminal cuts it.
const maxColumnWidth = 48

// item is one line of a list: a template, a deployment or a playbook.
type item struct {
	id string
	// cells holds the text of each column of the page after the ID.
	cells []string
	// search is the lower-case text that the search looks in.
	search     string
	score      float64
	fields     [][2]string
	playbook   bool
	deployment *provider.ListDeployment
	// busy is true while a job starts or stops the item.
	busy bool
}

// FilterValue makes item a list.Item.
func (i item) FilterValue() string { return i.search }

// row draws an item on one line: the status and the columns.
type row struct {
	style ui.Style
	// widths holds the width of each column. An empty column has width 0 and is
	// left out.
	widths []int
}

func (r row) Height() int                         { return 1 }
func (r row) Spacing() int                        { return 0 }
func (r row) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (r row) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
	i, ok := listItem.(item)
	if !ok {
		return
	}
	cursor, status := " ", " "
	if i.deployment != nil {
		status = r.style.StatusSymbol(i.deployment.Status, "")
	}
	if i.busy {
		status = r.style.Warn("◌")
	}
	selected := index == m.Index()
	if selected {
		cursor = r.style.Name("›")
	}
	line := r.line(append([]string{i.id}, i.cells...), func(column int, text string) string {
		switch {
		case column == 0 && selected:
			return r.style.Name(text)
		case column == 0:
			return text
		case column == 1 && !i.playbook:
			return r.style.Level(text)
		case selected:
			return r.style.Heading(text)
		}
		return r.style.Faint(text)
	})
	if _, err := io.WriteString(w, ansi.Truncate(cursor+" "+status+" "+line, m.Width(), "…")); err != nil {
		log.Debug().Err(err).Msg("cannot draw a line of the list")
	}
}

// line puts the cells under each other. paint colors the text of a column.
func (r row) line(cells []string, paint func(column int, text string) string) string {
	var line strings.Builder
	for column, text := range cells {
		width := r.widths[column]
		if width == 0 {
			continue
		}
		if column < len(cells)-1 {
			text = ansi.Truncate(text, width, "…")
		}
		line.WriteString(paint(column, text))
		line.WriteString(strings.Repeat(" ", max(width-ansi.StringWidth(text), 0)+2))
	}
	return strings.TrimRight(line.String(), " ")
}

// screenData is what the screen shows and how it reaches the outside.
type screenData struct {
	templates []tmpl.Template
	playbooks []tmpl.Playbook
	// deployments reads what is deployed now.
	deployments func() ([]provider.ListDeployment, error)
	logs        func(provider.ListDeployment) (string, error)
	open        func(url string) error
	// start runs vt with args in the background. It sends each line that vt
	// prints, and then one message with ended set.
	start func(args []string, messages chan<- jobMsg)
	// logo is drawn above the list when the terminal has room for it.
	logo []string
	// notice is what the screen says when it opens, until the next key.
	notice string
}

// job is a start or a stop that runs in the background.
type job struct {
	// verb is "starting" or "stopping", and step is what vt printed last.
	verb, step string
	output     []string
	messages   chan jobMsg
}

// jobMsg is a line that the job with this ID printed, or its end.
type jobMsg struct {
	id, text string
	ended    bool
	err      error
}

// nextMessage waits for the next message of the job of the item id.
func (s screen) nextMessage(id string) tea.Cmd {
	messages := s.jobs[id].messages
	return func() tea.Msg {
		msg := <-messages
		msg.id = id
		return msg
	}
}

// jobOutputLines is how many lines of a job the screen keeps for an error.
const jobOutputLines = 200

// screen is the full-screen view of vt: a line with the pages, a search line
// and the list. The details of the selected item open next to the list.
type screen struct {
	data  screenData
	style ui.Style
	page  page

	search textinput.Model
	list   list.Model
	row    row
	detail viewport.Model
	width  int
	height int

	// details is true while the detail pane is open.
	details bool
	// shown is the ID of the item in the detail pane.
	shown string
	// logsOf is the ID of the deployment whose logs replace the details.
	logsOf string
	// menu is true while the last line offers the actions of the selected item.
	menu bool
	// bySeverity sorts the templates by severity and not by ID.
	bySeverity bool
	// notice replaces the help line until the next key. good says that it is a
	// success.
	notice string
	good   bool

	// jobs holds the running jobs by the ID of their item.
	jobs map[string]*job
	// leaving is true after the user tried to leave while a job runs. The next
	// key leaves when it is the same one.
	leaving string

	deployments []provider.ListDeployment
	listErr     error
	result      action
}

type deploymentsMsg struct {
	deployments []provider.ListDeployment
	err         error
	// started is the ID of the item that a job started, and empty for the
	// refresh that repeats. once is true for a refresh that does not repeat.
	started string
	once    bool
}

type logsMsg struct {
	id, text string
	err      error
}

type noticeMsg string

// Every letter belongs to the search, so outside the action menu a command is
// never a plain letter.
var (
	keyEnter      = key.NewBinding(key.WithKeys("enter"))
	keyBack       = key.NewBinding(key.WithKeys("esc"))
	keyQuit       = key.NewBinding(key.WithKeys("ctrl+c"))
	keyOpen       = key.NewBinding(key.WithKeys("right"))
	keyClose      = key.NewBinding(key.WithKeys("left"))
	keyNextPage   = key.NewBinding(key.WithKeys("tab"))
	keyPrevPage   = key.NewBinding(key.WithKeys("shift+tab"))
	keyScrollDown = key.NewBinding(key.WithKeys("ctrl+d"))
	keyScrollUp   = key.NewBinding(key.WithKeys("ctrl+u"))
	keySort       = key.NewBinding(key.WithKeys("ctrl+s"))
	keyUpdate     = key.NewBinding(key.WithKeys("ctrl+r"))
	keyMove       = key.NewBinding(key.WithKeys("up", "down", "pgup", "pgdown", "home", "end"))
)

func newScreen(data screenData, first page, style ui.Style) screen {
	l := list.New(nil, row{style: style}, 0, 0)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowPagination(false)
	l.SetShowHelp(false)
	l.SetFilteringEnabled(false)

	search := textinput.New()
	search.Placeholder = "type to search"
	search.Focus()

	detail := viewport.New()
	detail.SoftWrap = true

	s := screen{data: data, style: style, page: first, search: search, list: l, detail: detail, jobs: map[string]*job{}, notice: data.notice}
	s.fill("")
	return s
}

func (s screen) Init() tea.Cmd { return tea.Batch(textinput.Blink, s.refresh) }

// refresh reads the deployments. It runs outside Update.
func (s screen) refresh() tea.Msg {
	deployments, err := s.data.deployments()
	return deploymentsMsg{deployments: deployments, err: err}
}

// refreshOnce is refresh at the end of a job. started is the ID of the item that
// the job started, or empty.
func (s screen) refreshOnce(started string) tea.Cmd {
	return func() tea.Msg {
		deployments, err := s.data.deployments()
		return deploymentsMsg{deployments, err, started, true}
	}
}

func (s screen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height = msg.Width, msg.Height
		s.resize()
		return s, nil
	case deploymentsMsg:
		// After an error the last known deployments stay on the screen.
		if s.listErr = msg.err; msg.err == nil {
			s.deployments = msg.deployments
		}
		s.fill(s.selected().id)
		if msg.started != "" {
			s.showStarted(msg.started)
		}
		if msg.once {
			return s, nil
		}
		return s, tea.Tick(refreshInterval, func(time.Time) tea.Msg { return s.refresh() })
	case logsMsg:
		s.showLogs(msg)
		return s, nil
	case noticeMsg:
		s.notice, s.good = string(msg), false
		return s, nil
	case jobMsg:
		if msg.ended {
			return s.endJob(msg)
		}
		s.jobs[msg.id].add(msg.text)
		return s, s.nextMessage(msg.id)
	case tea.KeyPressMsg:
		s.notice, s.good = "", false
		if s.leaving != msg.String() {
			s.leaving = ""
		}
		if key.Matches(msg, keyQuit) {
			return s.leave(msg, action{})
		}
		if s.menu {
			return s.choose(msg)
		}
		if model, cmd, handled := s.command(msg); handled {
			return model, cmd
		}
	}

	before := s.search.Value()
	var cmd tea.Cmd
	s.search, cmd = s.search.Update(msg)
	if s.search.Value() != before {
		s.closeLogs()
		s.fill("")
	}
	return s, cmd
}

// command handles the keys that are not text. handled is false for text.
func (s screen) command(msg tea.KeyPressMsg) (model tea.Model, cmd tea.Cmd, handled bool) {
	switch {
	case key.Matches(msg, keyBack):
		switch {
		case s.logsOf != "":
			s.closeLogs()
		case s.details:
			s.setDetails(false)
		case s.search.Value() != "":
			s.search.Reset()
			s.fill("")
		default:
			model, cmd = s.leave(msg, action{})
			return model, cmd, true
		}
	case key.Matches(msg, keyEnter):
		s.menu = s.selected().id != ""
	case key.Matches(msg, keyOpen):
		s.closeLogs()
		s.setDetails(s.selected().id != "")
	case key.Matches(msg, keyClose):
		s.closeLogs()
		s.setDetails(false)
	case key.Matches(msg, keyNextPage):
		s.turn(1)
	case key.Matches(msg, keyPrevPage):
		s.turn(-1)
	case key.Matches(msg, keyScrollDown):
		s.detail.HalfPageDown()
	case key.Matches(msg, keyScrollUp):
		s.detail.HalfPageUp()
	case key.Matches(msg, keySort):
		s.bySeverity = !s.bySeverity
		s.closeLogs()
		s.fill("")
	case key.Matches(msg, keyUpdate):
		model, cmd = s.leave(msg, action{kind: actionUpdate, page: s.page})
		return model, cmd, true
	case key.Matches(msg, keyMove):
		s.closeLogs()
		s.list, cmd = s.list.Update(msg)
		s.show()
	default:
		return s, nil, false
	}
	return s, cmd, true
}

// leave ends the screen with result. Leaving cancels the running jobs, so while
// there is one the user must press the key twice.
func (s screen) leave(pressed tea.KeyPressMsg, result action) (tea.Model, tea.Cmd) {
	if len(s.jobs) > 0 && s.leaving == "" {
		s.leaving = pressed.String()
		s.notice = fmt.Sprintf("still %s, press %s again to cancel that and leave", s.jobsText(), s.leaving)
		return s, nil
	}
	s.result = result
	return s, tea.Quit
}

// startJob starts or stops an item in the background. verb is "starting" or
// "stopping".
func (s screen) startJob(selected item, verb string, args ...string) (tea.Model, tea.Cmd) {
	args = append(args, "--id="+selected.id)
	if selected.deployment != nil && selected.deployment.ProviderName != "" {
		args = append(args, "--provider="+selected.deployment.ProviderName)
	}
	s.jobs[selected.id] = &job{verb: verb, messages: make(chan jobMsg)}
	s.data.start(args, s.jobs[selected.id].messages)
	s.fill(selected.id)
	return s, s.nextMessage(selected.id)
}

// logPrefix is the time and the level of a log line, which the status line
// leaves out.
var logPrefix = regexp.MustCompile(`^\d\d:\d\d:\d\d [A-Z]{3} `)

// add keeps a line that vt printed.
func (j *job) add(text string) {
	text = strings.TrimSpace(printable(text))
	if text == "" {
		return
	}
	j.step = logPrefix.ReplaceAllString(text, "")
	j.output = append(j.output, text)
	if len(j.output) > jobOutputLines {
		j.output = j.output[1:]
	}
}

// endJob shows the result of a job. The output of one that failed opens like
// logs when its item is still selected.
func (s screen) endJob(msg jobMsg) (tea.Model, tea.Cmd) {
	ended := s.jobs[msg.id]
	delete(s.jobs, msg.id)
	s.fill(s.selected().id)
	s.leaving = ""

	if msg.err != nil {
		s.showLogs(logsMsg{id: msg.id, text: strings.Join(ended.output, "\n")})
		s.notice, s.good = fmt.Sprintf("%s %s failed: %s", ended.verb, msg.id, cmp.Or(ended.step, msg.err.Error())), false
		return s, s.refreshOnce("")
	}
	if ended.verb == "stopping" {
		s.notice, s.good = msg.id+" is stopped and its data is deleted", true
		return s, s.refreshOnce("")
	}
	return s, s.refreshOnce(msg.id)
}

// showStarted says that a lab runs and where it listens.
func (s *screen) showStarted(id string) {
	s.notice, s.good = id+" is running", true
	for _, d := range s.deployments {
		if d.TemplateID == id && len(d.Addresses) > 0 {
			s.notice += " at " + cmp.Or(browserURL(d.Addresses), hostAddress(d.Addresses[0]))
		}
	}
}

// jobsText names the running jobs and the last step of each.
func (s screen) jobsText() string {
	var texts []string
	for _, id := range slices.Sorted(maps.Keys(s.jobs)) {
		text := s.jobs[id].verb + " " + id
		if s.jobs[id].step != "" {
			text += ": " + s.jobs[id].step
		}
		texts = append(texts, text)
	}
	return strings.Join(texts, "  ")
}

func (s *screen) setDetails(open bool) {
	s.details = open
	s.resize()
}

// turn changes the page. Each page starts with an empty search.
func (s *screen) turn(by page) {
	s.page = (s.page + by + pageCount) % pageCount
	s.search.Reset()
	s.closeLogs()
	s.fill("")
}

// menuEntry is one action of the action menu.
type menuEntry struct{ key, label string }

// entries returns the actions that the selected item has now.
func (s screen) entries() []menuEntry {
	selected := s.selected()
	var entries []menuEntry
	add := func(key, label string) { entries = append(entries, menuEntry{key, label}) }

	running := selected.deployment != nil && selected.deployment.Status == "running"
	if !running && !selected.busy {
		add("s", "start")
	}
	if running && browserURL(selected.deployment.Addresses) != "" {
		add("o", "open")
	}
	if running && len(selected.deployment.Addresses) > 0 {
		add("y", "copy address")
	}
	if selected.deployment != nil {
		add("l", "logs")
	}
	if (selected.deployment != nil || selected.playbook) && !selected.busy {
		add("x", "stop, delete data")
	}
	// Print leaves the screen, which would cancel the jobs.
	if len(s.jobs) == 0 {
		add("p", "print")
	}
	return entries
}

// choose runs the action of the menu that the key names. Any other key closes
// the menu.
func (s screen) choose(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s.menu = false
	if !slices.ContainsFunc(s.entries(), func(e menuEntry) bool { return e.key == msg.String() }) {
		return s, nil
	}

	selected := s.selected()
	start, stop := []string{"start"}, []string{"stop"}
	if selected.playbook {
		start, stop = []string{"playbook", "run"}, []string{"playbook", "stop"}
	}
	switch msg.String() {
	case "s":
		return s.startJob(selected, "starting", start...)
	case "x":
		return s.startJob(selected, "stopping", stop...)
	case "p":
		return s.leave(msg, action{kind: actionPrint, item: selected, page: s.page})
	case "l":
		deployment := *selected.deployment
		s.notice = "reading the logs"
		return s, func() tea.Msg {
			text, err := s.data.logs(deployment)
			return logsMsg{selected.id, text, err}
		}
	case "o":
		url := browserURL(selected.deployment.Addresses)
		return s, func() tea.Msg {
			if err := s.data.open(url); err != nil {
				return noticeMsg(fmt.Sprintf("cannot open %s: %v", url, err))
			}
			return noticeMsg("opened " + url)
		}
	case "y":
		address := browserURL(selected.deployment.Addresses)
		if address == "" {
			address = hostAddress(selected.deployment.Addresses[0])
		}
		// The terminal does the copy and gives no answer.
		s.notice = "sent to the clipboard: " + address
		return s, tea.SetClipboard(address)
	}
	return s, nil
}

// items returns the items of the current page.
func (s screen) items() []item {
	deployed := make(map[string]*provider.ListDeployment, len(s.deployments))
	for i := range s.deployments {
		deployed[s.deployments[i].TemplateID] = &s.deployments[i]
	}

	var items []item
	switch s.page {
	case pagePlaybooks:
		for _, pb := range s.data.playbooks {
			items = append(items, item{
				id: pb.ID, cells: []string{pb.Info.Name, strings.Join(pb.Templates, ", ")}, playbook: true, fields: pb.Fields(),
				search: strings.ToLower(pb.ID + " " + pb.Info.Name + " " + strings.Join(pb.Templates, " ")),
			})
		}
	case pageRunning:
		for i := range s.deployments {
			// The template can be deleted, and the lab must stay stoppable.
			t := tmpl.Template{ID: s.deployments[i].TemplateID}
			if j := slices.IndexFunc(s.data.templates, func(known tmpl.Template) bool { return known.ID == t.ID }); j >= 0 {
				t = s.data.templates[j]
			}
			running := templateItem(t, &s.deployments[i])
			address := ""
			if addresses := s.deployments[i].Addresses; len(addresses) > 0 {
				address = hostAddress(addresses[0])
				if len(addresses) > 1 {
					address += fmt.Sprintf(" +%d", len(addresses)-1)
				}
			}
			running.cells = []string{s.deployments[i].Health, address, age(s.deployments[i].CreatedAt, time.Now()), t.Info.Name}
			items = append(items, running)
		}
		slices.SortFunc(items, func(a, b item) int { return strings.Compare(a.id, b.id) })
	default:
		for _, t := range s.data.templates {
			items = append(items, templateItem(t, deployed[t.ID]))
		}
		if s.bySeverity {
			// The templates are sorted by ID, and equal scores keep that order.
			slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(b.score, a.score) })
		}
	}
	return items
}

// templateItem returns the item of a template. deployment is nil when the
// template is not deployed.
func templateItem(t tmpl.Template, deployment *provider.ListDeployment) item {
	name, score := severity(t.Info.Cvss)
	i := item{
		id: t.ID, fields: t.Fields(), deployment: deployment, score: score,
		cells: []string{name, t.Info.Name, strings.ToLower(t.Info.Difficulty), strings.Join(t.Info.Tags, ", ")},
		search: t.ID + " " + t.Info.Name + " " + strings.Join(t.Info.Tags, " ") +
			searchField("type", t.Info.Type) + searchField("severity", name) +
			searchField("difficulty", t.Info.Difficulty) + searchField("cve", t.Info.Cve),
	}
	if deployment != nil {
		i.search += searchField("status", deployment.Status) + searchField("health", deployment.Health)
		i.fields = append(deploymentFields(*deployment), i.fields...)
	}
	i.search = strings.ToLower(i.search)
	return i
}

// deploymentFields returns what the details of a template say about its
// deployment, in the order that the details show.
func deploymentFields(deployment provider.ListDeployment) [][2]string {
	return [][2]string{
		{"Status", deployment.Status},
		{"Health", deployment.Health},
		{"Created", age(deployment.CreatedAt, time.Now())},
		{"Address", strings.Join(deployment.Addresses, "\n")},
	}
}

// searchField lets the search find a value alone and as "name:value". A field
// without a value adds nothing: the search "cve" must not find every template.
func searchField(name, value string) string {
	if value == "" {
		return ""
	}
	return " " + name + ":" + value
}

// severity returns the severity and the CVSS score of a template. Some templates
// have only one of them: the other one then comes from the CVSS rating scale.
func severity(cvss tmpl.Cvss) (string, float64) {
	scale := []struct {
		name   string
		lowest float64
	}{{"critical", 9}, {"high", 7}, {"medium", 4}, {"low", 0.1}}

	name := strings.ToLower(strings.TrimSpace(cvss.Severity))
	score, err := strconv.ParseFloat(strings.TrimSpace(cvss.Score), 64)
	for _, s := range scale {
		if err != nil && name == s.name {
			score = s.lowest
		}
		if name == "" && score >= s.lowest {
			name = s.name
		}
	}
	return name, score
}

// fill lists the items of the page that contain every word of the search, and
// selects the one with the ID keep, or the first one.
func (s *screen) fill(keep string) {
	words := strings.Fields(strings.ToLower(s.search.Value()))
	titles := columns[s.page]
	widths := make([]int, len(titles))
	var matched []list.Item
	index := 0
	for _, i := range s.items() {
		i.busy = s.jobs[i.id] != nil
		// The columns stay in their place while the user types, so every item of
		// the page counts here.
		for column, text := range append([]string{i.id}, i.cells...) {
			if text != "" {
				widths[column] = min(max(widths[column], ansi.StringWidth(text), len(titles[column])), maxColumnWidth)
			}
		}
		if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(i.search, word) }) {
			continue
		}
		if i.id == keep {
			index = len(matched)
		}
		matched = append(matched, i)
	}
	s.row = row{s.style, widths}
	s.list.SetDelegate(s.row)
	// The command that SetItems returns is only for the filter of the list.
	s.list.SetItems(matched)
	s.list.Select(index)
	// The lab under an open menu can end at any time.
	if s.selected().id != keep {
		s.menu = false
	}
	s.show()
}

// selected returns the selected item, or an empty one when the list is empty.
func (s screen) selected() item {
	if selected, ok := s.list.SelectedItem().(item); ok {
		return selected
	}
	return item{}
}

// show puts the selected item into the detail pane, unless logs are there.
func (s *screen) show() {
	if s.logsOf != "" {
		return
	}
	selected := s.selected()
	s.detail.SetContent(ui.DetailsWidth(s.style, s.detail.Width(), selected.fields...))
	if selected.id != s.shown {
		s.shown = selected.id
		s.detail.GotoTop()
	}
}

// showLogs puts the logs into the detail pane, at their end. Logs that arrive
// after the user moved on are dropped.
func (s *screen) showLogs(msg logsMsg) {
	s.notice, s.good = "", false
	if msg.id != s.selected().id {
		return
	}
	if msg.err != nil {
		s.notice = fmt.Sprintf("cannot read the logs: %v", msg.err)
		return
	}
	text := printable(msg.text)
	if strings.TrimSpace(text) == "" {
		text = "the lab printed nothing"
	}
	s.logsOf = msg.id
	s.resize()
	s.detail.SetContent(text)
	s.detail.GotoBottom()
}

func (s *screen) closeLogs() {
	if s.logsOf != "" {
		s.logsOf, s.shown = "", ""
		s.resize()
	}
}

// resize splits the terminal between the list and the pane for the details or
// the logs. The top, the column titles and the last line have their own lines.
func (s *screen) resize() {
	height := max(s.height-len(s.top())-2, 1)
	listWidth, listHeight := s.width, height
	detailWidth, detailHeight := 0, height
	switch {
	case !s.details && s.logsOf == "":
	case s.width >= detailMinWidth:
		listWidth = s.width * 2 / 5
		detailWidth = s.width - listWidth - 1 // one column is the border
	case s.logsOf != "" || s.height < detailMinHeight:
		listWidth, detailWidth = 0, s.width
	default:
		listHeight = height / 2
		detailWidth, detailHeight = s.width, height-listHeight-1 // one line is the border
	}
	s.list.SetSize(listWidth, listHeight)
	s.detail.SetWidth(detailWidth)
	s.detail.SetHeight(detailHeight)
	searchWidth := s.width - 4 // the prompt and the cursor
	if s.hasLogo() {
		searchWidth -= 2*logoLines + 3
	}
	s.search.SetWidth(max(searchWidth, 1))
	s.show()
}

func (s screen) View() tea.View {
	var panes []string
	if s.list.Width() > 0 {
		content := s.list.View()
		if len(s.list.Items()) == 0 {
			content = lipgloss.NewStyle().Padding(0, 2).Width(s.list.Width()).Render(s.emptyText())
		}
		panes = append(panes, lipgloss.NewStyle().
			Width(s.list.Width()).Height(s.list.Height()).MaxHeight(s.list.Height()).Render(content))
	}
	under := s.detail.Width() == s.width
	if s.detail.Width() > 0 {
		// The pane lets a wide character at the end of a line stand out.
		pane := lipgloss.NewStyle().MaxWidth(s.detail.Width() + 1)
		if under {
			pane = pane.MaxWidth(s.width)
		}
		if len(panes) > 0 {
			pane = pane.Border(lipgloss.NormalBorder(), under, false, false, !under).BorderForeground(lipgloss.BrightBlack)
		}
		panes = append(panes, pane.Render(s.detail.View()))
	}

	body := lipgloss.JoinHorizontal(lipgloss.Top, panes...)
	if under {
		body = lipgloss.JoinVertical(lipgloss.Left, panes...)
	}
	lines := append(s.top(), ansi.Truncate(s.titles(), s.width, ""), body, ansi.Truncate(s.footer(), s.width, "…"))
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}

// emptyText says why the list is empty.
func (s screen) emptyText() string {
	switch {
	case s.page == pageRunning && s.listErr != nil:
		return fmt.Sprintf("Docker does not answer. Start Docker, this page refreshes by itself.\n\n%v", s.listErr)
	case s.search.Value() != "":
		return "nothing matches"
	case s.page == pageRunning:
		return "no lab is deployed, press tab to pick one"
	}
	return "nothing here, press ctrl+r to download the templates"
}

// top returns the lines above the list: the pages and the search, and with room
// for it the logo and the keys too.
func (s screen) top() []string {
	lines := []string{s.header(), s.search.View()}
	if s.hasLogo() {
		lines = append([]string{
			s.style.Heading("vt") + s.style.Faint("  find, start and stop vulnerable labs"),
			s.style.Faint(keysHelp),
			"",
		}, lines...)
		for i, line := range lines {
			lines[i] = " " + s.data.logo[i] + "  " + line
		}
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, s.width, "…")
	}
	return lines
}

// logoLines is the height of the logo: one line for each line of text next to it.
const logoLines = 5

// hasLogo reports whether the logo is drawn. The list comes first, so a small
// terminal does not show it.
func (s screen) hasLogo() bool {
	return len(s.data.logo) == logoLines && s.width >= detailMinWidth && s.height >= detailMinHeight
}

// titles returns the line with the column titles.
func (s screen) titles() string {
	if len(s.list.Items()) == 0 || s.list.Width() == 0 {
		return ""
	}
	return "    " + s.row.line(columns[s.page], func(_ int, text string) string { return s.style.Faint(text) })
}

// header names the pages and says how many items match, for example "9/143".
func (s screen) header() string {
	running := fmt.Sprintf("Running %d", len(s.deployments))
	if s.listErr != nil {
		running = "Running ?"
	}
	var names []string
	for p, name := range []string{"Templates", running, "Playbooks"} {
		if page(p) == s.page {
			names = append(names, s.style.Heading("["+name+"]"))
		} else {
			names = append(names, s.style.Faint(" "+name+" "))
		}
	}
	count := fmt.Sprintf("  %d/%d", len(s.list.Items()), len(s.items()))
	if s.bySeverity && s.page == pageTemplates {
		count += "  by severity"
	}
	return strings.Join(names, " ") + s.style.Faint(count)
}

func (s screen) footer() string {
	switch {
	case s.notice != "":
		// An error of Docker can have several lines.
		notice := strings.Join(strings.Fields(printable(s.notice)), " ")
		if s.good {
			return s.style.Good(notice)
		}
		return s.style.Warn(notice)
	case s.menu:
		var parts []string
		for _, e := range s.entries() {
			parts = append(parts, s.style.Name(e.key)+" "+e.label)
		}
		menu := strings.Join(append(parts, s.style.Name("esc")+" back"), "  ")
		// The list marks the selected item too, so a narrow terminal shows the
		// actions and not the ID.
		if title := s.style.Heading(s.selected().id) + "  "; ansi.StringWidth(title+menu) <= s.width {
			menu = title + menu
		}
		return menu
	case len(s.jobs) > 0:
		return s.style.Warn("◌ " + s.jobsText())
	case s.logsOf != "":
		return s.style.Faint("logs of " + s.logsOf + "  esc back  ctrl+d/u scroll")
	}
	if s.details {
		return s.style.Faint("enter actions  ← close  ↑↓ move  ctrl+d/u scroll")
	}
	if s.hasLogo() {
		return ""
	}
	return s.style.Faint(keysHelp)
}

// printable removes escape codes and control characters: a lab chooses what it
// prints, and that must not reach the terminal of the user.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r != '\n' && unicode.IsControl(r):
			return -1
		}
		return r
	}, ansi.Strip(text))
}

// hostAddress returns the part of a published address that a client connects
// to: "127.0.0.1:32768" of "127.0.0.1:32768 -> 80/tcp (web)".
func hostAddress(address string) string {
	host, _, _ := strings.Cut(address, " ")
	return host
}

// browserURL returns the URL of the first TCP address, or "" without one.
func browserURL(addresses []string) string {
	for _, address := range addresses {
		// "127.0.0.1:32768 -> 80/tcp (web)"
		host, target, _ := strings.Cut(address, " -> ")
		port, _, isTCP := strings.Cut(target, "/tcp")
		if !isTCP {
			continue
		}
		if port == "443" || port == "8443" {
			return "https://" + host
		}
		return "http://" + host
	}
	return ""
}

// openBrowser opens url, which vt builds from a published address, in the
// browser of the user.
func openBrowser(url string) error {
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	}
	if _, err := exec.LookPath(name); err != nil {
		return errors.New("no browser found")
	}
	return exec.Command(name, args...).Run() // #nosec G204 -- fixed program, the URL is an address of Docker
}
