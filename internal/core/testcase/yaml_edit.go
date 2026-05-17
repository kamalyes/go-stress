/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\yaml_edit.go
 * @Description: 旧场景编排接口统一收敛到 Flow IR：SaveScenario / AddSteps / CreateFromDefs
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	coreflow "github.com/kamalyes/go-stress/internal/core/flow"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

// SaveScenario 保存场景编排：按步骤顺序重排请求节点，并写入控制器参数
//
// 旧编排接口不再直接改 YAML 文本，而是经过 Flow IR 解析 → 修改 → 统一渲染，
// 保证与积木画布同一套结构（控制块、依赖边都会完整保留）。
//
// [EN] Saves scenario ordering through the unified Flow IR: parse → mutate → render.
func (s *Store) SaveScenario(req *consolepb.ScenarioSaveRequest) (*consolepb.ScenarioSaveResponse, error) {
	if len(req.GetSteps()) == 0 {
		return nil, fmt.Errorf("场景至少需要一个步骤")
	}
	content, err := s.Content(req.GetCaseId())
	if err != nil {
		return nil, err
	}
	next, err := applyScenarioToFlow(content, req)
	if err != nil {
		return nil, err
	}
	message := strings.TrimSpace(req.GetMessage())
	if message == "" {
		message = "场景编排：调整步骤顺序与控制器"
	}
	out, err := s.Commit(&consolepb.CommitCaseRequest{CaseId: req.GetCaseId(), Content: next, Message: message})
	if err != nil {
		return nil, err
	}
	return &consolepb.ScenarioSaveResponse{Case: out.GetCase(), Revision: out.GetRevision()}, nil
}

// AddSteps 往用例里追加步骤并生成新版本
//
// [EN] Appends steps to a case through the unified Flow IR.
func (s *Store) AddSteps(req *consolepb.AddCaseStepsRequest, defs *apidef.APIDefStore) (*consolepb.AddCaseStepsResponse, error) {
	if len(req.GetSteps()) == 0 {
		return nil, fmt.Errorf("至少需要一个步骤")
	}
	content, err := s.Content(req.GetCaseId())
	if err != nil {
		return nil, err
	}
	next, added, err := applyStepsToFlow(content, req, s, defs)
	if err != nil {
		return nil, err
	}
	message := strings.TrimSpace(req.GetMessage())
	if message == "" {
		message = fmt.Sprintf("添加步骤：%s", strings.Join(added, "、"))
	}
	out, err := s.Commit(&consolepb.CommitCaseRequest{CaseId: req.GetCaseId(), Content: next, Message: message})
	if err != nil {
		return nil, err
	}
	if added == nil {
		added = []string{}
	}
	return &consolepb.AddCaseStepsResponse{Case: out.GetCase(), Revision: out.GetRevision(), Added: added}, nil
}

// CreateFromDefs 用多个接口定义生成一份新用例，并按顺序串成依赖链
//
// [EN] Creates a case from API definitions chained in order through the unified Flow IR.
func (s *Store) CreateFromDefs(defs *apidef.APIDefStore, req *consolepb.CreateCaseFromDefsRequest) (*consolepb.CreateCaseFromDefsResponse, error) {
	if len(req.GetDefIds()) == 0 {
		return nil, fmt.Errorf("至少选择一个接口定义")
	}
	if defs == nil {
		return nil, fmt.Errorf("接口定义存储不可用")
	}
	concurrency := int(req.GetConcurrency())
	if concurrency <= 0 {
		concurrency = 10
	}
	requests := int(req.GetRequests())
	if requests <= 0 {
		requests = 100
	}
	flow := &consolepb.Flow{
		Layout: "apis",
		Settings: &consolepb.FlowSettings{
			Protocol:    string(config.ProtocolHTTP),
			Concurrency: uint64(concurrency),
			Requests:    uint64(requests),
		},
	}
	prevID := ""
	firstName := ""
	for i, defID := range req.GetDefIds() {
		api, ok := definitionAPIConfig(defs, defID)
		if !ok {
			return nil, fmt.Errorf("接口定义 %s 不存在", defID)
		}
		id := strings.TrimSpace(api.Name)
		if id == "" {
			id = fmt.Sprintf("api_%d", i+1)
		}
		node := coreflow.NodeFromAPIConfig(api, id)
		if prevID != "" {
			node.DependsOn = []string{prevID}
			flow.Edges = append(flow.Edges, &consolepb.FlowEdge{From: prevID, To: node.Id})
		}
		flow.Nodes = append(flow.Nodes, node)
		if firstName == "" {
			firstName = requestNodeName(node)
		}
		prevID = node.Id
	}
	data, err := coreflow.Render(flow)
	if err != nil {
		return nil, fmt.Errorf("生成用例失败: %w", err)
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = firstName + " 等场景"
	}
	created, err := s.Create(&consolepb.CreateCaseRequest{
		Name:     name,
		FolderId: req.GetFolderId(),
		Content:  string(data),
	})
	if err != nil {
		return nil, err
	}
	return &consolepb.CreateCaseFromDefsResponse{Case: created.GetCase(), Apis: int32(len(flow.Nodes))}, nil
}

