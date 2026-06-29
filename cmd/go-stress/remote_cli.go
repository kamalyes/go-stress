/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\cmd\go-stress\remote_cli.go
 * @Description: 终端 CLI：模型目录与通知中心查看（复用 Master HTTP 接口）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var notifyReadAll bool

func registerRemoteFlags() {
	flag.BoolVar(&notifyReadAll, "notify-read-all", false, "查看通知前先将全部通知标记为已读")
}

func remoteRequest(method, path string, body any) ([]byte, error) {
	token := tuiToken
	if token == "" {
		token = os.Getenv("GO_STRESS_API_TOKEN")
	}
	base := strings.TrimRight(strings.TrimSpace(tuiURL), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, base+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

// runModelsCLI 打印模型目录与角色解析结果
func runModelsCLI() {
	raw, err := remoteRequest(http.MethodGet, "/api/v1/assistant/model-catalog", nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "❌ 获取模型目录失败:", err)
		return
	}
	var payload struct {
		Catalog struct {
			Version   string `json:"version"`
			Providers []struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				BaseURL  string `json:"base_url"`
				Protocol string `json:"protocol"`
			} `json:"providers"`
			Models []struct {
				ID          string `json:"id"`
				Provider    string `json:"provider"`
				DisplayName string `json:"display_name"`
				Context     int    `json:"context_window"`
			} `json:"models"`
		} `json:"catalog"`
		ResolvedRoles map[string][]struct {
			Model    string `json:"model"`
			Provider string `json:"provider"`
		} `json:"resolved_roles"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		fmt.Fprintln(os.Stderr, "❌ 解析模型目录失败:", err)
		return
	}
	fmt.Printf("\x1b[1;36m模型目录\x1b[0m v%s · Provider %d · Model %d\n\n",
		payload.Catalog.Version, len(payload.Catalog.Providers), len(payload.Catalog.Models))
	for _, provider := range payload.Catalog.Providers {
		fmt.Printf("  \x1b[1m%-14s\x1b[0m %-20s %-10s %s\n", provider.ID, provider.Name, provider.Protocol, provider.BaseURL)
	}
	fmt.Println()
	for _, model := range payload.Catalog.Models {
		fmt.Printf("  %-28s %-14s %-20s 上下文 %d\n", model.ID, model.Provider, model.DisplayName, model.Context)
	}
	fmt.Println()
	fmt.Println("\x1b[1;36m角色路由\x1b[0m")
	roles := make([]string, 0, len(payload.ResolvedRoles))
	for role := range payload.ResolvedRoles {
		roles = append(roles, role)
	}
	for _, role := range roles {
		names := make([]string, 0, len(payload.ResolvedRoles[role]))
		for _, item := range payload.ResolvedRoles[role] {
			names = append(names, item.Model)
		}
		fmt.Printf("  %-12s → %s\n", role, strings.Join(names, " → "))
	}
}

// runNotifyCLI 查看通知中心，可选先全部标记已读
func runNotifyCLI() {
	if notifyReadAll {
		if _, err := remoteRequest(http.MethodPost, "/api/v1/assistant/notifications", map[string]string{"action": "all_read"}); err != nil {
			fmt.Fprintln(os.Stderr, "❌ 标记已读失败:", err)
			return
		}
		fmt.Println("✅ 全部通知已标记为已读")
	}
	raw, err := remoteRequest(http.MethodGet, "/api/v1/assistant/notifications?limit=50", nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "❌ 获取通知失败:", err)
		return
	}
	var payload struct {
		Notifications []struct {
			Level   string `json:"level"`
			Source  string `json:"source"`
			Title   string `json:"title"`
			Message string `json:"message"`
			Read    bool   `json:"read"`
			At      string `json:"at"`
		} `json:"notifications"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		fmt.Fprintln(os.Stderr, "❌ 解析通知失败:", err)
		return
	}
	if len(payload.Notifications) == 0 {
		fmt.Println("（暂无通知）")
		return
	}
	for _, item := range payload.Notifications {
		mark := "●"
		if item.Read {
			mark = "○"
		}
		fmt.Printf("%s [%-7s] %-24s %-36s %s\n", mark, item.Level, item.Title, item.Message, item.At)
	}
}
