package assistant

import (
	"os"
	"testing"
)

// TestMain 隔离助手测试的会话目录：默认落盘到真实 ~/.go-stress 会让每次
// go test 都在用户侧边栏里塞进一批重复会话，这里统一改用临时目录。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "go-stress-assistant-test-*")
	if err == nil {
		_ = os.Setenv("GO_STRESS_ASSISTANT_SESSIONS", dir)
	}
	code := m.Run()
	if err == nil {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}
