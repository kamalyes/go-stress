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
	p := &pb.PacingSums{Issued: s.Issued, Late: s.Late, Dropped: s.Dropped, LagSumNs: s.LagSumNs, LagMaxNs: s.LagMaxNs, Scaled: s.Scaled,
		WarmIssued: s.WarmIssued, WarmLate: s.WarmLate, WarmDropped: s.WarmDropped}
	if idx, counts := encodeSparseHistogram(s.Hist); len(idx) > 0 {
		p.Intended = &pb.SparseLatencyHistogram{Indices: idx, Counts: counts}
	}
	return p
}

// PacingSumsFromProto 线格式转发压记账，nil 视为零值
func PacingSumsFromProto(p *pb.PacingSums) statistics.PacingSums {
	s := pacingCounters(p)
	s.Hist = decodeSparseHistogram(p.GetIntended())
	return s
}

// pacingCounters 只取计数部分，不展开直方图
func pacingCounters(p *pb.PacingSums) statistics.PacingSums {
	if p == nil {
		return statistics.PacingSums{}
	}
	return statistics.PacingSums{Issued: p.Issued, Late: p.Late, Dropped: p.Dropped, LagSumNs: p.LagSumNs, LagMaxNs: p.LagMaxNs, Scaled: p.Scaled,
		WarmIssued: p.WarmIssued, WarmLate: p.WarmLate, WarmDropped: p.WarmDropped}
}

// MergePacingSums 把 src 累加进 dst
//
// 直方图按稀疏形式直接合并：每个窗口都要并一次，展开成完整桶再压回去太费
func MergePacingSums(dst **pb.PacingSums, src *pb.PacingSums) {
	if src == nil {
		return
	}
	hist := MergeSparseHistogram((*dst).GetIntended(), src.Intended)
	sum := pacingCounters(*dst)
	sum.Add(pacingCounters(src))
	*dst = PacingSumsToProto(sum)
	if *dst != nil {
		(*dst).Intended = hist
	}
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

// RendezvousSumsToProto 集合点记账转线格式
func RendezvousSumsToProto(list []statistics.RendezvousSums) []*pb.RendezvousSums {
	if len(list) == 0 {
		return nil
	}
	out := make([]*pb.RendezvousSums, 0, len(list))
	for _, s := range list {
		out = append(out, &pb.RendezvousSums{Api: s.API, Batches: s.Batches, Full: s.Full, TimedOut: s.TimedOut,
			Arrivals: s.Arrivals, GatherNs: s.GatherNs, GatherMaxNs: s.GatherMax})
	}
	return out
}

// RendezvousSumsFromProto 线格式转集合点记账
func RendezvousSumsFromProto(list []*pb.RendezvousSums) []statistics.RendezvousSums {
	if len(list) == 0 {
		return nil
	}
	out := make([]statistics.RendezvousSums, 0, len(list))
	for _, p := range list {
		out = append(out, statistics.RendezvousSums{API: p.Api, Batches: p.Batches, Full: p.Full, TimedOut: p.TimedOut,
			Arrivals: p.Arrivals, GatherNs: p.GatherNs, GatherMax: p.GatherMaxNs})
	}
	return out
}

// CacheSumsToProto HTTP 缓存记账转线格式
func CacheSumsToProto(list []statistics.CacheSums) []*pb.CacheSums {
	if len(list) == 0 {
		return nil
	}
	out := make([]*pb.CacheSums, 0, len(list))
	for _, s := range list {
		out = append(out, &pb.CacheSums{Api: s.API, Hits: s.Hits, Conditional: s.Conditional, NotModified: s.NotModified})
	}
	return out
}

// CacheSumsFromProto 线格式转 HTTP 缓存记账
func CacheSumsFromProto(list []*pb.CacheSums) []statistics.CacheSums {
	if len(list) == 0 {
		return nil
	}
	out := make([]statistics.CacheSums, 0, len(list))
	for _, p := range list {
		out = append(out, statistics.CacheSums{API: p.Api, Hits: p.Hits, Conditional: p.Conditional, NotModified: p.NotModified})
	}
	return out
}
