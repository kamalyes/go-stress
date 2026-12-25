package statistics

import (
	"math"
	"sync"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

// 压测机过载判定参数
const (
	generatorHotCPU       = 85.0 // CPU 高于这个百分比的秒数算「过热」
	generatorHotMinRate   = 20.0 // 过热秒数占比达到这个百分比才判过载：偶发尖峰不算
	generatorHotMinCount  = 3    // 且至少有这么多个过热秒
	generatorMemOverload  = 92.0 // 内存峰值高于这个百分比直接判过载：再往上就开始换页
	generatorMinSamples   = 3    // 采样太少（压测只跑了一两秒）不下结论
	generatorPercentScale = 100  // 百分比存成整数时的放大倍数，避免跨节点相加的浮点误差
)

// GeneratorSums 压测机（发压端）资源采样累加量，跨窗口、跨节点直接相加
//
// CPU 是整机使用率：压测进程之外的负载同样会抢占发压能力，看整机才知道压测机还有没有余量
type GeneratorSums struct {
	Samples uint64 // 采样次数（每秒一次，分布式为各节点之和）
	Hot     uint64 // CPU 高于 generatorHotCPU 的采样次数
	CPUSum  uint64 // CPU 百分比之和 × 100
	CPUMax  uint64 // CPU 百分比峰值 × 100
	MemMax  uint64 // 内存使用率峰值 × 100
}

// Record 记一次采样
func (g *GeneratorSums) Record(cpuPct, memPct float64) {
	g.Samples++
	if cpuPct >= generatorHotCPU {
		g.Hot++
	}
	c := uint64(math.Round(cpuPct * generatorPercentScale))
	g.CPUSum += c
	g.CPUMax = max(g.CPUMax, c)
	g.MemMax = max(g.MemMax, uint64(math.Round(memPct*generatorPercentScale)))
}

// Add 合并另一份累加量（峰值取较大者）
func (g *GeneratorSums) Add(o GeneratorSums) {
	g.Samples += o.Samples
	g.Hot += o.Hot
	g.CPUSum += o.CPUSum
	g.CPUMax = max(g.CPUMax, o.CPUMax)
	g.MemMax = max(g.MemMax, o.MemMax)
}

// GeneratorResult 报告里的压测机负载
type GeneratorResult struct {
	Samples    uint64  `json:"samples"`
	CPUAvg     float64 `json:"cpu_avg"`     // 平均 CPU（%）
	CPUMax     float64 `json:"cpu_max"`     // CPU 峰值（%）
	HotSamples uint64  `json:"hot_samples"` // CPU ≥ 85% 的采样次数
	HotRate    float64 `json:"hot_rate"`    // 过热采样占比（%）
	MemMax     float64 `json:"mem_max"`     // 内存峰值（%）
	Overloaded bool    `json:"overloaded"`  // 压测机自身成了瓶颈：延迟偏高、吞吐偏低
}

// Result 转成报告视图；采样太少时返回 nil
func (g GeneratorSums) Result() *GeneratorResult {
	if g.Samples < generatorMinSamples {
		return nil
	}
	r := &GeneratorResult{
		Samples:    g.Samples,
		CPUAvg:     roundPct(float64(g.CPUSum) / float64(g.Samples) / generatorPercentScale),
		CPUMax:     roundPct(float64(g.CPUMax) / generatorPercentScale),
		HotSamples: g.Hot,
		HotRate:    roundPct(float64(g.Hot) / float64(g.Samples) * 100),
		MemMax:     roundPct(float64(g.MemMax) / generatorPercentScale),
	}
	r.Overloaded = (g.Hot >= generatorHotMinCount && r.HotRate >= generatorHotMinRate) || r.MemMax >= generatorMemOverload
	return r
}

// HostSampler 整机 CPU 与内存采样器
//
// CPU 取「距上次采样」的使用率，所以每个使用方各自持有一个，互不干扰；首次采样只建立基线
type HostSampler struct {
	mu     sync.Mutex
	primed bool
	last   []cpu.TimesStat
}

// Sample 返回距上次采样的整机 CPU 使用率与当前内存使用率；首次调用或读取失败时 ok=false
func (h *HostSampler) Sample() (cpuPct, memPct float64, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return 0, 0, false
	}
	prev := h.last
	h.last = times
	if !h.primed {
		h.primed = true
		return 0, 0, false
	}
	busy, total := cpuDelta(prev[0], times[0])
	if total <= 0 {
		return 0, 0, false
	}
	vm, err := mem.VirtualMemory()
	if err != nil {
		return 0, 0, false
	}
	return math.Min(100, busy/total*100), vm.UsedPercent, true
}

// cpuDelta 两次累计 CPU 时间之间的忙碌时长与总时长
func cpuDelta(a, b cpu.TimesStat) (busy, total float64) {
	idle := func(t cpu.TimesStat) float64 { return t.Idle + t.Iowait }
	all := func(t cpu.TimesStat) float64 {
		return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
	}
	total = all(b) - all(a)
	busy = total - (idle(b) - idle(a))
	return busy, total
}
