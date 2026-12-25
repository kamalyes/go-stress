package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func scenarioBase() *Config {
	return &Config{
		Duration: time.Minute,
		APIs:     []APIConfig{{Name: "browse"}, {Name: "search"}, {Name: "order"}},
		Scenarios: []ScenarioConfig{
			{Name: "浏览", APIs: []string{"browse", "search"}, Concurrency: 20, TargetQPS: 200},
			{Name: "下单", APIs: []string{"order"}, Concurrency: 5, StartTime: 10 * time.Second,
				Stages: []Stage{{Duration: 20 * time.Second, TargetQPS: 10}, {Duration: 20 * time.Second, TargetQPS: 50}}},
		},
	}
}

func TestApplyScenariosRollsUpTotals(t *testing.T) {
	cfg := scenarioBase()
	require.NoError(t, cfg.ApplyScenarios())
	assert.Equal(t, uint64(25), cfg.Concurrency)
	assert.Equal(t, time.Minute, cfg.Scenarios[0].Duration, "未写时长跑满整轮")
	assert.Equal(t, 40*time.Second, cfg.Scenarios[1].Duration, "分阶段取阶段之和")
	assert.Equal(t, 50*time.Second+10*time.Second, cfg.Duration, "整轮取最晚结束的场景")
	assert.Equal(t, 50.0, cfg.Scenarios[1].PeakQPS())

	specs := cfg.ScenarioSpecs()
	require.Len(t, specs, 2)
	assert.True(t, specs[1].Staged)
	assert.Equal(t, 10.0, specs[1].StartSec)
	assert.Len(t, cfg.ScenarioAPIs(cfg.Scenarios[0]), 2)
}

func TestApplyScenariosRejects(t *testing.T) {
	cases := map[string]func(c *Config){
		"接口重复归属":  func(c *Config) { c.Scenarios[1].APIs = []string{"order", "browse"} },
		"接口不存在":   func(c *Config) { c.Scenarios[0].APIs = []string{"nope"} },
		"并发为零":    func(c *Config) { c.Scenarios[0].Concurrency = 0 },
		"顶层也写了速率": func(c *Config) { c.Advanced = &AdvancedConfig{TargetQPS: 10} },
		"场景名重复":   func(c *Config) { c.Scenarios[1].Name = "浏览" },
		"跨场景依赖":   func(c *Config) { c.APIs[2].DependsOn = []string{"browse"} },
		"没有时长":    func(c *Config) { c.Duration = 0 },
		"没有 apis": func(c *Config) { c.APIs = nil },
		"阶段全无效":   func(c *Config) { c.Scenarios[1].Stages = []Stage{{Duration: time.Second}} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := scenarioBase()
			mutate(cfg)
			assert.Error(t, cfg.ApplyScenarios())
		})
	}
	assert.NoError(t, (&Config{}).ApplyScenarios(), "没配场景时什么都不做")
	assert.Nil(t, (*Config)(nil).ScenarioSpecs())
}
