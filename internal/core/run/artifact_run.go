/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\internal\core\run\artifact_run.go
 * @Description: 未配置数据库时，运行记录从报告产物目录重建
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"encoding/json"
	"os"
	"path/filepath"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// artifactRunRepo 以报告产物为准的运行记录：每次运行结束都会写 manifest.json 与 report.json，
// 启动时据此重建记录，重启后运行列表与跨运行趋势都还在，也不必另存一份记录文件
//
// 只有生成过报告的运行才有产物；运行中的记录本来就只在内存里，结束后随报告一起落盘
type artifactRunRepo struct {
	baseDir string
}

func (r *artifactRunRepo) location() string { return r.baseDir }

// save 产物由 Finalize 写出，这里无需再写
func (r *artifactRunRepo) save(*proto.RunRecord) error { return nil }

// remove 过期目录由 Cleanup 删除，这里无需再删
func (r *artifactRunRepo) remove([]string) error { return nil }

// load 扫描产物目录，按清单与报告重建每次运行的记录；读不了的目录跳过
func (r *artifactRunRepo) load() ([]*proto.RunRecord, error) {
	entries, err := os.ReadDir(r.baseDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]*proto.RunRecord, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if rec := r.recordOf(e.Name()); rec != nil {
			out = append(out, rec)
		}
	}
	return out, nil
}

// recordOf 由一个产物目录重建记录；没有清单时返回 nil
func (r *artifactRunRepo) recordOf(name string) *proto.RunRecord {
	dir := filepath.Join(r.baseDir, name)
	data, err := os.ReadFile(filepath.Join(dir, statistics.ArtifactManif))
	if err != nil {
		return nil
	}
	var m RunManifest
	if json.Unmarshal(data, &m) != nil || m.RunID == "" {
		return nil
	}
	rec := &proto.RunRecord{
		TaskId:      m.RunID,
		State:       m.State,
		Protocol:    m.Protocol,
		Target:      m.Target,
		Concurrency: int32(m.Concurrency),
		SpecHash:    m.SpecHash,
		CaseId:      m.CaseID,
		CaseName:    m.CaseName,
		CreatedAt:   tsOf(m.StartedAt),
		StartedAt:   tsOf(m.StartedAt),
		CompletedAt: tsOf(m.CompletedAt),
		GeneratedAt: tsOf(m.GeneratedAt),
		ArtifactDir: dir,
		ReportUrl:   "/runs/" + m.RunID + "/" + statistics.ArtifactHTML,
		Slaves:      m.Slaves,
	}
	if report, err := statistics.LoadReportFile(filepath.Join(dir, statistics.ArtifactJSON)); err == nil {
		rec.Summary = summarize(report)
	}
	return rec
}
