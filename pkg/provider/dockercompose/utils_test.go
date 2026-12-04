package dockercompose

import (
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/assert"
)

func TestBindLoopback(t *testing.T) {
	ports := []types.ServicePortConfig{
		{Target: 80},                                        // "80"
		{Target: 9000, Published: "9099"},                   // "9099:9000"
		{Target: 80, Published: "8080", HostIP: "0.0.0.0"},  // explicit opt-out
		{Target: 80, Published: "8081", HostIP: "10.0.0.5"}, // explicit address
	}

	bindLoopback(ports)

	assert.Equal(t, "127.0.0.1", ports[0].HostIP)
	assert.Equal(t, "127.0.0.1", ports[1].HostIP)
	assert.Equal(t, "0.0.0.0", ports[2].HostIP)
	assert.Equal(t, "10.0.0.5", ports[3].HostIP)
}
