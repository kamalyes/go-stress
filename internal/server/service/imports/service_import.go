/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\business\tool.go
 * @Description: 导入与工具箱 RPC 实现：函数手册、HAR、JMeter、gRPC 探测与 Swagger
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package imports

import (
	"context"
	"fmt"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/server/service/common"
	"github.com/kamalyes/go-stress/internal/server/service/swagger"
	"github.com/kamalyes/go-stress/pkg/protocol"
	"gopkg.in/yaml.v3"
)

// GetFunctionCatalog 内置函数手册
//
// [EN] Returns the built-in function catalog.
func (s *Service) GetFunctionCatalog(_ context.Context, _ *consolepb.GetFunctionCatalogRequest) (*consolepb.FunctionCatalogResponse, error) {
	docs := config.FunctionCatalog()
	groups := make([]string, 0, 8)
	seen := make(map[string]struct{}, 8)
	for _, doc := range docs {
		if doc.Scope != config.FunctionScopeTemplate {
			continue
		}
		if _, ok := seen[doc.Group]; ok {
			continue
		}
		seen[doc.Group] = struct{}{}
		groups = append(groups, doc.Group)
	}
	return &consolepb.FunctionCatalogResponse{
		Functions: functionDocsToPB(docs),
		Groups:    groups,
		Total:     int32(len(docs)),
	}, nil
}

// HarAnalyze 分析 HAR
//
// [EN] Analyzes a HAR recording.
func (s *Service) HarAnalyze(_ context.Context, req *consolepb.HarAnalyzeRequest) (*consolepb.HarAnalyzeResponse, error) {
	if strings.TrimSpace(req.GetHar()) == "" {
		return nil, common.Argument("HAR 内容不能为空")
	}
	analysis, err := config.AnalyzeHAR([]byte(req.GetHar()), intsFrom32(req.GetOrder()), s.logger)
	if err != nil {
		return nil, common.Invalid(fmt.Errorf("分析 HAR 失败: %w", err))
	}
	return harAnalysisToPB(analysis), nil
}

// HarBuild 生成 HAR 配置
//
// [EN] Builds a configuration from HAR.
func (s *Service) HarBuild(_ context.Context, req *consolepb.HarBuildRequest) (*consolepb.HarBuildResponse, error) {
	if strings.TrimSpace(req.GetHar()) == "" {
		return nil, common.Argument("HAR 内容不能为空")
	}
	variables := harVariableChoicesFromPB(req.GetVariables())
	cfg, err := config.BuildHARConfig([]byte(req.GetHar()), intsFrom32(req.GetOrder()), variables)
	if err != nil {
		return nil, common.Invalid(fmt.Errorf("生成配置失败: %w", err))
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, common.ConversionFailed(fmt.Errorf("序列化配置失败: %w", err))
	}
	return &consolepb.HarBuildResponse{Yaml: string(data), Steps: int32(len(cfg.APIs))}, nil
}

// JmeterImport 导入 JMeter 脚本
//
// [EN] Imports a JMeter script and always returns the conversion report.
func (s *Service) JmeterImport(_ context.Context, req *consolepb.JmeterImportRequest) (*consolepb.JmeterImportResponse, error) {
	if strings.TrimSpace(string(req.GetJmx())) == "" {
		return nil, common.Argument("JMX 内容不能为空")
	}
	cfg, report, err := config.LoadJMeterPlanBytes(req.GetJmx(), "上传的脚本", true)
	if err != nil {
		return nil, common.Invalid(fmt.Errorf("解析 JMeter 脚本失败: %w", err))
	}
	resp := &consolepb.JmeterImportResponse{
		Version: report.JMeterVersion,
		Mapped:  report.Mapped,
		Drops:   jmxDropsToPB(report.Drops),
		Fatal:   report.HasFatal(),
	}
	if resp.Fatal && !req.GetAllowLossy() {
		resp.Message = fmt.Sprintf(
			"脚本中有 %d 处无法导入且会改变施加的负载，按原样导入会得出错误结论；确认可接受差异后允许有损导入",
			len(report.FatalDrops()))
		return resp, nil
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, common.ConversionFailed(fmt.Errorf("序列化配置失败: %w", err))
	}
	resp.Yaml = string(data)
	resp.Apis = int32(len(cfg.APIs))
	return resp, nil
}

