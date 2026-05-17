/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\pkg\pbmo\pbmo_test.go
 * @Description: 同名字段配对、时间换算、排除标签与批量转换测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package pbmo_test

import (
	"testing"
	"time"

	stresspb "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	"github.com/kamalyes/go-stress/pkg/pbmo"
)

// slaveModel 模拟 model 层：内嵌审计字段、字段名与 proto 的 snake_case 不同写法
type slaveModel struct {
	ID            string
	Hostname      string
	GRPCPort      int32
	Memory        int64
	LastHeartbeat time.Time
	RegisteredAt  *time.Time
	RunningTasks  []string
	Labels        map[string]string
	State         stresspb.AgentState
	Version       string `pbmo:"-"`
	LocalOnly     string
}

// slaveListModel 含嵌套切片，验证批量与嵌套转换
type slaveListModel struct {
	Slaves []*slaveModel
}

func TestToPBAndFromPB(t *testing.T) {
	pbmo.Register[slaveModel, stresspb.SlaveInfo]()

	beat := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	reg := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	m := &slaveModel{
		ID:            "s-1",
		Hostname:      "node-1",
		GRPCPort:      19090,
		Memory:        8 << 30,
		LastHeartbeat: beat,
		RegisteredAt:  &reg,
		RunningTasks:  []string{"t-1", "t-2"},
		Labels:        map[string]string{"zone": "a"},
		State:         stresspb.AgentState_AGENT_STATE_IDLE,
		Version:       "不该出口",
		LocalOnly:     "仅本地",
	}

	out, err := pbmo.ToPB[slaveModel, stresspb.SlaveInfo](m)
	if err != nil {
		t.Fatalf("ToPB 失败: %v", err)
	}
	if out.GetId() != "s-1" || out.GetHostname() != "node-1" {
		t.Fatalf("基本字段转换错误: %+v", out)
	}
	if out.GetGrpcPort() != 19090 || out.GetMemory() != 8<<30 {
		t.Fatalf("数值字段转换错误: port=%d mem=%d", out.GetGrpcPort(), out.GetMemory())
	}
	if out.GetLastHeartbeat().AsTime() != beat || out.GetRegisteredAt().AsTime() != reg {
		t.Fatalf("时间字段转换错误: %v / %v", out.GetLastHeartbeat(), out.GetRegisteredAt())
	}
	if len(out.GetRunningTasks()) != 2 || out.GetLabels()["zone"] != "a" {
		t.Fatalf("切片/映射转换错误: %+v", out)
	}
	if out.GetState() != stresspb.AgentState_AGENT_STATE_IDLE {
		t.Fatalf("枚举转换错误: %v", out.GetState())
	}
	if out.GetVersion() != "" {
		t.Fatalf("pbmo:\"-\" 字段不应出口: %q", out.GetVersion())
	}

	back, err := pbmo.FromPB[stresspb.SlaveInfo, slaveModel](out)
	if err != nil {
		t.Fatalf("FromPB 失败: %v", err)
	}
	if back.ID != "s-1" || back.GRPCPort != 19090 || back.Memory != 8<<30 {
		t.Fatalf("反向转换错误: %+v", back)
	}
	if !back.LastHeartbeat.Equal(beat) {
		t.Fatalf("反向时间转换错误: %v", back.LastHeartbeat)
	}
	if back.RegisteredAt == nil || !back.RegisteredAt.Equal(reg) {
		t.Fatalf("反向可空时间转换错误: %v", back.RegisteredAt)
	}
	if back.State != stresspb.AgentState_AGENT_STATE_IDLE {
		t.Fatalf("反向枚举错误: %v", back.State)
	}
	if back.Version != "" || back.LocalOnly != "" {
		t.Fatalf("模型本地字段不应被回填: %+v", back)
	}
}

// TestNumericWidthConversion int 字段配 proto 的 int32：范围内正常转换，越界报错而不是静默截断
func TestNumericWidthConversion(t *testing.T) {
	type intModel struct {
		Seq    int
		Status int
	}
	out, err := pbmo.ToPB[intModel, consolepb.RecordEntry](&intModel{Seq: 7, Status: 201})
	if err != nil {
		t.Fatalf("int → int32 转换失败: %v", err)
	}
	if out.GetSeq() != 7 || out.GetStatus() != 201 {
		t.Fatalf("数值不匹配: seq=%d status=%d", out.GetSeq(), out.GetStatus())
	}

	type overflowModel struct {
		Seq int64
	}
	if _, err := pbmo.ToPB[overflowModel, consolepb.RecordEntry](&overflowModel{Seq: 1 << 40}); err == nil {
		t.Fatal("越界数值应报错而不是静默截断")
	}
}