// applyScenarioToFlow 在 Flow IR 上重排请求节点并写入控制器字段
//
// [EN] Reorders request nodes and applies controller fields on the Flow IR.
func applyScenarioToFlow(content string, req *consolepb.ScenarioSaveRequest) (string, error) {
	flow, err := coreflow.Parse([]byte(content))
	if err != nil {
		return "", err
	}
	requestNodes := make([]*consolepb.FlowNode, 0, len(flow.GetNodes()))
	otherNodes := make([]*consolepb.FlowNode, 0)
	byName := make(map[string]*consolepb.FlowNode, len(flow.GetNodes()))
	for _, node := range flow.GetNodes() {
		if node == nil {
			continue
		}
		if isRequestNode(node) {
			requestNodes = append(requestNodes, node)
			if name := strings.TrimSpace(node.GetName()); name != "" {
				byName[name] = node
			}
			continue
		}
		otherNodes = append(otherNodes, node)
	}

	steps := req.GetSteps()
	ordered := make([]*consolepb.FlowNode, 0, len(requestNodes))
	used := make(map[string]bool, len(steps))
	stepByName := make(map[string]*consolepb.CaseScenarioStep, len(steps))
	for _, step := range steps {
		name := strings.TrimSpace(step.GetName())
		if name == "" {
			return "", fmt.Errorf("步骤缺少接口名")
		}
		node, ok := byName[name]
		if !ok {
			return "", fmt.Errorf("用例里没有名为 %s 的接口", name)
		}
		if used[name] {
			return "", fmt.Errorf("步骤 %s 重复出现，同一个接口只能编排一次", name)
		}
		used[name] = true
		stepByName[name] = step
		ordered = append(ordered, node)
	}
	// 编排里没提到的接口按原顺序补在后面：宁可多跑，也不要因为一次保存把接口丢掉
	for _, node := range requestNodes {
		name := strings.TrimSpace(node.GetName())
		if name == "" || !used[name] {
			ordered = append(ordered, node)
		}
	}

	stepNodes := make([]*consolepb.FlowNode, 0, len(steps))
	for _, node := range ordered {
		name := strings.TrimSpace(node.GetName())
		step := stepByName[name]
		if step == nil {
			continue
		}
		if err := applyScenarioStep(node, step); err != nil {
			return "", err
		}
		stepNodes = append(stepNodes, node)
	}

	if req.GetLinkDepends() {
		stepIDs := make(map[string]bool, len(stepNodes))
		for _, node := range stepNodes {
			stepIDs[node.GetId()] = true
		}
		// 旧依赖边指向被编排步骤的统统清掉，再按步骤顺序重新串链
		edges := make([]*consolepb.FlowEdge, 0, len(flow.GetEdges()))
		for _, edge := range flow.GetEdges() {
			if edge == nil || stepIDs[edge.GetTo()] {
				continue
			}
			edges = append(edges, edge)
		}
		prevID := ""
		for _, node := range stepNodes {
			if prevID == "" {
				node.DependsOn = nil
			} else {
				node.DependsOn = []string{prevID}
				edges = append(edges, &consolepb.FlowEdge{From: prevID, To: node.GetId()})
			}
			prevID = node.GetId()
		}
		flow.Edges = edges
	}

	flow.Nodes = append(append([]*consolepb.FlowNode{}, ordered...), otherNodes...)
	out, err := coreflow.Render(flow)
	if err != nil {
		return "", fmt.Errorf("生成用例失败: %w", err)
	}
	return string(out), nil
}

// applyScenarioStep 把编排步骤的控制器字段写到请求节点
//
// [EN] Applies controller fields of a scenario step to a request node.
func applyScenarioStep(node *consolepb.FlowNode, step *consolepb.CaseScenarioStep) error {
	req, err := coreflow.RequestConfigOfNode(node)
	if err != nil {
		return err
	}
	repeat := int(step.GetRepeat())
	if repeat < 0 {
		repeat = 0
	}
	req.Repeat = int32(repeat)
	req.Once = step.GetOnce()
	if ms := step.GetThinkTimeMs(); ms > 0 {
		node.ThinkTime = &consolepb.FlowThinkTimeConfig{
			Type:  "constant",
			Delay: durationpb.New(time.Duration(ms) * time.Millisecond),
		}
	} else {
		node.ThinkTime = nil
	}
	node.Condition = strings.TrimSpace(step.GetCondition())
	return nil
}

