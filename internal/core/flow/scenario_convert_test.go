package flow

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
)

func TestScenariosRoundTrip(t *testing.T) {
	in := []config.ScenarioConfig{
		{Name: "浏览", APIs: []string{"browse", "search"}, Concurrency: 20, TargetQPS: 200, RampUp: 5 * time.Second, Duration: time.Minute},
		{Name: "下单", APIs: []string{"order"}, Concurrency: 5, StartTime: 10 * time.Second,
			Stages: []config.Stage{{Duration: 20 * time.Second, TargetQPS: 10}, {Duration: 30 * time.Second, TargetQPS: 50, Mode: config.StageModeStep}}},
	}
	assert.Equal(t, in, scenariosToConfig(scenariosFromConfig(in)))
	assert.Nil(t, scenariosToConfig(scenariosFromConfig(nil)))
}
