package assistant

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain 隔离助手测试的会话/记忆/检查点/Runbook 目录：默认落盘到真实 ~/.go-stress
// 会让每次 go test 都在用户侧边栏与记忆库里塞进测试数据，这里统一改用临时目录。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "go-stress-assistant-test-*")
	if err == nil {
		_ = os.Setenv("GO_STRESS_ASSISTANT_SESSIONS", filepath.Join(dir, "sessions"))
		_ = os.Setenv("GO_STRESS_MEMORY_DIR", filepath.Join(dir, "memory"))
		_ = os.Setenv("GO_STRESS_CHECKPOINT_FILE", filepath.Join(dir, "checkpoints.json"))
		_ = os.Setenv("GO_STRESS_RUNBOOK_FILE", filepath.Join(dir, "runbooks.json"))
	}
	code := m.Run()
	if err == nil {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}
