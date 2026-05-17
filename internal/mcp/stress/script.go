/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\mcp\stress\script.go
 * @Description: 脚本钩子工具：引擎选择、上下文约定、示例与可调用函数
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// scriptEngineDoc 引擎选择参考
var scriptEngineDoc = []map[string]string{
	{"engine": "lua", "runtime": "gopher-lua（内置）", "best_for": "签名、编码、轻量钩子；每请求开销最低（默认）"},
	{"engine": "js", "runtime": "goja（内置，k6 同款）", "best_for": "熟悉 JS，需要 JSON 原生操作"},
	{"engine": "go", "runtime": "yaegi 解释执行（内置）", "best_for": "团队只会 Go，或要复用 Go 表达式"},
	{"engine": "exec", "runtime": "外部进程 + JSON 行协议", "best_for": "Python / Ruby / Node 等任意语言，必须配 exec.command"},
}

// scriptExamples 各引擎最小可跑示例，键与 engine 取值一致
var scriptExamples = map[string]string{
	"lua": `script:
  engine: lua
  timeout: 50ms
  request: |
    local ts = tostring(timestamp())
    req.headers["X-Timestamp"] = ts
    req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.method .. "\n" .. req.url .. "\n" .. req.body .. "\n" .. ts)
    vars.last_ts = ts
  response: |
    vars.last_status = tostring(resp.status)`,
	"js": `script:
  engine: js
  request: |
    const ts = String(timestamp());
    req.headers["X-Timestamp"] = ts;
    req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.method + "\n" + req.url + "\n" + req.body + "\n" + ts);
    vars.last_ts = ts;`,
	"go": `script:
  engine: go
  request: |
    package script

    import (
        "fmt"

        rt "github.com/kamalyes/go-stress/pkg/scripting"
    )

    func Request(c *rt.GoContext) error {
        ts := rt.Timestamp()
        c.SetHeader("X-Timestamp", fmt.Sprint(ts))
        c.SetHeader("X-Sign", rt.HMACSHA256(c.Get("app_secret"),
            c.Req.Method+"\n"+c.Req.URL+"\n"+c.Req.Body))
        c.Set("last_ts", fmt.Sprint(ts))
        return nil
    }`,
	"exec": `script:
  engine: exec
  timeout: 200ms
  exec:
    command: ["python3", "scripting/execscript/python/runner.py"]
    env:
      APP_SECRET: "${APP_SECRET}"
  request: |
    ts = str(timestamp())
    req["headers"]["X-Timestamp"] = ts
    req["headers"]["X-Sign"] = hmacSHA256(vars["app_secret"], req["method"] + "\n" + req["url"] + "\n" + req["body"] + "\n" + ts)
    vars["last_ts"] = ts`,
}

// registerScriptGuideTool 注册脚本钩子指南工具
func registerScriptGuideTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_script_guide",
		Description: "写 script.request / script.response 之前先读它：引擎选择（lua/js/go/exec）、配置字段、上下文对象" +
			"（vars / req / resp）、各引擎最小示例、执行时机与失败语义，并返回脚本可调用的全部内置函数" +
			"（可按 engine 或 group 过滤）函数与模板同集合，不要凭记忆编函数名",
		InputSchema: core.Object(map[string]any{
			"engine": core.Prop("string", "只看某个引擎的示例：lua / js / go / exec；留空返回全部"),
			"group":  core.Prop("string", "只看某个函数分组，如 编码与加密 / 随机数据；留空返回全部"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Engine string `json:"engine"`
				Group  string `json:"group"`
			}
			if len(args) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return nil, fmt.Errorf("参数解析失败: %w", err)
				}
			}

			engine := strings.ToLower(strings.TrimSpace(in.Engine))
			if engine != "" {
				if _, ok := scriptExamples[engine]; !ok {
					return nil, fmt.Errorf("engine 只支持 lua / js / go / exec，收到 %q", in.Engine)
				}
			}

			functions := filterFunctionDocs(in.Group)

			return map[string]any{
				"engines": filterEngineDoc(engine),
				"config_fields": map[string]string{
					"engine":   "lua（默认）/ js / go / exec",
					"timeout":  "单个钩子执行上限，默认 100ms；钩子跑在请求热路径上，别写长循环",
					"request":  "请求钩子：变量替换后、发请求前执行，可改写 req 与 vars",
					"response": "响应钩子：提取器之后、断言之前执行，可读写 vars",
					"exec":     "仅 engine=exec：command 为启动命令数组，env 支持 ${ENV} 展开",
					"scope":    "顶层 script 对所有 API 生效；apis[].script 按字段覆盖，显式换 engine 时不回退顶层源码",
				},
				"context": map[string]string{
					"vars": "变量表（静态变量、CSV、提取变量都在里面），读写；删除用 nil / undefined / del",
					"req":  "req.method / req.url / req.headers / req.body：请求钩子读写，响应钩子只读",
					"resp": "resp.status / resp.headers / resp.body / resp.duration_ms：仅响应钩子，只读",
				},
				"timing":    "变量替换 → request 钩子 → 发请求 → 提取器 → response 钩子 → 断言 → 后置处理器",
				"examples":  filterExamples(engine),
				"functions": functions,
				"total":     len(functions),
				"notes": []string{
					"函数与模板同名同集合（模板的 var 除外，脚本直接读写 vars）；Go 引擎用导出名，如 randomInt → rt.RandomInt",
					"脚本专用补充：log(msg) / hmacSHA256(key, data) / jsonPath(body, path)",
					"request 钩子失败该请求不发出，按失败计入报告；response 钩子失败该请求记为失败",
					"脚本内联在配置里，分布式压测随任务下发；exec 的 runner 需要存在于 Slave",
					"脚本不访问数据库/缓存：取数写数用前后置处理器，脚本只算值",
				},
			}, nil
		},
	})
}