// applyStepsToFlow 在 Flow IR 上追加步骤
//
// [EN] Appends steps to a flow IR.
func applyStepsToFlow(content string, req *consolepb.AddCaseStepsRequest, store *Store, defs *apidef.APIDefStore) (string, []string, error) {
	flow, err := coreflow.Parse([]byte(content))
	if err != nil {
		return "", nil, err
	}
	existing := make(map[string]bool, len(flow.GetNodes()))
	for _, node := range flow.GetNodes() {
		if node == nil {
			continue
		}
		if id := strings.TrimSpace(node.GetId()); id != "" {
			existing[id] = true
		}
		if name := strings.TrimSpace(node.GetName()); name != "" {
			existing[name] = true
		}
	}
	lastID := ""
	for _, node := range flow.GetNodes() {
		if node == nil || !isRequestNode(node) {
			continue
		}
		lastID = node.GetId()
	}

	added := make([]string, 0, len(req.GetSteps()))
	for _, step := range req.GetSteps() {
		node, name, err := resolveStepFlowNode(step, store, defs, flow)
		if err != nil {
			return "", nil, err
		}
		// 同名接口会让 depends_on / 变量引用全指错对象，这里直接补后缀而不是报错
		name = uniqueStepName(name, existing)
		node.Id = name
		node.Name = name
		existing[name] = true
		if req.GetLinkDepends() && lastID != "" {
			node.DependsOn = []string{lastID}
			flow.Edges = appendUniqueEdge(flow.Edges, &consolepb.FlowEdge{From: lastID, To: node.Id})
		}
		flow.Nodes = append(flow.Nodes, node)
		lastID = node.Id
		added = append(added, name)
	}
	out, err := coreflow.Render(flow)
	if err != nil {
		return "", nil, fmt.Errorf("生成用例失败: %w", err)
	}
	return string(out), added, nil
}

// resolveStepFlowNode 按来源生成一个请求节点
//
// [EN] Builds one request node according to the step source.
func resolveStepFlowNode(step *consolepb.CaseStepInput, store *Store, defs *apidef.APIDefStore, flow *consolepb.Flow) (*consolepb.FlowNode, string, error) {
	switch step.GetKind() {
	case "def":
		if defs == nil {
			return nil, "", fmt.Errorf("接口定义存储不可用")
		}
		api, ok := definitionAPIConfig(defs, step.GetRef())
		if !ok {
			return nil, "", fmt.Errorf("接口定义 %s 不存在", step.GetRef())
		}
		node := coreflow.NodeFromAPIConfig(api, strings.TrimSpace(api.Name))
		return node, api.Name, nil

	case "case":
		content, err := store.Content(step.GetFromCase())
		if err != nil {
			return nil, "", fmt.Errorf("来源用例读取失败: %w", err)
		}
		source, err := coreflow.Parse([]byte(content))
		if err != nil {
			return nil, "", fmt.Errorf("来源用例解析失败: %w", err)
		}
		target := strings.TrimSpace(step.GetApiName())
		for _, node := range source.GetNodes() {
			if node == nil || !isRequestNode(node) {
				continue
			}
			if strings.TrimSpace(node.GetName()) != target && strings.TrimSpace(node.GetId()) != target {
				continue
			}
			cloned := proto.Clone(node).(*consolepb.FlowNode)
			// 来源用例的依赖在新用例里可能不存在，拷贝时清空
			cloned.DependsOn = nil
			return cloned, requestNodeName(cloned), nil
		}
		return nil, "", fmt.Errorf("来源用例里没有名为 %s 的接口", target)

	case "manual":
		name := strings.TrimSpace(step.GetName())
		if name == "" {
			name = "新接口"
		}
		method := strings.ToUpper(strings.TrimSpace(step.GetMethod()))
		if method == "" {
			method = http.MethodGet
		}
		node := &consolepb.FlowNode{
			Id:   name,
			Name: name,
			Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST,
			Config: &consolepb.FlowNode_Http{Http: &consolepb.FlowRequestConfig{
				Method: method,
				Url:    strings.TrimSpace(step.GetUrl()),
			}},
		}
		return node, name, nil

	default:
		return nil, "", fmt.Errorf("未知的步骤来源: %s", step.GetKind())
	}
}

// uniqueStepName 同名时补后缀，保证 apis 里每个接口名唯一
func uniqueStepName(name string, existing map[string]bool) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "新接口"
	}
	if !existing[name] {
		return name
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", name, i)
		if !existing[candidate] {
			return candidate
		}
	}
}

// requestNodeName 请求节点的可读名称：优先 name，其次 id
func requestNodeName(node *consolepb.FlowNode) string {
	if node == nil {
		return ""
	}
	if name := strings.TrimSpace(node.GetName()); name != "" {
		return name
	}
	return strings.TrimSpace(node.GetId())
}

func isRequestNode(node *consolepb.FlowNode) bool {
	if node == nil {
		return false
	}
	switch node.GetType() {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION:
		return true
	default:
		return false
	}
}

func appendUniqueEdge(edges []*consolepb.FlowEdge, edge *consolepb.FlowEdge) []*consolepb.FlowEdge {
	if edge == nil || edge.From == "" || edge.To == "" {
		return edges
	}
	for _, item := range edges {
		if item != nil && item.From == edge.From && item.To == edge.To {
			return edges
		}
	}
	return append(edges, edge)
}
