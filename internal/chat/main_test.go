package chat

import (
	"os"
	"testing"
)

// TestMain 隔离终端测试的会话目录，避免污染真实 ~/.go-stress/assistant-sessions
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "go-stress-chat-test-*")
	if err == nil {
		_ = os.Setenv("GO_STRESS_ASSISTANT_SESSIONS", dir)
	}
	code := m.Run()
	if err == nil {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}
