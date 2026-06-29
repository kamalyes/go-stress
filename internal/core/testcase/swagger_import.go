/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\swagger_import.go
 * @Description: Swagger / OpenAPI 导入用例或接口定义
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	"gopkg.in/yaml.v3"
)

// swaggerFetchTimeout 拉取文档 URL 的超时：文档站偶尔慢，但不该把请求挂住
//
// [EN] Timeout when fetching a Swagger document URL.
const swaggerFetchTimeout = 20 * time.Second

// ImportSwagger 从 Swagger / OpenAPI 文档导入成用例或接口定义
//
// 支持上传文件、粘贴原文与文档 URL 三种来源；落点为 definition 时交给定义适配器批量写入。
//
// [EN] Imports a Swagger/OpenAPI document as a case or as definitions. Sources may be uploaded
// [EN] bytes, pasted text or a URL.
func (s *Store) ImportSwagger(req *consolepb.ImportCasesSwaggerRequest, defs *apidef.APIDefStore) (*consolepb.SwaggerImportResponse, error) {
	data := req.GetFile()
	source := strings.TrimSpace(req.GetSource())
	if len(data) == 0 {
		if source == "" {
			return nil, fmt.Errorf("请上传文档文件，或填写文档地址")
		}
		fetched, err := config.LoadSwaggerSource(source, swaggerFetchTimeout)
		if err != nil {
			return nil, fmt.Errorf("读取接口文档失败: %w", err)
		}
		data = fetched
	}

	// SourceURL 只用于推导目标 Origin：上传文件时没有地址，交给 base_url 决定
	sourceURL := ""
	if strings.Contains(source, "://") {
		sourceURL = source
	}
	order := make([]int, 0, len(req.GetOrder()))
	for _, index := range req.GetOrder() {
		order = append(order, int(index))
	}
	buildOptions := config.SwaggerBuildOptions{
		BaseURL:   strings.TrimSpace(req.GetBaseUrl()),
		Filter:    strings.TrimSpace(req.GetFilter()),
		Order:     order,
		SourceURL: sourceURL,
	}
	if variables := req.GetVariables(); variables != nil {
		buildOptions.Variables = variables.AsMap()
	}
	// 与 Swagger 向导共用 BuildSwaggerConfig：勾选接口、顺序与变量覆盖走同一套逻辑
	analysis, cfg, err := config.BuildSwaggerConfig(data, buildOptions)
	if err != nil {
		return nil, fmt.Errorf("解析接口文档失败: %w", err)
	}
	parsed := &config.SwaggerImportResult{
		Title:    analysis.Title,
		Version:  analysis.Version,
		BaseURL:  analysis.BaseURL,
		APICount: len(cfg.APIs),
		Skipped:  analysis.Skipped,
		Config:   cfg,
	}
	if parsed.APICount == 0 {
		return nil, fmt.Errorf("文档里没有可导入的接口")
	}

	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = strings.TrimSpace(parsed.Title)
	}
	if name == "" {
		name = "Swagger 导入"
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
			for _, tag := range api.Tags {
				tag = strings.TrimSpace(tag)
				if tag == "" {
					continue
				}
				moduleName = tag
				if docFolderID != "" {
					folderID = s.ensureImportFolder(docFolderID, tag)
				}
				break
			}
			return moduleName, folderID
		}
		created, updated, err := importSwaggerAPIs(defs, parsed.Config.APIs, parsed.BaseURL, name, req.GetMode(), folderFor)
		if err != nil {
			return nil, err
		}
		return &consolepb.SwaggerImportResponse{
			Title:    parsed.Title,
			Version:  parsed.Version,
			BaseUrl:  parsed.BaseURL,
			ApiCount: int32(parsed.APICount),
			Skipped:  parsed.Skipped,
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
		Description: describeSwaggerSource(source, parsed.APICount),
		Content:     string(text),
		Filename:    "swagger.yaml",
	})
	if err != nil {
		return nil, err
	}
	return &consolepb.SwaggerImportResponse{
		Case:     created.GetCase(),
		Title:    parsed.Title,
		Version:  parsed.Version,
		BaseUrl:  parsed.BaseURL,
		ApiCount: int32(parsed.APICount),
		Skipped:  parsed.Skipped,
		FolderId: folderID,
	}, nil
}

// isSourceURL 导入来源是不是一个地址
//
// 只看「整段是一个 http(s) 地址」：粘贴的文档原文里本来就有 servers 地址，
// 按「包含 ://」判断会把整份原文当成地址写进描述
func isSourceURL(source string) bool {
	return (strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://")) &&
		!strings.ContainsAny(source, " \t\r\n")
}

// describeSwaggerSource 用例描述里写清来源，便于回溯是哪份文档
//
// [EN] Describes the document source in the case description.
func describeSwaggerSource(source string, apiCount int) string {
	origin := strings.TrimSpace(source)
	switch {
	case isSourceURL(origin):
	case origin == "":
		origin = "上传文件"
	default:
		origin = "粘贴原文"
	}
	return fmt.Sprintf("由 Swagger / OpenAPI 导入：%s（%d 个接口）", origin, apiCount)
}
