package common

import (
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// PhaseSumsToProto 分阶段累加量转线格式；没有采样时返回 nil，不占上报字节
func PhaseSumsToProto(s statistics.PhaseSums) *pb.HTTPPhaseSums {
	if s.Count == 0 {
		return nil
	}
	return &pb.HTTPPhaseSums{
		Count:     s.Count,
		NewConns:  s.NewConns,
		BlockedNs: s.Blocked,
		DnsNs:     s.DNS,
		ConnectNs: s.Connect,
		TlsNs:     s.TLS,
		SendNs:    s.Send,
		WaitNs:    s.Wait,
		ReceiveNs: s.Receive,
	}
}

// PhaseSumsFromProto 线格式转分阶段累加量，nil 视为零值
func PhaseSumsFromProto(p *pb.HTTPPhaseSums) statistics.PhaseSums {
	if p == nil {
		return statistics.PhaseSums{}
	}
	return statistics.PhaseSums{
		Count:    p.Count,
		NewConns: p.NewConns,
		Blocked:  p.BlockedNs,
		DNS:      p.DnsNs,
		Connect:  p.ConnectNs,
		TLS:      p.TlsNs,
		Send:     p.SendNs,
		Wait:     p.WaitNs,
		Receive:  p.ReceiveNs,
	}
}

// mergePhaseSums 把 src 累加进 dst
func mergePhaseSums(dst **pb.HTTPPhaseSums, src *pb.HTTPPhaseSums) {
	if src == nil {
		return
	}
	sum := PhaseSumsFromProto(*dst)
	sum.Add(PhaseSumsFromProto(src))
	*dst = PhaseSumsToProto(sum)
}

// PacingSumsToProto 发压记账转线格式；没有放行记录时返回 nil
func PacingSumsToProto(s statistics.PacingSums) *pb.PacingSums {
	if s.Issued == 0 && s.Dropped == 0 {
		return nil
	}
	return &pb.PacingSums{Issued: s.Issued, Late: s.Late, Dropped: s.Dropped, LagSumNs: s.LagSumNs, LagMaxNs: s.LagMaxNs, Scaled: s.Scaled,
		WarmIssued: s.WarmIssued, WarmLate: s.WarmLate, WarmDropped: s.WarmDropped}
}

// PacingSumsFromProto 线格式转发压记账，nil 视为零值
func PacingSumsFromProto(p *pb.PacingSums) statistics.PacingSums {
	if p == nil {
		return statistics.PacingSums{}
	}
	return statistics.PacingSums{Issued: p.Issued, Late: p.Late, Dropped: p.Dropped, LagSumNs: p.LagSumNs, LagMaxNs: p.LagMaxNs, Scaled: p.Scaled,
		WarmIssued: p.WarmIssued, WarmLate: p.WarmLate, WarmDropped: p.WarmDropped}
}

// mergePacingSums 把 src 累加进 dst
func mergePacingSums(dst **pb.PacingSums, src *pb.PacingSums) {
	if src == nil {
		return
	}
	sum := PacingSumsFromProto(*dst)
	sum.Add(PacingSumsFromProto(src))
	*dst = PacingSumsToProto(sum)
}

// GeneratorSumsToProto 压测机资源采样转线格式，没有采样时返回 nil
func GeneratorSumsToProto(s statistics.GeneratorSums) *pb.GeneratorSums {
	if s.Samples == 0 {
		return nil
	}
	return &pb.GeneratorSums{Samples: s.Samples, Hot: s.Hot, CpuSum: s.CPUSum, CpuMax: s.CPUMax, MemMax: s.MemMax}
}

// GeneratorSumsFromProto 线格式转压测机资源采样，nil 视为零值
func GeneratorSumsFromProto(p *pb.GeneratorSums) statistics.GeneratorSums {
	if p == nil {
		return statistics.GeneratorSums{}
	}
	return statistics.GeneratorSums{Samples: p.Samples, Hot: p.Hot, CPUSum: p.CpuSum, CPUMax: p.CpuMax, MemMax: p.MemMax}
}

// mergeGeneratorSums 把 src 累加进 dst
func mergeGeneratorSums(dst **pb.GeneratorSums, src *pb.GeneratorSums) {
	if src == nil {
		return
	}
	sum := GeneratorSumsFromProto(*dst)
	sum.Add(GeneratorSumsFromProto(src))
	*dst = GeneratorSumsToProto(sum)
}
