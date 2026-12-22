/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\internal\app\server\function_debug.go
 * @Description: 自定义函数在线调试接口：填参数直接试跑模板/脚本，返回输出与报错
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	_ "github.com/kamalyes/go-stress/pkg/scripting/function" // 注册脚本自定义函数运行时
)

type functionDebugRequest struct {
	Lang      string            `json:"lang"`
	Template  string            `json:"template"`
	Code      string            `json:"code"`
	Params    []string          `json:"params"`
	Args      map[string]string `json:"args"`
	Timeout   string            `json:"timeout"`
	Command   []string          `json:"command"`
	Variables map[string]string `json:"variables"`
}

type functionDebugResponse struct {
	Ok        bool    `json:"ok"`
	Output    string  `json:"output"`
	Error     string  `json:"error,omitempty"`
	ElapsedMS float64 `json:"elapsed_ms"`
}

// handleFunctionDebug 试跑一个自定义函数（不落库、不影响正在运行的任务）
func (hs *consoleServer) handleFunctionDebug(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(functionDebugResponse{Ok: false, Error: "仅支持 POST"})
		return
	}
	var req functionDebugRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_ = json.NewEncoder(w).Encode(functionDebugResponse{Ok: false, Error: "请求体不是合法 JSON: " + err.Error()})
		return
	}

	resolver := config.NewVariableResolver()
	const debugName = "debugFn"
	def := config.CustomFunctionConfig{
		Lang:     req.Lang,
		Template: req.Template,
		Code:     req.Code,
		Params:   req.Params,
		Timeout:  req.Timeout,
		Command:  req.Command,
	}
	if err := resolver.SetFunctions(map[string]config.CustomFunctionConfig{debugName: def}); err != nil {
		_ = json.NewEncoder(w).Encode(functionDebugResponse{Ok: false, Error: err.Error()})
		return
	}
	if len(req.Variables) > 0 {
		vars := make(map[string]any, len(req.Variables))
		for key, value := range req.Variables {
			vars[key] = value
		}
		resolver.SetVariables(vars)
	}

	args := make([]any, len(req.Params))
	for i, param := range req.Params {
		args[i] = req.Args[param]
	}
	start := time.Now()
	output, err := resolver.CallFunction(debugName, args...)
	resp := functionDebugResponse{
		Ok:        err == nil,
		Output:    output,
		ElapsedMS: float64(time.Since(start).Microseconds()) / 1000,
	}
	if err != nil {
		resp.Error = err.Error()
	}
	_ = json.NewEncoder(w).Encode(resp)
}
