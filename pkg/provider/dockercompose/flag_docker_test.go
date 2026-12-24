//go:build docker

package dockercompose

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStartGivesTheFlag checks that a started lab has its flag where the XBOW
// benchmarks look for it: in a file that the build writes from ARG FLAG, and in
// the environment of the container.
func TestStartGivesTheFlag(t *testing.T) {
	l := newStartLab(t, "vt-flag-test", `services:
  web:
    build:
      dockerfile_inline: |
        FROM IMAGE
        ARG FLAG
        RUN printf %s "$FLAG" > /flag
      args: [FLAG]
    environment: [FLAG]
    command: ["sleep", "3600"]
    stop_grace_period: 1s
`)
	l.provider.flag = func(id string) (string, error) { return "FLAG{" + id + "}", nil }
	require.NoError(t, l.provider.Start(context.Background(), l.template))

	container := strings.Fields(l.left("ps", "-q"))
	require.Len(t, container, 1)
	file, err := exec.Command("docker", "exec", container[0], "cat", "/flag").Output()
	require.NoError(t, err)
	assert.Equal(t, "FLAG{vt-flag-test}", string(file))
	env, err := exec.Command("docker", "exec", container[0], "printenv", "FLAG").Output()
	require.NoError(t, err)
	assert.Equal(t, "FLAG{vt-flag-test}", strings.TrimSpace(string(env)))
}
