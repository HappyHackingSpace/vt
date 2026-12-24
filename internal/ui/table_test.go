package ui

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestTableHasNoBorderAndFitsTheTerminal(t *testing.T) {
	render := func(width int) string {
		var out bytes.Buffer
		table := newTable(&out, Style{}, width, []string{"id", "tags"})
		table.AppendRow([]any{"vt-a", strings.Repeat("tag,", 40)})
		table.AppendRow([]any{"vt-b", "xss"})
		table.Render()
		return out.String()
	}

	full := render(0)
	assert.NotContains(t, full, "|")
	assert.NotContains(t, full, "+-")
	assert.True(t, strings.HasPrefix(full, "ID "), "the header is in capitals: %q", full)
	assert.Contains(t, full, strings.Repeat("tag,", 40), "a pipe gets the whole row")
	assert.NotContains(t, full, " \n", "no line ends with padding")

	for _, line := range strings.Split(strings.TrimRight(render(40), "\n"), "\n") {
		assert.Less(t, utf8.RuneCountInString(line), 40, "%q", line)
	}
	assert.Contains(t, render(40), "…\n", "the long row is cut")
	assert.Contains(t, render(40), "xss\n", "a row that fits has no mark")
}

func TestDetailsSkipsEmptyAndWraps(t *testing.T) {
	out := Details(Style{}, [2]string{"Name", "A"}, [2]string{"Fixed", ""}, [2]string{"Text", strings.Repeat("word ", 40)})

	assert.Contains(t, out, "  Name  A")
	assert.NotContains(t, out, "Fixed")
	assert.NotContains(t, out, "|")
	for _, line := range strings.Split(out, "\n") {
		assert.LessOrEqual(t, len(line), detailWidth+12, "%q", line)
	}
}

// TestDetailsWidthFitsThePane checks that no line of the details is wider
// than the pane.
func TestDetailsWidthFitsThePane(t *testing.T) {
	out := DetailsWidth(Style{}, 50,
		[2]string{"Description", strings.Repeat("word ", 40)},
		[2]string{"Link", "https://example.com/" + strings.Repeat("a", 80)},
	)

	for _, line := range strings.Split(out, "\n") {
		assert.LessOrEqual(t, len(line), 50, line)
	}
	assert.Contains(t, out, "  Description  word")
}

// TestDetailsKeepsTheLinesOfAList checks that a long item does not pull the
// next one into its paragraph.
func TestDetailsKeepsTheLinesOfAList(t *testing.T) {
	out := DetailsWidth(Style{}, 40, [2]string{"Items", strings.Repeat("first ", 8) + "\nsecond item\nthird"})
	assert.Contains(t, out, "\n         second item\n         third")
}

func TestWrap(t *testing.T) {
	const text = "one two three four five six seven"
	assert.Equal(t, "one two three four\n    five six seven", Wrap(text, 24, 4))
	assert.Equal(t, text, Wrap(text, 0, 4), "not a terminal")
	assert.Equal(t, text, Wrap(text, 23, 4), "too little room")
	assert.Equal(t, text, Wrap(text, len(text)+4, 4), "it fits")
}

// TestDetailsKeepsTheIndent checks that a wrapped step stays below its finding.
func TestDetailsKeepsTheIndent(t *testing.T) {
	out := DetailsWidth(Style{}, 40, [2]string{"Text", "Finding\n  1. Send the file to the upload page\n  2. Open it"})
	assert.Equal(t, `  Text  Finding
          1. Send the file to the upload
          page
          2. Open it`, out)

	// The longest label of "vt inspect" on a narrow terminal.
	out = DetailsWidth(Style{}, 40, [2]string{"Vulnerabilities", "Finding\n  1. Send the file to the page\n  2. Open it"})
	assert.Equal(t, `  Vulnerabilities  Finding
                     1. Send the file to
                     the page
                     2. Open it`, out)
}
