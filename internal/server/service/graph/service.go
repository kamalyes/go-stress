/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\graph\service.go
 * @Description: 资产图 RPC：汇总接口定义、用例接口引用与计划阶段用例构图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package graph

import (
	"context"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	"github.com/kamalyes/go-stress/internal/core/graph"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/model"
	"gopkg.in/yaml.v3"
)

// Settings 资产图 RPC 服务构造参数
//
// [EN] Dependencies of the asset graph RPC service.
type Settings struct {
	Logger  logger.ILogger
	ApiDefs *coreapidef.APIDefStore
	Cases   *coretestcase.Store
	Plans   *coreplan.PlanStore
}

// Service 资产图 RPC 服务
//
// [EN] Asset graph RPC service.
type Service struct {
	consolepb.UnimplementedGraphServiceServer

	logger  logger.ILogger
	apiDefs *coreapidef.APIDefStore
	cases   *coretestcase.Store
	plans   *coreplan.PlanStore
}

// New 创建资产图 RPC 服务
//
// [EN] Creates the asset graph RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{
		logger:  log,
		apiDefs: settings.ApiDefs,
		cases:   settings.Cases,
		plans:   settings.Plans,
	}
}

// GetAssetGraph 读取接口资产图
//
// [EN] Returns the asset and execution-chain graph.
func (s *Service) GetAssetGraph(_ context.Context, _ *consolepb.GetAssetGraphRequest) (*consolepb.AssetGraph, error) {
	input := graph.Input{}
	if s.apiDefs != nil {
		for _, def := range s.apiDefs.List() {
			input.APIs = append(input.APIs, graph.API{
				ID:     def.ID,
				Name:   def.Name,
				Method: def.Method,
				Path:   def.Path,
			})
		}
	}
	if s.cases != nil {
		for _, item := range s.cases.List() {
			node := graph.Case{ID: item.ID, Name: item.Name}
			if content, err := s.cases.Content(item.ID); err == nil {
				var parsed struct {
					APIs []struct {
						Name      string   `yaml:"name" json:"name"`
						Method    string   `yaml:"method" json:"method"`
						Path      string   `yaml:"path" json:"path"`
						DependsOn []string `yaml:"depends_on" json:"depends_on"`
					} `yaml:"apis" json:"apis"`
				}
				if yaml.Unmarshal([]byte(content), &parsed) == nil {
					for _, api := range parsed.APIs {
						node.APIs = append(node.APIs, graph.CaseAPI{
							Name:      api.Name,
							Method:    api.Method,
							Path:      api.Path,
							DependsOn: api.DependsOn,
						})
					}
				}
			}
			input.Cases = append(input.Cases, node)
		}
	}
	if s.plans != nil {
		for _, p := range s.plans.List() {
			item := graph.Plan{ID: p.ID, Name: p.Name}
			for _, stage := range p.Stages {
				item.CaseIDs = append(item.CaseIDs, stage.Cases...)
			}
			input.Plans = append(input.Plans, item)
		}
	}
	return graphToPB(graph.Build(input)), nil
}

// graphToPB 资产图领域结果转协议
//
// [EN] Converts a built graph into its proto message.
func graphToPB(built model.Graph) *consolepb.AssetGraph {
	out := &consolepb.AssetGraph{
		Summary: &consolepb.GraphSummary{
			Apis:          int32(built.Summary.APIs),
			Cases:         int32(built.Summary.Cases),
			Plans:         int32(built.Summary.Plans),
			Edges:         int32(built.Summary.Edges),
			Orphans:       int32(built.Summary.Orphans),
			DanglingEdges: int32(built.Summary.DanglingTo),
		},
	}
	out.Nodes = make([]*consolepb.GraphNode, 0, len(built.Nodes))
	for _, node := range built.Nodes {
		meta := make(map[string]string, len(node.Meta))
		for key, value := range node.Meta {
			meta[key] = value
		}
		out.Nodes = append(out.Nodes, &consolepb.GraphNode{
			Id:     node.ID,
			Kind:   nodeKindToPB(node.Kind),
			Label:  node.Label,
			Detail: node.Detail,
			Meta:   meta,
		})
	}
	out.Edges = make([]*consolepb.GraphEdge, 0, len(built.Edges))
	for _, edge := range built.Edges {
		out.Edges = append(out.Edges, &consolepb.GraphEdge{
			From: edge.From,
			To:   edge.To,
			Kind: edgeKindToPB(edge.Kind),
		})
	}
	return out
}

// nodeKindToPB 节点类型字面量转枚举
//
// [EN] Converts a node kind literal into its enum.
func nodeKindToPB(kind string) consolepb.GraphNodeKind {
	switch kind {
	case graph.KindAPI:
		return consolepb.GraphNodeKind_GRAPH_NODE_KIND_API
	case graph.KindCase:
		return consolepb.GraphNodeKind_GRAPH_NODE_KIND_CASE
	case graph.KindPlan:
		return consolepb.GraphNodeKind_GRAPH_NODE_KIND_PLAN
	default:
		return consolepb.GraphNodeKind_GRAPH_NODE_KIND_UNSPECIFIED
	}
}

// edgeKindToPB 边类型字面量转枚举
//
// [EN] Converts an edge kind literal into its enum.
func edgeKindToPB(kind string) consolepb.GraphEdgeKind {
	switch kind {
	case graph.EdgeReferences:
		return consolepb.GraphEdgeKind_GRAPH_EDGE_KIND_REFERENCES
	case graph.EdgeDependsOn:
		return consolepb.GraphEdgeKind_GRAPH_EDGE_KIND_DEPENDS_ON
	case graph.EdgeContains:
		return consolepb.GraphEdgeKind_GRAPH_EDGE_KIND_CONTAINS
	default:
		return consolepb.GraphEdgeKind_GRAPH_EDGE_KIND_UNSPECIFIED
	}
}