// filterFunctionDocs 按分组过滤函数目录；group 为空返回全部
func filterFunctionDocs(group string) []config.FunctionDoc {
	group = strings.TrimSpace(group)
	docs := config.FunctionCatalog()
	if group == "" {
		return docs
	}
	out := make([]config.FunctionDoc, 0, len(docs))
	for _, doc := range docs {
		if doc.Group == group {
			out = append(out, doc)
		}
	}
	return out
}

// filterEngineDoc 过滤引擎说明；engine 为空返回全部
func filterEngineDoc(engine string) []map[string]string {
	if engine == "" {
		return scriptEngineDoc
	}
	out := make([]map[string]string, 0, 1)
	for _, item := range scriptEngineDoc {
		if item["engine"] == engine {
			out = append(out, item)
		}
	}
	return out
}

// filterExamples 过滤引擎示例；engine 为空返回全部
func filterExamples(engine string) map[string]string {
	if engine != "" {
		return map[string]string{engine: scriptExamples[engine]}
	}
	return scriptExamples
}

// functionCatalogDoc 按分组列出内置函数，供 stress_config_schema 追加
//
// 与前端 /api/v1/functions 读同一份目录：这样模型看到的函数清单不会与实现脱节
func functionCatalogDoc() string {
	docs := config.FunctionCatalog()
	var b strings.Builder
	b.WriteString("\n\n## 当前可用内置函数（")
	b.WriteString(strconv.Itoa(len(docs)))
	b.WriteString(" 个）\n\n")
	b.WriteString("同一套函数可用于：URL / 请求头 / 请求体 / variables 的值 / 处理器字段（query、args、topic、key、value）/\n")
	b.WriteString("提取器 expression / 断言 expect（含嵌套对象）/ gRPC metadata / 脚本钩子（script.request、script.response）\n")

	group := ""
	for _, doc := range docs {
		if doc.Group != group {
			group = doc.Group
			b.WriteString("\n### ")
			b.WriteString(group)
			b.WriteString("\n")
		}
		b.WriteString("- ")
		b.WriteString(doc.Name)
		if doc.Args == "" {
			b.WriteString("()")
		} else {
			b.WriteString("(")
			b.WriteString(doc.Args)
			b.WriteString(")")
		}
		b.WriteString("：")
		b.WriteString(doc.Summary)
		if doc.Scope == config.FunctionScopeScript {
			b.WriteString("（仅脚本")
			if doc.GoName != "" {
				b.WriteString("，Go: ")
				b.WriteString(doc.GoName)
			}
			b.WriteString("）")
		}
		b.WriteString("\n")
	}

	b.WriteString("\n脚本里函数名与模板一致；Go 引擎用导出名（randomInt → rt.RandomInt、md5 → rt.MD5）")
	b.WriteString("引擎选择、上下文与示例用 stress_script_guide 查\n")
	return b.String()
}
