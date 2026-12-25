package config

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestApplyRendezvous 补默认超时；人数超并发、与定速同用、人数非正都拒绝
func TestApplyRendezvous(t *testing.T) {
	ok := &Config{Concurrency: 50, APIs: []APIConfig{{Name: "buy", Rendezvous: &RendezvousConfig{Size: 50}}}}
	require.NoError(t, ok.ApplyRendezvous())
	assert.Equal(t, 10*time.Second, ok.APIs[0].Rendezvous.Timeout)

	over := &Config{Concurrency: 10, APIs: []APIConfig{{Name: "buy", Rendezvous: &RendezvousConfig{Size: 11}}}}
	assert.ErrorContains(t, over.ApplyRendezvous(), "超过并发 10")

	paced := &Config{Concurrency: 10, Advanced: &AdvancedConfig{TargetQPS: 100},
		APIs: []APIConfig{{Name: "buy", Rendezvous: &RendezvousConfig{Size: 5}}}}
	assert.ErrorContains(t, paced.ApplyRendezvous(), "不能与定速")

	zero := &Config{Concurrency: 10, APIs: []APIConfig{{Name: "buy", Rendezvous: &RendezvousConfig{}}}}
	assert.ErrorContains(t, zero.ApplyRendezvous(), "必须大于 0")

	// 场景里的接口按场景的并发与速率判断
	sc := &Config{Concurrency: 30, APIs: []APIConfig{
		{Name: "buy", Rendezvous: &RendezvousConfig{Size: 20}},
		{Name: "browse"},
	}, Scenarios: []ScenarioConfig{
		{Name: "抢购", APIs: []string{"buy"}, Concurrency: 20},
		{Name: "浏览", APIs: []string{"browse"}, Concurrency: 10, TargetQPS: 50},
	}}
	require.NoError(t, sc.ApplyRendezvous())
	sc.Scenarios[0].Concurrency = 15
	assert.ErrorContains(t, sc.ApplyRendezvous(), "超过并发 15")
}

// TestRendezvousSizes 汇总来的记账按接口名填回配置人数
func TestRendezvousSizes(t *testing.T) {
	cfg := &Config{APIs: []APIConfig{{Name: "buy", Rendezvous: &RendezvousConfig{Size: 40}}}}
	got := cfg.RendezvousSizes([]statistics.RendezvousSums{{API: "buy", Batches: 3}})
	assert.Equal(t, 40, got[0].Size)
	assert.Equal(t, uint64(3), got[0].Batches)
}
