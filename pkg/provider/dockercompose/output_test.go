package dockercompose

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeLine(t *testing.T, o *startOutput, line string) {
	t.Helper()
	_, err := o.Write([]byte(line + "\n"))
	require.NoError(t, err)
}

func TestStartOutputKeepsTail(t *testing.T) {
	var shown bytes.Buffer
	o := &startOutput{out: &shown}

	// Lines can arrive in pieces, and a progress bar ends its lines with \r.
	for _, piece := range []string{"first\nin two ", "pieces\n", "  \n", "bar 10%\rbar 90%\r", "open"} {
		n, err := o.Write([]byte(piece))
		assert.NoError(t, err)
		assert.Equal(t, len(piece), n)
	}
	assert.Equal(t, []string{"first", "in two pieces", "bar 10%", "bar 90%"}, o.tail)
	assert.Empty(t, shown.String(), "a quiet start shows no Compose line")

	for i := range 3 * tailLines {
		writeLine(t, o, fmt.Sprintf("line %d", i))
	}
	assert.Len(t, o.tail, tailLines)
	assert.Equal(t, fmt.Sprintf("line %d", 3*tailLines-1), o.tail[tailLines-1])

	o.printTail()
	assert.Contains(t, shown.String(), "  line 59\n")
	assert.NotContains(t, shown.String(), "first")
}

func TestStartOutputLive(t *testing.T) {
	var shown bytes.Buffer
	o := &startOutput{out: &shown, live: true, width: 30}

	o.setStep("building")
	writeLine(t, o, "#7 RUN apt-get install a-very-long-list-of-packages")

	frames := strings.Split(shown.String(), clearLine)
	last := frames[len(frames)-1]
	assert.True(t, strings.HasPrefix(last, "building: #7 RUN"), last)
	assert.LessOrEqual(t, len([]rune(last)), 29, "a longer line would wrap and break the redraw")
	assert.NotContains(t, shown.String(), "\n", "the status line is redrawn in place")

	o.done()
	assert.True(t, strings.HasSuffix(shown.String(), clearLine), "the status line is removed at the end")
}

func TestStartOutputVerbose(t *testing.T) {
	var shown bytes.Buffer
	o := &startOutput{out: &shown, live: true, verbose: true, width: 30}

	o.setStep("building")
	writeLine(t, o, "Container web  Started")
	assert.Equal(t, "Container web  Started\n", shown.String())
}
