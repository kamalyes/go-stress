/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\config\script_file.go
 * @Description: 脚本文件引用：多份配置共用同一段签名/加密脚本
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveScriptFiles 把 script.file / script.response_file / script.on_tick_file 读成源码
//
// baseDir 通常是配置文件所在目录，相对路径都按它解析：配置被 make/CI 从任意
// 工作目录调起时，「相对当前目录」会得到两种结果，而「相对配置文件」永远一致
// 同一段脚本被几十份配置引用时，路径写错必须在启动阶段就报出来，
// 不要等到压测跑起来才在每条请求上失败
//
// 与脚本引擎无关：这里只把文件读成文本，lua / js / go / exec 的配置都能引用，
// 只是文件内容必须是对应引擎的语法exec 引擎的入口仍由 exec.command 决定
func ResolveScriptFiles(cfg *Config, baseDir string) error {
	if cfg == nil {
		return nil
	}
	if err := resolveScriptFile(cfg.Script, baseDir, "script"); err != nil {
		return err
	}
	for i := range cfg.APIs {
		label := fmt.Sprintf("apis[%s].script", cfg.APIs[i].Name)
		if err := resolveScriptFile(cfg.APIs[i].Script, baseDir, label); err != nil {
			return err
		}
	}
	// 清理链的脚本同样支持 file 引用：清场逻辑往往比业务请求更需要复用签名脚本
	if cfg.Hook != nil {
		for i := range cfg.Hook.APIs {
			label := fmt.Sprintf("hook.apis[%s].script", cfg.Hook.APIs[i].Name)
			if err := resolveScriptFile(cfg.Hook.APIs[i].Script, baseDir, label); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolveScriptFile 读取单个脚本配置引用的文件
func resolveScriptFile(s *ScriptConfig, baseDir, label string) error {
	if s == nil {
		return nil
	}
	if s.File != "" && s.Request == "" {
		source, err := readScriptFile(baseDir, s.File)
		if err != nil {
			return fmt.Errorf("%s.file: %w", label, err)
		}
		s.Request = source
	}
	if s.ResponseFile != "" && s.Response == "" {
		source, err := readScriptFile(baseDir, s.ResponseFile)
		if err != nil {
			return fmt.Errorf("%s.response_file: %w", label, err)
		}
		s.Response = source
	}
	if s.OnTickFile != "" && s.OnTick == "" {
		source, err := readScriptFile(baseDir, s.OnTickFile)
		if err != nil {
			return fmt.Errorf("%s.on_tick_file: %w", label, err)
		}
		s.OnTick = source
	}
	return nil
}

// readScriptFile 读取脚本文件，返回可直接编译的源码
func readScriptFile(baseDir, name string) (string, error) {
	path := strings.TrimSpace(name)
	if path == "" {
		return "", fmt.Errorf("路径为空")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(baseDir, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	source := string(data)
	if strings.TrimSpace(source) == "" {
		return "", fmt.Errorf("%s 是空文件", path)
	}
	return source, nil
}