func TestZeroTimeBecomesNil(t *testing.T) {
	m := &slaveModel{ID: "s-2"} // LastHeartbeat 零值，RegisteredAt 为 nil
	out, err := pbmo.ToPB[slaveModel, stresspb.SlaveInfo](m)
	if err != nil {
		t.Fatalf("ToPB 失败: %v", err)
	}
	if out.GetLastHeartbeat() != nil || out.GetRegisteredAt() != nil {
		t.Fatalf("零值时间应输出缺省: %v %v", out.GetLastHeartbeat(), out.GetRegisteredAt())
	}

	back, err := pbmo.FromPB[stresspb.SlaveInfo, slaveModel](out)
	if err != nil {
		t.Fatalf("FromPB 失败: %v", err)
	}
	if !back.LastHeartbeat.IsZero() || back.RegisteredAt != nil {
		t.Fatalf("缺省时间应还原为零值: %+v", back)
	}
}

func TestNilAndBatch(t *testing.T) {
	if out, err := pbmo.ToPB[slaveModel, stresspb.SlaveInfo](nil); err != nil || out != nil {
		t.Fatalf("nil 模型应返回 nil: out=%v err=%v", out, err)
	}
	if out, err := pbmo.FromPB[stresspb.SlaveInfo, slaveModel](nil); err != nil || out != nil {
		t.Fatalf("nil 消息应返回 nil: out=%v err=%v", out, err)
	}

	pbmo.Register[slaveModel, stresspb.SlaveInfo]()
	outs, err := pbmo.ToPBs[slaveModel, stresspb.SlaveInfo]([]*slaveModel{{ID: "a"}, nil, {ID: "c"}})
	if err != nil {
		t.Fatalf("ToPBs 失败: %v", err)
	}
	if len(outs) != 3 || outs[0].GetId() != "a" || outs[1] != nil || outs[2].GetId() != "c" {
		t.Fatalf("批量结果错误: %+v", outs)
	}
}

func TestNestedAndRepeated(t *testing.T) {
	list, err := pbmo.ToPB[slaveListModel, controlpb.ListSlavesResponse](&slaveListModel{
		Slaves: []*slaveModel{{ID: "a", Hostname: "ha"}, {ID: "b", Hostname: "hb"}},
	})
	if err != nil {
		t.Fatalf("嵌套 ToPB 失败: %v", err)
	}
	if len(list.GetSlaves()) != 2 || list.GetSlaves()[1].GetHostname() != "hb" {
		t.Fatalf("嵌套切片转换错误: %+v", list.GetSlaves())
	}
}

func TestRegisterRejectsNonProto(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("非 proto 类型注册应 panic")
		}
	}()
	pbmo.Register[slaveModel, slaveModel]()
}

func TestTimeHelpers(t *testing.T) {
	if pbmo.TimeToProtoTimestamp(time.Time{}) != nil {
		t.Fatal("零值时间应转 nil")
	}
	if pbmo.TimePointerToProtoTimestamp(nil) != nil {
		t.Fatal("nil 时间指针应转 nil")
	}
	if !pbmo.ProtoTimestampToTime(nil).IsZero() {
		t.Fatal("nil Timestamp 应还原零值")
	}
	if pbmo.ProtoTimestampToTimePointer(nil) != nil {
		t.Fatal("nil Timestamp 应还原 nil 指针")
	}
	if !pbmo.ProtoTimestampIsZero(nil) {
		t.Fatal("nil Timestamp 应视为零值")
	}

	now := time.Now().Truncate(time.Second)
	ts := pbmo.TimeToProtoTimestamp(now)
	if ts == nil || !ts.AsTime().Equal(now) {
		t.Fatalf("时间往返错误: %v", ts)
	}
	if back := pbmo.ProtoTimestampToTime(ts); !back.Equal(now) {
		t.Fatalf("时间还原错误: %v", back)
	}
	if ptr := pbmo.ProtoTimestampToTimePointer(ts); ptr == nil || !ptr.Equal(now) {
		t.Fatalf("可空时间还原错误: %v", ptr)
	}
}
