/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-01 00:00:00
 * @FilePath: \go-stress\config\extends.go
 * @Description: 配置继承：把环境地址、默认负载等公共字段收敛到基线文件
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// extendsKey 继承声明键：extends: ../_base.yaml
const extendsKey = "extends"

// scriptInlinePairs 需要提前读取的脚本文件字段与对应的源码字段
//
// 基线里的路径相对基线目录、用例里的相对用例目录；合并后只剩一个基准目录，
// 无论按哪边解析，总有一边的相对路径会指错。因此先在各自文件里把源码读出来，
// 合并的就是源码本身；file 字段保持原样，报告与预览里仍能看出来源
var scriptInlinePairs = []struct{ fileKey, sourceKey string }{
	{"file", "request"},
	{"response_file", "response"},
	{"on_tick_file", "on_tick"},
}

// loadConfigDocument 读取配置并展开继承链，返回合并后的 YAML 文档
//
// 用「先合并 map、再一次性解码」而不是「解码两次覆盖 struct」：后者的切片字段
// （apis）会整段替换、map 字段（headers）却会合并，两套语义混在一起很难解释；
// 而且基线里的公共 host 会被提前合并进 apis[].url，子配置再改 host 就不生效了
func loadConfigDocument(path string) ([]byte, error) {
	merged, err := loadConfigMap(path, make(map[string]bool))
	if err != nil {
		return nil, err
	}
	// 统一转成 YAML 交给 LoadFromBytes：JSON 是 YAML 子集，解码结果一致，
	// 还能继续复用 KnownFields 的未知字段校验
	data, err := yaml.Marshal(merged)
	if err != nil {
		return nil, fmt.Errorf("合并配置失败: %w", err)
	}
	return data, nil
}

// loadConfigMap 递归解析 extends 链并合并为一个 map
func loadConfigMap(path string, visiting map[string]bool) (map[string]any, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	if visiting[abs] {
		return nil, fmt.Errorf("配置继承出现循环引用: %s", abs)
	}
	visiting[abs] = true
	defer delete(visiting, abs)

	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	doc, err := decodeConfigDocument(data, strings.TrimPrefix(filepath.Ext(abs), "."))
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(abs)
	if err := inlineScriptFiles(doc, dir); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(abs), err)
	}

	baseName, _ := doc[extendsKey].(string)
	delete(doc, extendsKey)
	if strings.TrimSpace(baseName) == "" {
		return doc, nil
	}

	basePath := strings.TrimSpace(baseName)
	if !filepath.IsAbs(basePath) {
		basePath = filepath.Join(dir, basePath)
	}
	baseDoc, err := loadConfigMap(basePath, visiting)
	if err != nil {
		return nil, fmt.Errorf("%s 继承 %s 失败: %w", filepath.Base(abs), baseName, err)
	}
	return deepMergeMaps(baseDoc, doc), nil
}

// decodeConfigDocument 把配置文本解成通用 map
func decodeConfigDocument(data []byte, format string) (map[string]any, error) {
	doc := make(map[string]any)
	switch strings.ToLower(format) {
	case "json":
		if len(strings.TrimSpace(string(data))) == 0 {
			return doc, nil
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("解析JSON配置失败: %w", err)
		}
	default:
		if len(strings.TrimSpace(string(data))) == 0 {
			return doc, nil
		}
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("解析YAML配置失败: %w", err)
		}
	}
	if doc == nil {
		doc = make(map[string]any)
	}
	return doc, nil
}

// deepMergeMaps 合并两层配置：override 覆盖 base，map 递归、其余整体替换
func deepMergeMaps(base, override map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(override))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range override {
		if baseMap, ok := out[key].(map[string]any); ok {
			if overrideMap, ok := value.(map[string]any); ok {
				out[key] = deepMergeMaps(baseMap, overrideMap)
				continue
			}
		}
		out[key] = value
	}
	return out
}

// inlineScriptFiles 把各层脚本文件读成源码，供合并时一起继承
//
// 出错时的标签与 ResolveScriptFiles 保持一致（apis[ping].script.file），
// 同一段脚本无论走继承还是单文件加载，报错位置都能对得上
func inlineScriptFiles(doc map[string]any, dir string) error {
	if script, ok := doc["script"].(map[string]any); ok {
		if err := inlineScriptBlock(script, dir, "script"); err != nil {
			return err
		}
	}
	for _, key := range []string{"prepend_apis", "apis"} {
		for index, api := range asMapSlice(doc[key]) {
			if script, ok := api["script"].(map[string]any); ok {
				if err := inlineScriptBlock(script, dir, scriptLabel(key, api, index)); err != nil {
					return err
				}
			}
		}
	}
	if hook, ok := doc["hook"].(map[string]any); ok {
		for index, api := range asMapSlice(hook["apis"]) {
			if script, ok := api["script"].(map[string]any); ok {
				if err := inlineScriptBlock(script, dir, scriptLabel("hook.apis", api, index)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// scriptLabel 生成脚本块的报错标签
func scriptLabel(prefix string, api map[string]any, index int) string {
	name, _ := api["name"].(string)
	if strings.TrimSpace(name) == "" {
		return fmt.Sprintf("%s[%d].script", prefix, index+1)
	}
	return fmt.Sprintf("%s[%s].script", prefix, name)
}

// inlineScriptBlock 读取单个脚本块引用的文件
//
// 内联源码优先：同时写了 request 与 file 时以 request 为准，
// 与 ResolveScriptFiles 的覆盖规则保持一致
func inlineScriptBlock(script map[string]any, dir, label string) error {
	for _, pair := range scriptInlinePairs {
		name, ok := script[pair.fileKey].(string)
		if !ok || strings.TrimSpace(name) == "" {
			continue
		}
		if source, ok := script[pair.sourceKey].(string); ok && source != "" {
			continue
		}
		content, err := readScriptFile(dir, name)
		if err != nil {
			return fmt.Errorf("%s.%s: %w", label, pair.fileKey, err)
		}
		script[pair.sourceKey] = content
	}
	return nil
}

// asMapSlice 把 []any 里的 map 元素收集出来，非 map 元素忽略
func asMapSlice(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
