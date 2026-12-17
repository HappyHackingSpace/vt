// Package testlog keeps the logs of the code under test out of the test output.
package testlog

import (
	"fmt"
	"os"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Run runs the tests of a package and returns the exit code, for TestMain.
//
// Many tests make vt fail on purpose, and its error messages look like a test
// that failed. So os.Stderr and the global logger write to a file, and Run
// prints that file only when a test fails.
func Run(m *testing.M) int {
	stderr := os.Stderr
	file, err := os.CreateTemp("", "vt-test-log-*")
	if err != nil {
		fmt.Fprintln(stderr, "cannot hide the logs:", err) //nolint:errcheck
		return m.Run()
	}
	defer os.Remove(file.Name()) //nolint:errcheck
	defer file.Close()           //nolint:errcheck

	os.Stderr = file
	log.Logger = zerolog.New(file).With().Timestamp().Logger()
	code := m.Run()
	os.Stderr = stderr

	if code != 0 {
		logs, err := os.ReadFile(file.Name())
		fmt.Fprintf(stderr, "--- the logs of all tests in this package (%v):\n%s", err, logs) //nolint:errcheck
	}
	return code
}
