package dockercompose

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tmpl "github.com/happyhackingspace/vt/pkg/template"
	"github.com/stretchr/testify/assert"
)

// TestConnectionIsClosed checks that start and stop close their connection to
// Docker. The server answers as a Docker without containers.
func TestConnectionIsClosed(t *testing.T) {
	var opened, open atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.47")
		w.Header().Set("Content-Type", "application/json")
		answer := "{}"
		if strings.HasSuffix(r.URL.Path, "/containers/json") {
			answer = "[]"
		}
		_, err := fmt.Fprint(w, answer)
		assert.NoError(t, err)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			opened.Add(1)
			open.Add(1)
		case http.StateClosed:
			open.Add(-1)
		}
	}
	server.Start()
	defer server.Close()
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "tcp://"+server.Listener.Addr().String())

	d := NewDockerCompose(t.TempDir())
	lab := &tmpl.Template{ID: "vt-close"}
	for name, call := range map[string]func() error{
		"start": func() error { return d.Start(t.Context(), lab) },
		"stop":  func() error { return d.Stop(t.Context(), lab) },
	} {
		t.Run(name, func(t *testing.T) {
			opened.Store(0)
			// The lab has no compose file and no containers, so both calls fail
			// after they asked Docker for the containers.
			assert.Error(t, call())
			assert.Positive(t, opened.Load(), "the call must reach Docker")
			assert.Eventually(t, func() bool { return open.Load() == 0 }, 5*time.Second, 10*time.Millisecond,
				"the connection must be closed")
		})
	}
}
