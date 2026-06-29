/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_case_snapshot.go
 * @Description: 用例库快照模型到协议消息的转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/pkg/snapshot"
)

// CaseSnapshotToPB 快照转协议
func CaseSnapshotToPB(m *snapshot.Manifest) *consolepb.CaseSnapshot {
	if m == nil {
		return nil
	}
	out := &consolepb.CaseSnapshot{
		Id:        m.ID,
		Root:      m.Root,
		Note:      m.Note,
		CreatedAt: timeToPB(m.CreatedAt),
		Skipped:   nonNilStrings(m.Skipped),
	}
	for _, file := range m.Files {
		out.Files = append(out.Files, &consolepb.CaseSnapshotFile{
			Path:   file.Path,
			Size:   clampUint32(file.Size),
			Sha256: file.SHA256,
		})
	}
	return out
}

// ListCaseSnapshotsToPB 快照列表转协议响应
func ListCaseSnapshotsToPB(items []*snapshot.Manifest) *consolepb.ListCaseSnapshotsResponse {
	out := make([]*consolepb.CaseSnapshot, 0, len(items))
	for _, item := range items {
		out = append(out, CaseSnapshotToPB(item))
	}
	return &consolepb.ListCaseSnapshotsResponse{Snapshots: out, Total: int32(len(out))}
}

// DiffCaseSnapshotToPB 快照差异转协议响应
func DiffCaseSnapshotToPB(changes []snapshot.Change) *consolepb.DiffCaseSnapshotResponse {
	out := make([]*consolepb.CaseSnapshotChange, 0, len(changes))
	for _, change := range changes {
		out = append(out, &consolepb.CaseSnapshotChange{
			Path: change.Path,
			Type: change.Type,
			Diff: change.Diff,
		})
	}
	return &consolepb.DiffCaseSnapshotResponse{Changes: out, Total: int32(len(out))}
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string(nil), values...)
}
