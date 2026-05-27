/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\update\update.go
 * @Description: 控制台一键更新领域逻辑：model.UpdateRelease 检查、SHA256 校验下载、原子换装与失败回滚
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// Checker model.UpdateRelease 检查器
type Checker struct {
	Repo           string
	CurrentVersion string
	APIBase        string
	Client         *http.Client
}

// NewChecker 创建检查器；repo 形如 kamalyes/go-stress
func NewChecker(repo, currentVersion string) *Checker {
	return &Checker{
		Repo:           repo,
		CurrentVersion: currentVersion,
		APIBase:        "https://api.github.com",
		Client:         &http.Client{Timeout: 10 * time.Second},
	}
}

// Check 查询最新 model.UpdateRelease 并判断是否有更新
//
// [EN] Fetches the latest release and checks whether a newer version exists.
func (c *Checker) Check(ctx context.Context) (*model.UpdateCheckResult, error) {
	base := strings.TrimRight(c.APIBase, "/")
	if base == "" {
		base = "https://api.github.com"
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	url := fmt.Sprintf("%s/repos/%s/releases/latest", base, c.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "go-stress-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("检查更新失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("检查更新失败: HTTP %d", resp.StatusCode)
	}
	var payload struct {
		TagName     string              `json:"tag_name"`
		Body        string              `json:"body"`
		PublishedAt string              `json:"published_at"`
		Assets      []model.UpdateAsset `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("解析发布信息失败: %w", err)
	}
	release := model.UpdateRelease{
		Version:     strings.TrimPrefix(strings.TrimSpace(payload.TagName), "v"),
		TagName:     payload.TagName,
		Notes:       payload.Body,
		PublishedAt: payload.PublishedAt,
		Assets:      payload.Assets,
	}
	result := &model.UpdateCheckResult{
		CurrentVersion: c.CurrentVersion,
		LatestVersion:  release.Version,
		Release:        release,
		HasUpdate:      CompareVersions(c.CurrentVersion, release.Version) < 0,
		DockerHint:     DockerHint(),
	}
	result.PlatformAsset = matchPlatformAsset(release.Assets)
	return result, nil
}

// matchPlatformAsset 按当前系统与架构匹配发布产物
func matchPlatformAsset(assets []model.UpdateAsset) *model.UpdateAsset {
	goos, goarch := runtime.GOOS, runtime.GOARCH
	for i := range assets {
		name := strings.ToLower(assets[i].Name)
		if strings.Contains(name, goos) && (strings.Contains(name, goarch) || strings.Contains(name, archAlias(goarch))) {
			return &assets[i]
		}
	}
	return nil
}

// archAlias 架构别名：x86_64 / amd64、aarch64 / arm64
func archAlias(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	default:
		return goarch
	}
}

// CompareVersions 比较两个语义化版本：a<b 返回 -1，相等 0，a>b 返回 1
//
// [EN] Compares two dotted versions, returning -1, 0 or 1.
func CompareVersions(a, b string) int {
	left := parseVersion(a)
	right := parseVersion(b)
	for i := 0; i < 3; i++ {
		if left[i] < right[i] {
			return -1
		}
		if left[i] > right[i] {
			return 1
		}
	}
	return 0
}

// parseVersion 把 v1.2.3 拆成三段数字，非法段按 0 处理
func parseVersion(raw string) [3]int {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
	// 去掉预发布后缀与元数据
	if idx := strings.IndexAny(raw, "-+"); idx >= 0 {
		raw = raw[:idx]
	}
	parts := strings.Split(raw, ".")
	out := [3]int{}
	for i := 0; i < 3 && i < len(parts); i++ {
		value, err := strconv.Atoi(parts[i])
		if err != nil || value < 0 {
			value = 0
		}
		out[i] = value
	}
	return out
}

// DockerHint 检测是否运行在容器中，给出镜像更新提示
func DockerHint() string {
	if strings.TrimSpace(os.Getenv("GO_STRESS_IN_DOCKER")) == "1" {
		return "当前运行在容器中：请拉取新镜像后重建容器，不要在容器内直接替换二进制"
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return "当前运行在容器中：请拉取新镜像后重建容器，不要在容器内直接替换二进制"
	}
	return ""
}

// DownloadAndVerify 下载更新包并校验 SHA256；校验失败删除临时文件
//
// [EN] Downloads the release artifact and verifies its SHA256 checksum.
func DownloadAndVerify(ctx context.Context, url, expectedSHA256, dest string, timeout time.Duration) (string, error) {
	if strings.TrimSpace(url) == "" {
		return "", fmt.Errorf("下载地址不能为空")
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "go-stress-updater")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return "", fmt.Errorf("创建下载目录失败: %w", err)
	}
	temp := dest + ".tmp"
	file, err := os.OpenFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(file, hasher), resp.Body); err != nil {
		file.Close()
		_ = os.Remove(temp)
		return "", fmt.Errorf("写入下载文件失败: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(temp)
		return "", fmt.Errorf("关闭下载文件失败: %w", err)
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if expected != "" && actual != expected {
		_ = os.Remove(temp)
		return "", fmt.Errorf("SHA256 校验失败：期望 %s，实际 %s", expected, actual)
	}
	if err := os.Rename(temp, dest); err != nil {
		_ = os.Remove(temp)
		return "", fmt.Errorf("保存下载文件失败: %w", err)
	}
	return actual, nil
}

// ApplyBinary 原子换装二进制：先备份当前文件，替换失败时回滚
//
// [EN] Atomically replaces the target binary with a backup and rollback on failure.
func ApplyBinary(newPath, targetPath string) (string, error) {
	if strings.TrimSpace(newPath) == "" || strings.TrimSpace(targetPath) == "" {
		return "", fmt.Errorf("新文件与目标路径不能为空")
	}
	info, err := os.Stat(newPath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", fmt.Errorf("新二进制无效: %s", newPath)
	}
	backup := targetPath + ".bak"
	// 备份旧二进制：读取后写入，避免跨文件系统 rename 失败
	if old, err := os.ReadFile(targetPath); err == nil {
		if err := os.WriteFile(backup, old, 0o700); err != nil {
			return "", fmt.Errorf("备份旧版本失败: %w", err)
		}
	}
	// 先把新文件放到目标同目录，再原子 rename
	staged := targetPath + ".new"
	if err := copyFile(newPath, staged, 0o700); err != nil {
		return "", fmt.Errorf("暂存新版本失败: %w", err)
	}
	if err := os.Rename(staged, targetPath); err != nil {
		_ = os.Remove(staged)
		// 替换失败：用备份回滚
		if data, readErr := os.ReadFile(backup); readErr == nil {
			_ = os.WriteFile(targetPath, data, 0o700)
		}
		return "", fmt.Errorf("替换二进制失败: %w", err)
	}
	return backup, nil
}

// copyFile 复制文件并设置权限
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// Rollback 用备份文件回滚目标二进制
func Rollback(targetPath string) error {
	backup := targetPath + ".bak"
	data, err := os.ReadFile(backup)
	if err != nil {
		return fmt.Errorf("找不到备份文件: %w", err)
	}
	staged := targetPath + ".rollback"
	if err := os.WriteFile(staged, data, 0o700); err != nil {
		return fmt.Errorf("写入回滚文件失败: %w", err)
	}
	if err := os.Rename(staged, targetPath); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("回滚失败: %w", err)
	}
	return nil
}
