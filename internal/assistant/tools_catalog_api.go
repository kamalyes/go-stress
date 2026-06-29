/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 09:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 09:40:00
 * @FilePath: \go-stress\assistant\tools_catalog_api.go
 * @Description: 工具目录与技能导入接口：控制台「工具与技能」页据此展示 MCP 能力并自我进化
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp"
)

// maxSkillBody 新建 / 导入技能的请求体上限：instructions 可能比较长
const maxSkillBody = 64 << 10

// toolGroupLabels 工具前缀 → 分组名：前端按这个分组展示，避免 50 多个工具平铺
var toolGroupLabels = map[string]string{
	"stress":      "压测用例",
	"cluster":     "集群与任务",
	"workflow":    "Agent 工作流",
	"task":        "编排",
	"workspace":   "文件",
	"shell":       "命令",
	"browser":     "浏览器",
	"ops":         "系统探测",
	"pet":         "提醒",
	"skill":       "技能",
	"ecosystem":   "生态",
	"requirement": "需求与用例",
	"testcase":    "需求与用例",
	"remote":      "远程 MCP",
}

// HandleTools GET /api/v1/assistant/tools：工具清单与 MCP 接入信息
func (s *Service) HandleTools(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	if s.tools == nil {
		writeJSON(w, http.StatusOK, map[string]any{"tools": []any{}, "mcp": nil})
		return
	}

	specs := s.tools.Specs()
	tools := make([]map[string]any, 0, len(specs))
	groups := make([]string, 0, len(toolGroupLabels))
	seen := make(map[string]bool, len(toolGroupLabels))
	for _, spec := range specs {
		group, label := groupOfTool(spec.Name)
		tools = append(tools, map[string]any{
			"name":        spec.Name,
			"title":       spec.Title,
			"description": spec.Description,
			"group":       group,
			"group_label": label,
			"annotations": spec.Annotations,
			"schema":      spec.InputSchema,
		})
		if !seen[group] {
			seen[group] = true
			groups = append(groups, group)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"tools":  tools,
		"groups": groups,
		"mcp": map[string]any{
			"endpoint": "/mcp",
			"protocol": mcp.ProtocolVersion,
			"count":    len(tools),
			"hint": "MCP 客户端按 Streamable HTTP 连接 http://<master>:8080/mcp，" +
				"先 initialize 再 tools/list",
		},
	})
}

// groupOfTool 取工具名里下划线前的部分作为分组
func groupOfTool(name string) (string, string) {
	group := name
	if index := strings.Index(name, "_"); index > 0 {
		group = name[:index]
	}
	label, ok := toolGroupLabels[group]
	if !ok {
		label = "其它"
	}
	return group, label
}

// HandleSkillImport POST /api/v1/assistant/skills/import：导入外部技能
//
// 直接复用 MCP 的 skill_import 工具，导入规则与助手里手动导入完全一致
func (s *Service) HandleSkillImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	args, ok := readSkillBody(w, r)
	if !ok {
		return
	}
	// 含 dir / files 的请求走技能包平铺导入；其它请求体仍交给 MCP skill_import 工具
	var probe map[string]json.RawMessage
	if json.Unmarshal(args, &probe) == nil && (probe["dir"] != nil || probe["files"] != nil) {
		s.handleSkillPackageImport(w, args)
		return
	}
	s.callSkillTool(w, r, "skill_import", args)
}

// callSkillTool 调 MCP 工具并回传统一格式；工具报错按 400 返回
func (s *Service) callSkillTool(w http.ResponseWriter, r *http.Request, name string, args json.RawMessage) {
	if s.tools == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "工具服务未就绪"})
		return
	}
	text, failed, err := s.tools.CallTool(r.Context(), name, args)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if failed {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": strings.TrimSpace(text)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": text})
}

// readSkillBody 读取并校验请求体是 JSON 对象
func readSkillBody(w http.ResponseWriter, r *http.Request) (json.RawMessage, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSkillBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return nil, false
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体必须是 JSON 对象"})
		return nil, false
	}
	return json.RawMessage(trimmed), true
}
