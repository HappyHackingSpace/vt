package dockercompose

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/assert"
)

func TestStackHealth(t *testing.T) {
	running := func(health string) api.ContainerSummary {
		return api.ContainerSummary{State: "running", Health: container.HealthStatus(health)}
	}
	ended := api.ContainerSummary{State: "exited", Health: "unhealthy"}

	for want, containers := range map[string][]api.ContainerSummary{
		"":          {running(""), ended},
		"healthy":   {running("healthy"), running(""), ended},
		"starting":  {running("healthy"), running("starting")},
		"unhealthy": {running("starting"), running("unhealthy"), running("healthy")},
	} {
		assert.Equal(t, want, stackHealth(containers))
	}
}

// TestWaitHealthy checks how long a start waits for the health checks. The
// clock is a fake one.
func TestWaitHealthy(t *testing.T) {
	state := func(health string) []api.ContainerSummary {
		return []api.ContainerSummary{{State: "running", Health: container.HealthStatus(health)}}
	}
	crashed := append(state("starting"), api.ContainerSummary{State: "exited", ExitCode: 1})

	for name, tt := range map[string]struct {
		// after 5 seconds the containers change from starting to this state
		then []api.ContainerSummary
		err  error
		want time.Duration
	}{
		"healthy":             {then: state("healthy"), want: 5 * time.Second},
		"unhealthy":           {then: state("unhealthy"), want: 5 * time.Second},
		"a container ends":    {then: crashed, want: 5 * time.Second},
		"never ready":         {then: state("starting"), want: healthTimeout},
		"Docker is gone":      {err: errors.New("no daemon"), want: 5 * time.Second},
		"a lab with no check": {then: state(""), want: 5 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				begin := time.Now()
				err := waitHealthy(t.Context(), newStartOutput(io.Discard), func() ([]api.ContainerSummary, error) {
					if time.Since(begin) < 5*time.Second {
						return state("starting"), nil
					}
					return tt.then, tt.err
				})
				assert.NoError(t, err)
				assert.Equal(t, tt.want, time.Since(begin))
			})
		})
	}

	// Ctrl-C while vt waits is an error: Start then removes what it created.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		err := waitHealthy(ctx, newStartOutput(io.Discard), func() ([]api.ContainerSummary, error) { return state("starting"), nil })
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	})
}
