package ui

import (
	"io"
	"os"
	"strings"

	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"golang.org/x/term"
)

// detailWidth is where a long value of Details wraps.
const detailWidth = 90

// NewTable returns a table without borders that prints to out, one item on a
// line. On a terminal a row is cut at the terminal width, so the last column
// must hold what the reader can miss. A pipe or a file gets the full rows.
func NewTable(out io.Writer, headers ...string) table.Writer {
	return newTable(out, NewStyle(out), Width(out), headers)
}

func newTable(out io.Writer, style Style, width int, headers []string) table.Writer {
	t := table.NewWriter()
	t.SetOutputMirror(fitted{out, width})
	t.SetStyle(plain())

	row := make(table.Row, 0, len(headers))
	for _, header := range headers {
		row = append(row, style.Heading(strings.ToUpper(header)))
	}
	t.AppendHeader(row)
	return t
}

// Details returns "name  value" lines, one field on a line. It leaves out a
// field with an empty value and wraps a long value.
func Details(style Style, fields ...[2]string) string {
	return DetailsWidth(style, 0, fields...)
}

// DetailsWidth is Details for a terminal or a pane that is width columns wide. A
// width of 0 means no limit: a value then wraps at 90 columns.
func DetailsWidth(style Style, width int, fields ...[2]string) string {
	valueWidth := detailWidth
	if width > 0 {
		label := 0
		for _, field := range fields {
			if field[1] != "" {
				label = max(label, len(field[0]))
			}
		}
		// Two columns of indent, two between the name and the value.
		valueWidth = min(max(width-label-4, 20), detailWidth)
	}
	t := table.NewWriter()
	t.SetStyle(plain())
	t.SetColumnConfigs([]table.ColumnConfig{{Number: 2, WidthMax: valueWidth, WidthMaxEnforcer: wrapLines}})
	for _, field := range fields {
		if field[1] != "" {
			t.AppendRow(table.Row{style.Faint(field[0]), field[1]})
		}
	}
	lines := strings.Split(t.Render(), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight("  "+line, " ")
	}
	return strings.Join(lines, "\n")
}

// wrapLines breaks each line of s between words, and a line that starts with
// spaces keeps them on each part. text.WrapSoft alone joins the lines of a list
// into one paragraph and drops the spaces.
func wrapLines(s string, width int) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		words := strings.TrimLeft(line, " ")
		indent := line[:len(line)-len(words)]
		if len(indent) > width/2 { // too little room for the words
			words, indent = line, ""
		}
		wrapped := text.WrapSoft(words, width-len(indent))
		lines[i] = indent + strings.ReplaceAll(wrapped, "\n", "\n"+indent)
	}
	return strings.Join(lines, "\n")
}

// minWrap is the narrowest column that Wrap fills.
const minWrap = 20

// Wrap breaks s between words so that it fits in width columns when it starts
// at column indent. The next lines start at that column too. Wrap returns s
// unchanged when width is 0 or leaves too little room.
func Wrap(s string, width, indent int) string {
	if width-indent < minWrap || text.StringWidthWithoutEscSequences(s) <= width-indent {
		return s
	}
	lines := strings.Split(text.WrapSoft(s, width-indent), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n"+strings.Repeat(" ", indent))
}

// Width returns the number of columns of the terminal behind w, and 0 when w
// is not a terminal.
func Width(w io.Writer) int {
	file, ok := w.(*os.File)
	if !ok || !logger.IsTerminal(file) {
		return 0
	}
	width, _, err := term.GetSize(int(file.Fd())) // #nosec G115 -- a file descriptor fits an int
	if err != nil {
		return 0
	}
	return width
}

// plain is a table style with no border.
func plain() table.Style {
	return table.Style{
		Box:     table.BoxStyle{PaddingRight: "  "},
		Options: table.OptionsNoBordersAndSeparators,
	}
}

// fitted removes the spaces that pad the last column of each line and, when
// width is not 0, cuts a line that is longer than the terminal.
type fitted struct {
	out   io.Writer
	width int
}

func (w fitted) Write(p []byte) (int, error) {
	lines := strings.Split(string(p), "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, " ")
		// One column stays free: some terminals wrap a line that fills the row.
		if w.width > 1 && text.StringWidthWithoutEscSequences(line) > w.width-1 {
			line = text.Snip(line, w.width-1, "…")
		}
		lines[i] = line
	}
	if _, err := io.WriteString(w.out, strings.Join(lines, "\n")); err != nil {
		return 0, err
	}
	return len(p), nil
}
