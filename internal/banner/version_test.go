package banner

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVersionFrom(t *testing.T) {
	build := func(version, revision, modified string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}, Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: revision}, {Key: "vcs.modified", Value: modified},
		}}
	}
	assert.Equal(t, "v0.0.13", versionFrom(build("v0.0.13", "0123456789abcdef", "true")))
	assert.Equal(t, "dev-0123456789ab", versionFrom(build("(devel)", "0123456789abcdef", "false")))
	assert.Equal(t, "dev-0123-dirty", versionFrom(build("", "0123", "true")))
	assert.Equal(t, "dev", versionFrom(&debug.BuildInfo{}))
}
