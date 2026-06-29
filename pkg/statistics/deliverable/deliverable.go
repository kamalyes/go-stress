/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\deliverable.go
 * @Description: 交付级报告导出：Markdown 与 docx（纯 Go 生成 OOXML，不引入外部运行时）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// 报告语言
//
// [EN] Supported report languages.
const (
	LangZhCN = "zh-CN"
	LangZhTW = "zh-TW"
	LangEn   = "en"
)

// 交付产物文件名
//
// [EN] Deliverable artifact names.
const (
	ArtifactMarkdown = "report.md"
	ArtifactDocx     = "report.docx"
	ArtifactPDF      = "report.pdf"
)

// Options 交付级报告参数
//
// [EN] Options for deliverable reports.
type Options struct {
	Language string // zh-CN / zh-TW / en
	Project  string // 项目名 | [EN] project name
	Issuer   string // 出具方 | [EN] issuer
	Operator string // 执行人 | [EN] operator
	Logo     string // 预留字段：Logo 文本说明 | [EN] reserved logo label
}

// Export 导出交付级报告到目录，返回 Markdown 与 docx 路径
//
// [EN] Exports deliverable reports into dir and returns the Markdown and docx paths.
func Export(report *statistics.Report, dir string, opts Options) (string, string, error) {
	if report == nil {
		return "", "", fmt.Errorf("报告为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("创建报告目录失败: %w", err)
	}
	mdPath := filepath.Join(dir, ArtifactMarkdown)
	if err := os.WriteFile(mdPath, []byte(BuildMarkdown(report, opts)), 0o644); err != nil {
		return "", "", fmt.Errorf("写入 Markdown 报告失败: %w", err)
	}
	docx, err := BuildDocx(report, opts)
	if err != nil {
		return "", "", err
	}
	docxPath := filepath.Join(dir, ArtifactDocx)
	if err := os.WriteFile(docxPath, docx, 0o644); err != nil {
		return "", "", fmt.Errorf("写入 docx 报告失败: %w", err)
	}
	pdf, err := BuildPDF(report, opts)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ArtifactPDF), pdf, 0o644); err != nil {
		return "", "", fmt.Errorf("写入 PDF 报告失败: %w", err)
	}
	return mdPath, docxPath, nil
}

// ============ 交付报告公共章节数据 ============

// ============ docx（OOXML）生成 ============

// ============ PDF 生成（纯 Go，无 CGO / 第三方库） ============