// GrpcProbe gRPC 探测
//
// [EN] Probes a gRPC target.
func (s *Service) GrpcProbe(ctx context.Context, req *consolepb.GrpcProbeRequest) (*consolepb.GrpcProbeResponse, error) {
	timeout := int(req.GetTimeout())
	if timeout <= 0 {
		timeout = 5
	}
	if timeout > 30 {
		timeout = 30
	}
	var tlsCfg *config.TLSConfig
	if req.GetTls() {
		tlsCfg = &config.TLSConfig{Enabled: true, InsecureSkipVerify: req.GetInsecureSkipVerify()}
	}
	result := protocol.ProbeGRPC(ctx, req.GetTarget(), tlsCfg, time.Duration(timeout)*time.Second, req.GetMetadata())
	return grpcProbeResultToPB(result), nil
}

// loadSwaggerData 校验来源并读取 Swagger 文档内容
//
// [EN] Validates the source and loads the Swagger document bytes.
func loadSwaggerData(source string) ([]byte, error) {
	if strings.TrimSpace(source) == "" {
		return nil, common.Argument("文档内容不能为空")
	}
	data, err := config.LoadSwaggerSource(source, swagger.SwaggerFetchTimeout)
	if err != nil {
		return nil, common.Invalid(fmt.Errorf("读取接口文档失败: %w", err))
	}
	return data, nil
}

// SwaggerAnalyze 解析 Swagger 文档
//
// [EN] Analyzes a Swagger document.
func (s *Service) SwaggerAnalyze(_ context.Context, req *consolepb.SwaggerAnalyzeRequest) (*consolepb.SwaggerAnalysis, error) {
	data, err := loadSwaggerData(req.GetSource())
	if err != nil {
		return nil, err
	}
	analysis, err := config.AnalyzeSwagger(data, config.SwaggerImportOptions{
		BaseURL:   req.GetBaseUrl(),
		Filter:    req.GetFilter(),
		SourceURL: req.GetSource(),
	})
	if err != nil {
		return nil, common.Invalid(fmt.Errorf("解析接口文档失败: %w", err))
	}
	return swaggerAnalysisToPB(analysis), nil
}

// SwaggerBuild 生成 Swagger 配置
//
// [EN] Builds a configuration from Swagger.
func (s *Service) SwaggerBuild(_ context.Context, req *consolepb.SwaggerBuildRequest) (*consolepb.SwaggerBuildResponse, error) {
	data, err := loadSwaggerData(req.GetSource())
	if err != nil {
		return nil, err
	}
	options := config.SwaggerBuildOptions{
		BaseURL:   req.GetBaseUrl(),
		Order:     intsFrom32(req.GetOrder()),
		SourceURL: req.GetSource(),
	}
	if variables := req.GetVariables(); variables != nil {
		options.Variables = variables.AsMap()
	}
	analysis, cfg, err := config.BuildSwaggerConfig(data, options)
	if err != nil {
		return nil, common.Invalid(fmt.Errorf("生成配置失败: %w", err))
	}
	text, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, common.ConversionFailed(fmt.Errorf("生成配置失败: %w", err))
	}
	return &consolepb.SwaggerBuildResponse{
		Title:    analysis.Title,
		Version:  analysis.Version,
		BaseUrl:  analysis.BaseURL,
		ApiCount: int32(len(cfg.APIs)),
		Skipped:  analysis.Skipped,
		Yaml:     string(text),
	}, nil
}

// SwaggerImport 导入 Swagger 文档
//
// [EN] Imports a Swagger document directly.
func (s *Service) SwaggerImport(_ context.Context, req *consolepb.SwaggerImportWizardRequest) (*consolepb.SwaggerBuildResponse, error) {
	data, err := loadSwaggerData(req.GetSource())
	if err != nil {
		return nil, err
	}
	result, err := config.ImportSwagger(data, config.SwaggerImportOptions{
		BaseURL:   req.GetBaseUrl(),
		Filter:    req.GetFilter(),
		SourceURL: req.GetSource(),
	})
	if err != nil {
		return nil, common.Invalid(fmt.Errorf("解析接口文档失败: %w", err))
	}
	text, err := yaml.Marshal(result.Config)
	if err != nil {
		return nil, common.ConversionFailed(fmt.Errorf("生成配置失败: %w", err))
	}
	return &consolepb.SwaggerBuildResponse{
		Title:    result.Title,
		Version:  result.Version,
		BaseUrl:  result.BaseURL,
		ApiCount: int32(result.APICount),
		Skipped:  result.Skipped,
		Yaml:     string(text),
	}, nil
}
