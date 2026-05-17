/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\flow\service.go
 * @Description: 积木流程 RPC 服务：只做协议适配与用例存取，解析/校验/编译在 internal/core/flow
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"context"
	"fmt"
	"strings"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreflow "github.com/kamalyes/go-stress/internal/core/flow"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"google.golang.org/protobuf/types/known/structpb"
)

// Settings 流程 RPC 服务构造参数
//
// [EN] Dependencies of the flow RPC service.
type Settings struct {
	Store   *coretestcase.Store
	Secrets coretestcase.SecretStore
	Logger  logger.ILogger
}

// Service 积木流程 RPC 服务
//
// [EN] Flow RPC service.
type Service struct {
	consolepb.UnimplementedFlowServiceServer

	store   *coretestcase.Store
	secrets coretestcase.SecretStore
	logger  logger.ILogger
}

// New 创建流程 RPC 服务
//
// [EN] Creates the flow RPC service.
func New(settings Settings) *Service {
	return &Service{store: settings.Store, secrets: settings.Secrets, logger: settings.Logger}
}

func (s *Service) ready() error {
	if s.store == nil {
		return bizerr.FlowUnavailable.Err()
	}
	return nil
}

func flowInvalid(message string) error {
	return bizerr.FlowInvalid.Err(bizerr.Args{"message": message})
}

func flowRenderFailed(message string) error {
	return bizerr.FlowRenderFailed.Err(bizerr.Args{"message": message})
}

func flowCompileFailed(message string) error {
	return bizerr.FlowCompileFailed.Err(bizerr.Args{"message": message})
}

func caseNotFound(id string) error {
	return bizerr.CaseNotFound.Err(bizerr.Args{"id": id})
}

func issuesMessage(issues []*consolepb.FlowIssue) string {
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		if issue == nil {
			continue
		}
		if issue.GetNodeId() != "" {
			parts = append(parts, fmt.Sprintf("%s(%s): %s", issue.GetNodeId(), issue.GetField(), issue.GetMessage()))
			continue
		}
		parts = append(parts, issue.GetMessage())
	}
	return strings.Join(parts, "；")
}

// FlowGet 读取用例的流程 IR
//
// [EN] Loads a case as flow IR.
func (s *Service) FlowGet(_ context.Context, req *consolepb.FlowGetRequest) (*consolepb.FlowGetResponse, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	caseID := strings.TrimSpace(req.GetCaseId())
	if caseID == "" {
		return nil, flowInvalid("缺少用例 ID")
	}
	content, err := s.loadCaseContent(caseID)
	if err != nil {
		return nil, err
	}
	flow, err := coreflow.Parse([]byte(content))
	if err != nil {
		return nil, flowInvalid(err.Error())
	}
	s.attachCaseMeta(flow, caseID)
	return &consolepb.FlowGetResponse{Flow: flow}, nil
}

// FlowSave 把流程渲染回用例 YAML 并提交新版本
//
// [EN] Renders the flow back to case YAML and commits a new revision.
func (s *Service) FlowSave(_ context.Context, req *consolepb.FlowSaveRequest) (*consolepb.FlowSaveResponse, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	caseID := strings.TrimSpace(req.GetCaseId())
	if caseID == "" {
		return nil, flowInvalid("缺少用例 ID")
	}
	if _, err := s.loadCaseContent(caseID); err != nil {
		return nil, err
	}
	flow := req.GetFlow()
	if flow == nil {
		return nil, flowInvalid("缺少流程")
	}
	flow.Id = caseID
	if flow.GetName() == "" {
		if meta, ok := s.store.Get(caseID); ok && meta != nil {
			flow.Name = meta.Name
		}
	}
	if issues := coreflow.Validate(flow); len(issues) > 0 {
		return nil, flowInvalid(issuesMessage(issues))
	}
	content, err := coreflow.Render(flow)
	if err != nil {
		return nil, flowRenderFailed(err.Error())
	}
	message := strings.TrimSpace(req.GetMessage())
	if message == "" {
		message = "积木流程：更新场景编排"
	}
	commitResp, err := s.store.Commit(&consolepb.CommitCaseRequest{
		CaseId:  caseID,
		Content: string(content),
		Message: message,
	})
	if err != nil {
		return nil, flowInvalid(err.Error())
	}
	savedFlow, err := coreflow.Parse(content)
	if err != nil {
		return nil, flowInvalid(err.Error())
	}
	s.attachCaseMeta(savedFlow, caseID)
	return &consolepb.FlowSaveResponse{
		Case:     commitResp.GetCase(),
		Revision: commitResp.GetRevision(),
		Flow:     savedFlow,
	}, nil
}

// FlowValidate 校验流程（Flow 或用例正文）
//
// [EN] Validates a flow or case content.
func (s *Service) FlowValidate(_ context.Context, req *consolepb.FlowValidateRequest) (*consolepb.FlowValidateResponse, error) {
	flow, err := requestFlow(req.GetFlow(), req.GetContent())
	if err != nil {
		if flow == nil && err == errEmptyFlowInput {
			return nil, flowInvalid("缺少流程或用例正文")
		}
		return &consolepb.FlowValidateResponse{
			Ok:     false,
			Issues: []*consolepb.FlowIssue{{Field: "content", Message: err.Error()}},
		}, nil
	}
	issues := coreflow.Validate(flow)
	return &consolepb.FlowValidateResponse{Ok: len(issues) == 0, Issues: issues}, nil
}

