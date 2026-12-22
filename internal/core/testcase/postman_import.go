/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\postman_import.go
 * @Description: Postman Collection 导入用例或接口定义
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	"gopkg.in/yaml.v3"
)

// ImportPostman 从 Postman Collection 导入成用例或接口定义
//
// 支持上传文件、粘贴原文与集合 URL 三种来源；落点为 definition 时按文件夹路径自动建目录。
//
// [EN] Imports a Postman collection as a case or as definitions. Sources may be uploaded bytes,
// [EN] pasted text or a URL.
func (s *Store) ImportPostman(req *consolepb.ImportCasesPostmanRequest, defs *apidef.APIDefStore) (*consolepb.PostmanImportResponse, error) {
	data := req.GetFile()
	source := strings.TrimSpace(req.GetSource())
	if len(data) == 0 {
		if source == "" {
			return nil, fmt.Errorf("请上传 Postman Collection 文件，或填写集合地址")
		}
		fetched, err := config.LoadPostmanSource(source, swaggerFetchTimeout)
		if err != nil {
			return nil, fmt.Errorf("读取 Postman Collection 失败: %w", err)
		}
		data = fetched
	}
	sourceURL := ""
	if strings.Contains(source, "://") {
		sourceURL = source
	}
	order := make([]int, 0, len(req.GetOrder()))
	for _, index := range req.GetOrder() {
		order = append(order, int(index))
	}
	buildOptions := config.PostmanBuildOptions{
		BaseURL:   strings.TrimSpace(req.GetBaseUrl()),
		Filter:    strings.TrimSpace(req.GetFilter()),
		Order:     order,
		SourceURL: sourceURL,
	}
	if variables := req.GetVariables(); variables != nil {
		buildOptions.Variables = variables.AsMap()
	}
	analysis, cfg, err := config.BuildPostmanConfig(data, buildOptions)
	if err != nil {
		return nil, fmt.Errorf("解析 Postman Collection 失败: %w", err)
	}
	parsed := &config.PostmanImportResult{
		Title:       analysis.Title,
		Description: analysis.Description,
		BaseURL:     analysis.BaseURL,
		APICount:    len(cfg.APIs),
		Skipped:     analysis.Skipped,
		Warnings:    analysis.Warnings,
		Config:      cfg,
	}
	if parsed.APICount == 0 {
		return nil, fmt.Errorf("Postman Collection 里没有可导入的请求")
	}

	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = strings.TrimSpace(parsed.Title)
	}
	if name == "" {
		name = "Postman 导入"
	}

	if req.GetTarget() == "definition" {
		if defs == nil {
			return nil, fmt.Errorf("接口定义存储不可用")
		}
		parentFolderID := strings.TrimSpace(req.GetFolderId())
		docFolderID := s.ensureImportFolder(parentFolderID, name)
		folderFor := func(api config.APIConfig) (string, string) {
			moduleName := name
			folderID := docFolderID
			if len(api.Tags) == 0 {
				return moduleName, folderID
			}
			parts := strings.Split(api.Tags[0], " / ")
			current := docFolderID
			for _, part := range parts {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				moduleName = part
				if current != "" {
					if next := s.ensureImportFolder(current, part); next != "" {
						current = next
					}
				}
			}
			return moduleName, current
		}
		created, updated, err := importSwaggerAPIs(defs, parsed.Config.APIs, parsed.BaseURL, name, req.GetMode(), folderFor)
		if err != nil {
			return nil, err
		}
		return &consolepb.PostmanImportResponse{
			Title:    parsed.Title,
			BaseUrl:  parsed.BaseURL,
			ApiCount: int32(parsed.APICount),
			Skipped:  parsed.Skipped,
			Warnings: parsed.Warnings,
			Target:   "definition",
			Created:  int32(created),
			Updated:  int32(updated),
			FolderId: docFolderID,
		}, nil
	}

	text, err := yaml.Marshal(parsed.Config)
	if err != nil {
		return nil, fmt.Errorf("生成用例失败: %w", err)
	}
	folderID := strings.TrimSpace(req.GetFolderId())
	if folderID == "" {
		folderID = s.ensureImportFolder("", name)
	}
	created, err := s.Create(&consolepb.CreateCaseRequest{
		Name:        name,
		FolderId:    folderID,
		Tags:        req.GetTags(),
		Description: describePostmanSource(source, parsed.APICount),
		Content:     string(text),
		Filename:    "postman.yaml",
	})
	if err != nil {
		return nil, err
	}
	return &consolepb.PostmanImportResponse{
		Case:     created.GetCase(),
		Title:    parsed.Title,
		BaseUrl:  parsed.BaseURL,
		ApiCount: int32(parsed.APICount),
		Skipped:  parsed.Skipped,
		Warnings: parsed.Warnings,
		FolderId: folderID,
	}, nil
}

// describePostmanSource 用例描述里写清来源，便于回溯是哪份集合
//
// [EN] Describes the collection source in the case description.
func describePostmanSource(source string, apiCount int) string {
	origin := strings.TrimSpace(source)
	switch {
	case strings.Contains(origin, "://"):
	case origin == "":
		origin = "上传文件"
	default:
		origin = "粘贴原文"
	}
	return fmt.Sprintf("由 Postman Collection 导入：%s（%d 个请求）", origin, apiCount)
}
