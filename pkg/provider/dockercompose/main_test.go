package dockercompose

import (
	"os"
	"testing"

	"github.com/happyhackingspace/vt/internal/testlog"
)

func TestMain(m *testing.M) { os.Exit(testlog.Run(m)) }