// FlowCompile 编译为可执行配置
//
// [EN] Compiles a flow into executable configuration.
func (s *Service) FlowCompile(_ context.Context, req *consolepb.FlowCompileRequest) (*consolepb.FlowCompileResponse, error) {
	flow, err := requestFlow(req.GetFlow(), req.GetContent())
	if err != nil {
		if err == errEmptyFlowInput {
			return nil, flowInvalid("缺少流程或用例正文")
		}
		return nil, flowInvalid(err.Error())
	}
	cfg, err := coreflow.Compile(flow)
	if err != nil {
		return nil, flowCompileFailed(err.Error())
	}
	yamlBytes, jsonBytes, err := coreflow.MarshalConfig(cfg)
	if err != nil {
		return nil, flowCompileFailed(err.Error())
	}
	return &consolepb.FlowCompileResponse{Yaml: string(yamlBytes), Json: string(jsonBytes)}, nil
}

// FlowDebugNode 单步试跑：复用单接口调试引擎发一次真实请求并回填变量
//
// [EN] Debugs one node using the single-API debug engine and returns filled variables.
func (s *Service) FlowDebugNode(ctx context.Context, req *consolepb.FlowDebugNodeRequest) (*consolepb.FlowDebugNodeResponse, error) {
	node := req.GetNode()
	if node == nil {
		return nil, flowInvalid("缺少要试跑的节点")
	}
	if node.GetType() != consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST {
		return nil, bizerr.FlowNodeNotDebugged.Err(bizerr.Args{"id": nodeDebugID(node)})
	}

	baseFlow := req.GetFlow()
	caseID := strings.TrimSpace(req.GetCaseId())
	if baseFlow == nil && caseID != "" {
		if err := s.ready(); err != nil {
			return nil, err
		}
		content, err := s.loadCaseContent(caseID)
		if err != nil {
			return nil, err
		}
		parsed, err := coreflow.Parse([]byte(content))
		if err != nil {
			return nil, flowInvalid(err.Error())
		}
		baseFlow = parsed
	}
	baseFlow = withVariables(baseFlow, req.GetVariables())

	cfg, api, err := coreflow.CompileNode(baseFlow, node)
	if err != nil {
		return nil, flowInvalid(err.Error())
	}
	if cfg.Protocol != "" && cfg.Protocol != "http" {
		return nil, bizerr.FlowNodeNotDebugged.Err(bizerr.Args{"id": nodeDebugID(node)})
	}

	debugReq := &consolepb.DebugCaseRequest{
		CaseId:             caseID,
		ApiName:            api.Name,
		TimeoutSeconds:     req.GetTimeoutSeconds(),
		Environment:        req.GetEnvironment(),
		FollowRedirects:    req.FollowRedirects,
		InsecureSkipVerify: req.InsecureSkipVerify,
		RunProcessors:      req.GetRunProcessors(),
		RunScripts:         req.GetRunScripts(),
	}
	result := coretestcase.DebugConfig(ctx, cfg, api, debugReq, s.secrets)

	variables := make(map[string]string, len(req.GetVariables())+len(result.GetExtractors()))
	for key, value := range req.GetVariables() {
		variables[key] = value
	}
	for _, extractor := range result.GetExtractors() {
		if extractor.GetError() == "" && extractor.GetName() != "" {
			variables[extractor.GetName()] = extractor.GetValue()
		}
	}
	for key, value := range result.GetVariables() {
		variables[key] = value
	}
	if s.logger != nil {
		s.logger.InfoKV("积木节点试跑完成", "node", nodeDebugID(node), "api", result.GetApi(),
			"url", result.GetUrl(), "status", result.GetStatus(), "elapsed_ms", result.GetElapsedMs(), "error", result.GetError())
	}
	return &consolepb.FlowDebugNodeResponse{Result: result, Variables: variables}, nil
}

func (s *Service) loadCaseContent(caseID string) (string, error) {
	if !s.store.HasCase(caseID) {
		return "", caseNotFound(caseID)
	}
	content, err := s.store.Content(caseID)
	if err != nil {
		return "", flowInvalid(err.Error())
	}
	return content, nil
}

func (s *Service) attachCaseMeta(flow *consolepb.Flow, caseID string) {
	if flow == nil {
		return
	}
	flow.Id = caseID
	if flow.GetName() == "" && s.store != nil {
		if meta, ok := s.store.Get(caseID); ok && meta != nil {
			flow.Name = meta.Name
		}
	}
}

var errEmptyFlowInput = fmt.Errorf("缺少流程或用例正文")

func requestFlow(flow *consolepb.Flow, content string) (*consolepb.Flow, error) {
	if flow != nil {
		return flow, nil
	}
	if strings.TrimSpace(content) == "" {
		return nil, errEmptyFlowInput
	}
	parsed, err := coreflow.Parse([]byte(content))
	if err != nil {
		return nil, err
	}
	return parsed, nil
}

func nodeDebugID(node *consolepb.FlowNode) string {
	if node == nil {
		return ""
	}
	if strings.TrimSpace(node.GetId()) != "" {
		return node.GetId()
	}
	return node.GetName()
}

// withVariables 把前序节点回填的变量合入流程变量（同名覆盖）
//
// [EN] Merges variables filled by previous nodes into flow variables (later wins).
func withVariables(base *consolepb.Flow, vars map[string]string) *consolepb.Flow {
	if len(vars) == 0 {
		return base
	}
	if base == nil {
		base = &consolepb.Flow{}
	}
	merged := base.GetVariables()
	index := make(map[string]int, len(merged))
	for i, item := range merged {
		if item != nil {
			index[item.GetName()] = i
		}
	}
	for name, value := range vars {
		if name == "" {
			continue
		}
		if idx, ok := index[name]; ok {
			merged[idx].Value = structpb.NewStringValue(value)
			continue
		}
		index[name] = len(merged)
		merged = append(merged, &consolepb.FlowVariable{Name: name, Value: structpb.NewStringValue(value)})
	}
	base.Variables = merged
	return base
}
