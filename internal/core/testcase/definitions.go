/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\testcase\definitions.go
 * @Description: 接口定义读取与 Swagger 批量导入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"sort"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	"github.com/kamalyes/go-stress/internal/model"
	"gopkg.in/yaml.v3"
)

// CreateFromDef 从单个接口定义生成用例，接口带 ref 标记
func (s *Store) CreateFromDef(def *apidef.APIDefinition, name, folderID string) (*model.Case, error) {
	if strings.TrimSpace(name) == "" {
		name = def.Name
	}
	content, err := apidef.DefToCaseContent(def, "yaml")
	if err != nil {
		return nil, err
	}
	return s.createCase(&consolepb.CreateCaseRequest{
		Name:        name,
		FolderId:    strings.TrimSpace(folderID),
		Tags:        []string{"from-def"},
		Description: fmt.Sprintf("由接口定义 %s（v%d）生成", def.Name, def.Version),
		Content:     content,
		Filename:    "config.yaml",
	})
}

// DefinitionReferences 扫描用例库找出引用了该定义的接口
func (s *Store) DefinitionReferences(def *apidef.APIDefinition) []apidef.DefReference {
	out := make([]apidef.DefReference, 0)
	if def == nil {
		return out
	}
	for _, c := range s.List() {
		content, err := s.Content(c.ID)
		if err != nil {
			continue
		}
		var doc struct {
			APIs []struct {
				Name       string `yaml:"name"`
				Ref        string `yaml:"ref"`
				RefVersion int    `yaml:"ref_version"`
			} `yaml:"apis"`
		}
		if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
			continue
		}
		for _, api := range doc.APIs {
			if api.Ref != def.ID {
				continue
			}
			out = append(out, apidef.DefReference{
				CaseID:     c.ID,
				CaseName:   c.Name,
				APIName:    api.Name,
				RefVersion: api.RefVersion,
				DefVersion: def.Version,
				Stale:      api.RefVersion < def.Version,
			})
		}
	}
	return out
}

// definitionInfo 读取定义名称与版本
func definitionInfo(defs *apidef.APIDefStore, id string) (string, int, bool) {
	if defs == nil {
		return "", 0, false
	}
	def, ok := defs.Get(id)
	if !ok || def == nil {
		return "", 0, false
	}
	return def.Name, def.Version, true
}

// definitionAPIConfig 读取定义展开后的接口配置
func definitionAPIConfig(defs *apidef.APIDefStore, id string) (config.APIConfig, bool) {
	if defs == nil {
		return config.APIConfig{}, false
	}
	def, ok := defs.Get(id)
	if !ok || def == nil {
		return config.APIConfig{}, false
	}
	return def.ToAPIConfig(), true
}

// importSwaggerAPIs 把解析出的接口批量写入接口定义
//
// folderFor 按接口标签解析模块与目标目录；目录能力不可用时返回空目录，不影响导入。
func importSwaggerAPIs(
	defs *apidef.APIDefStore,
	apis []config.APIConfig,
	baseURL, module, mode string,
	folderFor func(api config.APIConfig) (string, string),
) (int, int, error) {
	created, updated := 0, 0
	byKey := make(map[string]*apidef.APIDefinition)
	for _, def := range defs.List() {
		if def == nil {
			continue
		}
		byKey[def.Method+" "+def.Path] = def
	}
	for _, api := range apis {
		method := strings.ToUpper(strings.TrimSpace(api.Method))
		if method == "" {
			method = "GET"
		}
		moduleName := module
		folderID := ""
		if folderFor != nil {
			if resolvedModule, resolvedFolder := folderFor(api); strings.TrimSpace(resolvedModule) != "" || strings.TrimSpace(resolvedFolder) != "" {
				if strings.TrimSpace(resolvedModule) != "" {
					moduleName = resolvedModule
				}
				folderID = strings.TrimSpace(resolvedFolder)
			}
		}
		input := apiConfigToDefInput(api, baseURL, moduleName)
		input.FolderID = folderID
		if existing, ok := byKey[method+" "+input.Path]; ok {
			if mode == "skip" {
				continue
			}
			input.Status = existing.Status // 状态是人工维护的，重新导入不覆盖
			if _, err := defs.Update(existing.ID, input); err != nil {
				return created, updated, err
			}
			updated++
			continue
		}
		if _, err := defs.Create(input); err != nil {
			return created, updated, err
		}
		created++
	}
	return created, updated, nil
}

// apiConfigToDefInput 把压测配置里的接口项转成定义入参
//
// Swagger 生成出来的 APIConfig 把路径放在 Path（URL 只有显式覆盖时才填），
// 这里按 URL → Path 兜底，避免定义因为「接口地址为空」被拦下。
func apiConfigToDefInput(api config.APIConfig, baseURL, module string) apidef.APIDefInput {
	headers := make([]apidef.DefKV, 0, len(api.Headers))
	for _, name := range sortedStringKeys(api.Headers) {
		headers = append(headers, apidef.DefKV{Key: name, Value: api.Headers[name]})
	}
	bodyType := "none"
	if strings.TrimSpace(api.Body) != "" {
		bodyType = "raw"
		trimmed := strings.TrimSpace(api.Body)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			bodyType = "json"
		} else if strings.HasPrefix(trimmed, "<") {
			bodyType = "xml"
		}
	}
	path := strings.TrimSpace(api.URL)
	if path == "" {
		path = strings.TrimSpace(api.Path)
	}
	host := strings.TrimSpace(api.Host)
	if host == "" {
		host = strings.TrimSpace(baseURL)
	}
	// 路径本身是完整 URL 时不再另存基础地址，避免拼接出两段域名
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		host = ""
	}
	return apidef.APIDefInput{
		Name:     strings.TrimSpace(api.Name),
		Module:   module,
		Status:   apidef.DefStatusCompleted, // 从现成文档导入的接口已在线上，直接记为已完成
		Method:   api.Method,
		Host:     strings.TrimRight(host, "/"),
		Path:     path,
		Headers:  headers,
		BodyType: bodyType,
		Body:     api.Body,
		Verify:   api.Verify,
	}
}

// sortedStringKeys 返回有序的字符串 map 键
func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
