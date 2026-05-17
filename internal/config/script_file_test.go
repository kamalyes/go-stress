/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\config\script_file_test.go
 * @Description: script.file 引用测试：相对路径、覆盖规则与缺失文件
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadFromFileResolvesScriptFile 相对路径按配置文件目录解析
func TestLoadFromFileResolvesScriptFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts", "sign.go"), []byte("package script\n// 公共签名\n"), 0o644))

	cfgPath := filepath.Join(dir, "example.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(`
host: http://example.com
script:
  engine: go
  file: scripts/sign.go
apis:
  - name: ping
    path: /ping
`), 0o644))

	cfg, err := NewLoader().LoadFromFile(cfgPath)
	require.NoError(t, err)
	require.NotNil(t, cfg.Script)
	assert.Equal(t, "go", cfg.Script.Engine)
	assert.Contains(t, cfg.Script.Request, "公共签名", "file 的内容应读进 Request")
	assert.Equal(t, "scripts/sign.go", cfg.Script.File, "原始引用保留，便于报告里看出来源")
}

// TestScriptFileInlineWins 内联 request 优先于 file，方便临时覆盖公共脚本
func TestScriptFileInlineWins(t *testing.T) {
	script := &ScriptConfig{Engine: "go", File: "not-exist.go", Request: "package script\n"}
	base := t.TempDir()
	require.NoError(t, resolveScriptFile(script, base, "script"))
	assert.Contains(t, script.Request, "package script")
}

// TestScriptFileMissingFailsFast 路径写错必须启动即失败，并带上解析后的绝对路径
func TestScriptFileMissingFailsFast(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "example.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(`
host: http://example.com
apis:
  - name: ping
    path: /ping
    script:
      engine: go
      file: scripts/missing.go
`), 0o644))

	_, err := NewLoader().LoadFromFile(cfgPath)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "apis[ping].script.file")
	assert.Contains(t, err.Error(), "missing.go")
}

// TestScriptFileEmptyFails 空文件同样按配置错误处理
func TestScriptFileEmptyFails(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "empty.go"), []byte("  \n"), 0o644))

	cfg := &Config{Script: &ScriptConfig{Engine: "go", File: "empty.go"}}
	err := ResolveScriptFiles(cfg, dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "空文件")
}

// TestScriptFileWorksForAnyEngine file 只读文本，lua / js / go 都能引用
//
// 引擎不同、文件不同：同一机制必须对三种内联引擎都成立，
// 否则「公共脚本」就只能给 go 用，等于把重复问题挪了个位置
func TestScriptFileWorksForAnyEngine(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sign.lua"), []byte(`req.headers["X-Sign"] = "lua"`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sign.js"), []byte(`req.headers["X-Sign"] = "js";`), 0o644))

	for _, engine := range []string{"lua", "js"} {
		cfg := &Config{Script: &ScriptConfig{Engine: engine, File: "sign." + engine}}
		require.NoError(t, ResolveScriptFiles(cfg, dir), engine)
		assert.NotEmpty(t, cfg.Script.Request, "%s 的 file 也要读进 Request", engine)
		assert.Equal(t, engine, cfg.Script.Engine)
	}
}

// TestScriptFileKeepsEnabled File 只写不解析时，Enabled 仍应认为配了钩子
func TestScriptFileKeepsEnabled(t *testing.T) {
	assert.True(t, (&ScriptConfig{File: "a.go"}).Enabled())
	assert.True(t, (&ScriptConfig{ResponseFile: "b.go"}).Enabled())
	assert.False(t, (&ScriptConfig{Engine: "go"}).Enabled())
}
