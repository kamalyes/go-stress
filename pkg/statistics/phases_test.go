package statistics

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPhaseSumsResult(t *testing.T) {
	var s PhaseSums
	assert.Nil(t, s.Result(), "没有采样不出结果")

	// 一条新建连接、三条复用；未采到的那条不计
	s.Record(types.HTTPTiming{Traced: true, Blocked: 12 * time.Millisecond, DNS: 2 * time.Millisecond, Connect: 4 * time.Millisecond, TLS: 6 * time.Millisecond, Send: time.Millisecond, Wait: 40 * time.Millisecond, Receive: 3 * time.Millisecond})
	for i := 0; i < 3; i++ {
		s.Record(types.HTTPTiming{Traced: true, Reused: true, Send: time.Millisecond, Wait: 20 * time.Millisecond, Receive: time.Millisecond})
	}
	s.Record(types.HTTPTiming{Blocked: time.Hour})

	r := s.Result()
	require.NotNil(t, r)
	assert.EqualValues(t, 4, r.Samples)
	assert.EqualValues(t, 1, r.NewConns)
	assert.Equal(t, 75.0, r.ConnReuseRate)
	assert.Equal(t, 3.0, r.Blocked)
	assert.Equal(t, 25.0, r.Wait)
	assert.Equal(t, 1.5, r.Receive)
	assert.Equal(t, 1.5, r.TLS)
	assert.Equal(t, 12.0, r.HandshakeAvg, "握手按新建连接平均")
}

// TestPhaseSumsAddMatchesRecord 分节点累加后合并，与逐条累加完全一致
func TestPhaseSumsAddMatchesRecord(t *testing.T) {
	timings := []types.HTTPTiming{
		{Traced: true, Blocked: 3, Connect: 2, Send: 5, Wait: 7, Receive: 11},
		{Traced: true, Reused: true, Send: 1, Wait: 9, Receive: 2},
		{Traced: true, Reused: true, Blocked: 4, Send: 2, Wait: 8, Receive: 1},
	}
	var all, a, b PhaseSums
	for i, tm := range timings {
		all.Record(tm)
		if i%2 == 0 {
			a.Record(tm)
		} else {
			b.Record(tm)
		}
	}
	a.Add(b)
	assert.Equal(t, all, a)

	var c Collector
	for _, tm := range timings {
		c.phases.record(tm)
	}
	assert.Equal(t, all, c.PhaseSums())
}
