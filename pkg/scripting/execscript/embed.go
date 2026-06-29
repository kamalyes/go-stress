/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\scripting\execscript\embed.go
 * @Description: 内嵌 Python runner，支持自定义函数直接使用 Python 而无需手工准备脚本路径
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package execscript

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

//go:embed python/runner.py
var pythonRunnerSource []byte

var (
	pythonRunnerOnce sync.Once
	pythonRunnerPath string
	pythonRunnerErr  error
)

// PythonRunnerCommand 返回内置 Python runner 的启动命令（["python3", runnerPath]）
//
// runner.py 会按需释放到系统临时目录，调用方无需在部署目录准备脚本。
func PythonRunnerCommand() ([]string, error) {
	pythonRunnerOnce.Do(func() {
		dir := filepath.Join(os.TempDir(), "go-stress-scripting")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			pythonRunnerErr = fmt.Errorf("创建 Python runner 目录失败: %w", err)
			return
		}
		target := filepath.Join(dir, "runner.py")
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, pythonRunnerSource, 0o644); err != nil {
			pythonRunnerErr = fmt.Errorf("写入 Python runner 失败: %w", err)
			return
		}
		if err := os.Rename(tmp, target); err != nil {
			pythonRunnerErr = fmt.Errorf("准备 Python runner 失败: %w", err)
			return
		}
		pythonRunnerPath = target
	})
	if pythonRunnerErr != nil {
		return nil, pythonRunnerErr
	}
	return []string{"python3", pythonRunnerPath}, nil
}
