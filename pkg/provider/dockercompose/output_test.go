package dockercompose

import (
	"bytes"
	"context"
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

// TestStartOutputHidesTheFlag checks that the flag of a lab stays out of the
// build output that vt shows: BuildKit names a step with the value of its build
// argument, for example "RUN echo FLAG{...} > /flag".
func TestStartOutputHidesTheFlag(t *testing.T) {
	const flag = "FLAG{0123456789abcdef0123456789abcdef}"
	for name, o := range map[string]*startOutput{
		"verbose": {verbose: true},
		"live":    {live: true, width: 200},
		"quiet":   {},
	} {
		var shown bytes.Buffer
		o.out = &shown
		o.hide(flag)
		writeLine(t, o, "#7 [7/8] RUN echo -n "+flag+" > /app/FLAG.txt")
		o.printTail()
		assert.Contains(t, shown.String(), "RUN echo -n FLAG{...} > /app/FLAG.txt", name)
		assert.NotContains(t, shown.String(), flag, name)
	}

	err := hiddenError{fmt.Errorf("failed to solve: %w: RUN echo %s", context.Canceled, flag), flag}
	assert.Equal(t, "failed to solve: context canceled: RUN echo FLAG{...}", err.Error())
	assert.ErrorIs(t, err, context.Canceled, "the error stays the same for the callers")
}
