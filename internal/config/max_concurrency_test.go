package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaxConcurrencyValidation(t *testing.T) {
	base := "protocol: http\nurl: http://127.0.0.1/\nconcurrency: 10\nduration: 5s\n"
	cases := []struct {
		name, advanced, err string
	}{
		{"ok", "advanced:\n  target_qps: 100\n  max_concurrency: 50\n", ""},
		{"below concurrency", "advanced:\n  target_qps: 100\n  max_concurrency: 5\n", "不能小于 concurrency"},
		{"needs pacing", "advanced:\n  max_concurrency: 50\n", "只在定速压测"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := NewLoader().LoadFromBytes([]byte(base+tc.advanced), "yaml")
			if tc.err == "" {
				require.NoError(t, err)
				assert.Equal(t, uint64(50), cfg.Advanced.MaxConcurrency)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.err)
		})
	}
}
