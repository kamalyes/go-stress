package stress

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain 隔离 MCP 压测工具测试的共享落盘：记忆、检查点与 Runbook 写到临时目录，
// 避免 go test 污染用户真实的 ~/.go-stress 数据
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "go-stress-mcp-stress-test-*")
	if err == nil {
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
