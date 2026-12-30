package dockercompose

import (
	"bytes"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/happyhackingspace/vt/internal/logger"
	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/rs/zerolog/log"
	"golang.org/x/term"
)

// tailLines is how many output lines a failed start shows.
const tailLines = 20

// hiddenFlag stands for the flag of a lab in what vt shows.
const hiddenFlag = "FLAG{...}"

// clearLine moves the cursor to the start of the line and erases the line.
const clearLine = "\r\x1b[K"

// startOutput receives what Compose and the image build print during a start.
// vt does not pass these lines on: on a terminal it redraws one status line,
// elsewhere it logs only the steps. It keeps the last lines and shows them
// when the start fails. With debug verbosity it prints every line as it is.
type startOutput struct {
	mu      sync.Mutex
	out     io.Writer
	live    bool // out is a terminal that can redraw a line
	verbose bool
	width   int // columns of the terminal
	style   ui.Style
	step    string
	partial []byte
	tail    []string
	secret  string // the flag of the lab, which no line shows
}

// newStartOutput returns a startOutput that reports to out.
func newStartOutput(out io.Writer) *startOutput {
	o := &startOutput{out: out, verbose: log.Debug().Enabled(), width: 80, style: ui.NewStyle(out)}
	if file, ok := out.(*os.File); ok && logger.IsTerminal(file) && os.Getenv("TERM") != "dumb" {
		o.live = true
		if width, _, err := term.GetSize(int(file.Fd())); err == nil && width > 0 { // #nosec G115 -- a file descriptor fits an int
			o.width = width
		}
	}
	return o
}

// Write takes the output in pieces of any size and handles each full line.
// A carriage return ends a line too, because progress bars use it.
func (o *startOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.partial = append(o.partial, p...)
	for {
		i := bytes.IndexAny(o.partial, "\r\n")
		if i < 0 {
			return len(p), nil
		}
		line := strings.TrimSpace(string(o.partial[:i]))
		o.partial = o.partial[i+1:]
		if line == "" {
			continue
		}
		if o.secret != "" {
			line = strings.ReplaceAll(line, o.secret, hiddenFlag)
		}

		o.tail = append(o.tail, line)
		if len(o.tail) > tailLines {
			o.tail = o.tail[1:]
		}
		switch {
		case o.verbose:
			o.show(line + "\n")
		case o.live:
			o.draw(line)
		}
	}
}

// hide replaces secret with FLAG{...} in every line from now on. The build of a
// lab names its steps with the values of the build arguments.
func (o *startOutput) hide(secret string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.secret = secret
}

// hiddenError is err with the flag of the lab hidden in its text: the error of a
// failed build quotes the Dockerfile with the values of its build arguments.
type hiddenError struct {
	err    error
	secret string
}

func (e hiddenError) Error() string {
	return strings.ReplaceAll(e.err.Error(), e.secret, hiddenFlag)
}

func (e hiddenError) Unwrap() error { return e.err }

// setStep names the step that runs now, for example "building images".
func (o *startOutput) setStep(step string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.step = step
	switch {
	case o.verbose || !o.live:
		log.Info().Msg(step)
	default:
		o.draw("")
	}
}

// draw replaces the status line. The caller holds the lock.
func (o *startOutput) draw(line string) {
	// One column stays free: a full line would wrap and break the redraw.
	limit := max(o.width-1, 0)
	step := []rune(o.step)
	if len(step) > limit {
		step = step[:limit]
	}
	detail := []rune{}
	if line != "" {
		detail = []rune(": " + line)
	}
	if len(detail) > limit-len(step) {
		detail = detail[:limit-len(step)]
	}
	o.show(clearLine + o.style.Name(string(step)) + o.style.Faint(string(detail)))
}

// show writes text for the user. A failed write only loses progress output.
func (o *startOutput) show(text string) {
	if _, err := io.WriteString(o.out, text); err != nil {
		log.Debug().Err(err).Msg("cannot write the progress of the start")
	}
}

// done removes the status line.
func (o *startOutput) done() {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.live && !o.verbose {
		o.show(clearLine)
	}
}

// printTail prints the last lines of the output, for a start that failed.
func (o *startOutput) printTail() {
	o.mu.Lock()
	defer o.mu.Unlock()

	// With debug verbosity the user saw every line already.
	if o.verbose {
		return
	}
	for _, line := range o.tail {
		o.show("  " + o.style.Faint(line) + "\n")
	}
}

// captureStdout sends what the process writes to os.Stdout to o, until the
// returned function runs. Compose prints the image build
// to os.Stdout and accepts no other writer when the buildx plugin is missing.
//
// It changes os.Stdout for the whole process: vt must not print results while
// a build runs.
func (o *startOutput) captureStdout() (restore func(), err error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}

	stdout := os.Stdout
	os.Stdout = writer

	copied := make(chan struct{})
	go func() {
		defer close(copied)
		if _, err := io.Copy(o, reader); err != nil {
			log.Debug().Err(err).Msg("cannot read the output of the build")
		}
	}()

	return func() {
		os.Stdout = stdout
		// Closing the writer ends the copy.
		if err := writer.Close(); err != nil {
			log.Debug().Err(err).Msg("cannot close the output of the build")
		}
		<-copied
		if err := reader.Close(); err != nil {
			log.Debug().Err(err).Msg("cannot close the output of the build")
		}
	}, nil
}
