/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\boundary_test.go
 * @Description: 分层守卫：下层不反向依赖接口层、调度层与装配层，调度层不依赖接口层与装配层，对外 SDK 不依赖内部业务包
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package service

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// modulePath 本仓的模块路径 | [EN] This repository's module path
const modulePath = "github.com/kamalyes/go-stress/"

// root 仓库根目录，相对本测试所在目录 | [EN] The repository root relative to this test's directory
var root = filepath.Join("..", "..", "..")

// lowerLayers 只往下依赖的层：常量、领域、模型、仓储、外部能力、配置与测试夹具 | [EN] Layers that only depend downwards
var lowerLayers = []string{"internal/constants", "internal/core", "internal/model", "internal/repository", "internal/infra", "internal/config", "internal/testutil"}

// upperForLower 下层禁止依赖的上层：接口层、调度层与装配层 | [EN] Upper layers lower layers must never import
var upperForLower = []string{"internal/server", "internal/distributed", "internal/app"}

// within 包路径（去掉模块前缀）是否在 dir 或它的子目录下 | [EN] Whether the package sits in dir or below it
func within(pkg, dir string) bool {
	return pkg == dir || strings.HasPrefix(pkg, dir+"/")
}

// packageImports 一个目录下源码引用的本仓包（去掉模块前缀），按文件给出；recursive 时含子目录，tests 时含测试文件
//
// [EN] packageImports lists this repository's packages imported by the sources under dir, by file; sub-directories when recursive,
// test files when tests is true
func packageImports(t *testing.T, dir string, recursive, tests bool) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	base := filepath.Join(root, dir)
	err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != base && !recursive {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || (!tests && strings.HasSuffix(path, "_test.go")) {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			if rest, ok := strings.CutPrefix(strings.Trim(imp.Path.Value, `"`), modulePath); ok {
				out[path] = append(out[path], rest)
			}
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("scan %s: %v", dir, err)
	}
	return out
}

// 下层（含测试）不反向依赖接口层、调度层与装配层
//
// [EN] Lower layers, tests included, never import the API layer, the distributed layer or the wiring layer
func TestLowerLayersImportNoUpperLayer(t *testing.T) {
	for _, layer := range lowerLayers {
		for path, pkgs := range packageImports(t, layer, true, true) {
			for _, pkg := range pkgs {
				for _, upper := range upperForLower {
					if within(pkg, upper) {
						t.Errorf("%s 反向依赖 %s | imports the upper layer %s", path, pkg, pkg)
					}
				}
			}
		}
	}
}

// 调度层（含测试）不依赖接口层与装配层：master / control / slave 保持独立
//
// [EN] The distributed layer, tests included, imports neither the API layer nor the wiring layer
func TestDistributedImportsNoServerOrApp(t *testing.T) {
	for path, pkgs := range packageImports(t, "internal/distributed", true, true) {
		for _, pkg := range pkgs {
			if within(pkg, "internal/server") || within(pkg, "internal/app") {
				t.Errorf("%s 引用了 %s | imports %s", path, pkg, pkg)
			}
		}
	}
}

// 接口层（含测试）不引用装配层：装配只允许 app 引用 server
//
// [EN] The API layer, tests included, never imports the wiring layer; only app may import server
func TestServerImportsNoApp(t *testing.T) {
	for path, pkgs := range packageImports(t, "internal/server", true, true) {
		for _, pkg := range pkgs {
			if within(pkg, "internal/app") {
				t.Errorf("%s 引用了 %s | imports %s", path, pkg, pkg)
			}
		}
	}
}

// 对外 SDK 包（含测试）不依赖内部业务包：只允许依赖 internal/config 等基础配置与 pkg 内部包
//
// [EN] The exported SDK packages, tests included, depend on no internal business packages; only internal/config
// and other pkg packages are allowed
func TestPkgImportsOnlySharedLayers(t *testing.T) {
	banned := []string{"internal/server", "internal/distributed", "internal/app", "internal/assistant", "internal/mcp", "internal/chat"}
	for path, pkgs := range packageImports(t, "pkg", true, true) {
		for _, pkg := range pkgs {
			for _, dir := range banned {
				if within(pkg, dir) {
					t.Errorf("%s 引用了内部业务包 %s | imports internal package %s", path, pkg, pkg)
				}
			}
		}
	}
}
