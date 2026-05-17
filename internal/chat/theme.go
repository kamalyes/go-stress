/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\chat\theme.go
 * @Description: 终端配色与动效素材——Claude Code 式珊瑚橙 + 渐变标题 + 呼吸动效
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant"
)

// ANSI 片段
//
// 主色取 Claude Code 的珊瑚橙 #D97757：整套界面只用一个强调色，
// 其余信息靠灰度与粗细区分，才不会在终端里花成一片
const (
	ansiReset = "\x1b[0m"

	ansiTruecolorOrange = "\x1b[38;2;217;119;87m"  // #D97757
	ansiTruecolorGreen  = "\x1b[38;2;126;209;86m"  // #7ED956
	ansiTruecolorRed    = "\x1b[38;2;224;108;117m" // #E06C75
	ansi256Orange       = "\x1b[38;5;209m"
	ansi256Green        = "\x1b[38;5;114m"
	ansi256Red          = "\x1b[38;5;203m"

	// 浅灰正文：比 dim 亮一档，用于阶段词、工具名这类「次要但要看清楚」的信息
	ansiSoftTruecolor = "\x1b[38;2;214;218;226m"
	ansiSoft256       = "\x1b[38;5;252m"

	ansiDim    = "\x1b[2m"
	ansiBold   = "\x1b[1m"
	ansiItalic = "\x1b[3m"
)

// rgb 真彩色三元组，用于渐变逐字符插值
type rgb struct {
	r, g, b int
}

var (
	// titleStops 标题渐变：珊瑚橙 → 暖杏 → 粉 → 淡紫
	titleStops = []rgb{{217, 119, 87}, {242, 162, 138}, {227, 143, 182}, {167, 139, 250}}
	// ruleStops 分隔线渐变，比标题收一点，避免抢正文视线
	ruleStops = []rgb{{217, 119, 87}, {227, 143, 182}, {167, 139, 250}}
	// gradient256 256 色终端下与上面两套渐变对应的近似台阶
	gradient256 = []string{ansi256Orange, "\x1b[38;5;216m", "\x1b[38;5;182m", "\x1b[38;5;141m"}
)

// stage 等待动效的一个阶段：图标 + 文案
//
// 图标跟着文案一起换，比单个字形一直转更有「阶段感」；
// 呼吸动效放大图标，扫光沿文案滑动，两者叠加就不需要旋转字形了
type stage struct {
	icon  string
	label string
}

// thinkingStages 等待模型时的阶段词
//
// 混了工程感（对表中/调参中）、趣味（挠头中/拿小本本记下）和中英混排，
// 25 个词在 1.5s 一轮下约 37 秒不重样；第一个必须是「思考中」，
// stageAt 靠它识别「这是模型等待」而不是工具执行
var thinkingStages = []stage{
	{"✻", "思考中"}, {"✢", "斟酌中"}, {"✳", "规划中"}, {"✶", "推敲中"},
	{"✽", "构思中"}, {"◈", "梳理中"}, {"◇", "权衡中"}, {"◎", "演算中"},
	{"◍", "检索中"}, {"⊞", "编排中"}, {"✦", "打磨中"}, {"◆", "校验中"},
	{"≡", "对表中"}, {"◐", "复核中"}, {"∑", "试算中"}, {"✧", "调参中"},
	{"⊕", "比对中"}, {"⊗", "归纳中"}, {"✻", "Thinking…"}, {"✳", "Planning…"},
	{"◇", "Refining…"}, {"◔", "挠头中"}, {"▤", "翻资料中"}, {"▦", "画图纸中"},
	{"✎", "拿小本本记下"},
}

// executingStages 工具执行期的阶段：本地跑压测可能要几十秒，同样需要变化
var executingStages = []stage{
	{"⚙", "执行中"}, {"◉", "采集数据中"}, {"∑", "计算指标中"},
	{"◈", "整理结果中"}, {"▤", "回捞日志中"}, {"≡", "聚合分位中"},
}

// labelRotateInterval 阶段词轮换间隔
const labelRotateInterval = 1500 * time.Millisecond

// spinnerInterval 动效帧间隔（约 11fps，终端里足够顺滑且不吃 CPU）
const spinnerInterval = 90 * time.Millisecond

// theme 终端配色方案；enabled=false 时所有方法都是原样返回
type theme struct {
	enabled bool
	// truecolor 终端支持 24 位色时才能做渐变与呼吸，否则退到 256 色近似
	truecolor bool
	orange    string
	green     string
	red       string
	softColor string
}

// newTheme 按输出能力与终端色深构造配色
func newTheme(color bool) theme {
	if !color {
		return theme{}
	}
	// truecolor 才能精确还原珊瑚橙；其余情况退到 256 色里最接近的一档，
	// 而不是直接掉回 16 色（那里没有合适的橙）
	truecolor := strings.Contains(strings.ToLower(os.Getenv("COLORTERM")), "truecolor") ||
		strings.Contains(strings.ToLower(os.Getenv("COLORTERM")), "24bit")
	if truecolor {
		return theme{
			enabled:   true,
			truecolor: true,
			orange:    ansiTruecolorOrange,
			green:     ansiTruecolorGreen,
			red:       ansiTruecolorRed,
			softColor: ansiSoftTruecolor,
		}
	}
	return theme{enabled: true, orange: ansi256Orange, green: ansi256Green, red: ansi256Red, softColor: ansiSoft256}
}

func (t theme) paint(code, text string) string {
	if !t.enabled || text == "" || code == "" {
		return text
	}
	return code + text + ansiReset
}

// accent 强调色（珊瑚橙）：标题、提示符、工具行
func (t theme) accent(text string) string { return t.paint(t.orange, text) }

// accentBold 加粗强调：提示符与工具行这类要「跳出来」的元素
func (t theme) accentBold(text string) string { return t.paint(t.orange+ansiBold, text) }

// badge 反色徽章：强调色背景 + 深色文字，oh-my-posh 式的分段标识
func (t theme) badge(text string) string {
	if !t.enabled || text == "" {
		return text
	}
	if t.truecolor {
		return "\x1b[48;2;217;119;87m\x1b[38;2;26;20;18m" + ansiBold + text + ansiReset
	}
	return "\x1b[48;5;209m\x1b[38;5;235m" + ansiBold + text + ansiReset
}

// dim 次要信息
func (t theme) dim(text string) string { return t.paint(ansiDim, text) }

// soft 浅灰正文：看得清但不抢强调色的位置
func (t theme) soft(text string) string { return t.paint(t.softColor, text) }

// strong 强调字重
func (t theme) strong(text string) string { return t.paint(ansiBold, text) }

// ok 成功
func (t theme) ok(text string) string { return t.paint(t.green, text) }

// fail 失败
func (t theme) fail(text string) string { return t.paint(t.red, text) }

// italic 推理片段
func (t theme) italic(text string) string { return t.paint(ansiItalic, text) }

// rule 分隔线：逐字符渐变，是整块界面「炫」感的主要来源
func (t theme) rule(width int) string {
	return t.gradient(strings.Repeat("─", width), ruleStops)
}

// gradient 把文本按 rune 逐字上色，在 stops 之间线性插值
//
// truecolor 下逐字符发 24 位色，视觉上是一条平滑的光带；
// 256 色下退成几档近似色，仍然比单色有层次空格不上色，
// 避免为了不可见的字符白写一串转义
func (t theme) gradient(text string, stops []rgb) string {
	return t.gradientFrom(text, stops, 0, 1)
}

// gradientFrom 只取 stops 中 [from, to] 这一段做渐变
//
// 多行字标逐行传入各自的区间，拼起来就是一条贯穿整体的对角光带，
// 比每行都从头渐变更像精心设计过的启动头
func (t theme) gradientFrom(text string, stops []rgb, from, to float64) string {
	if !t.enabled || text == "" || len(stops) == 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) < 2 {
		return t.accent(text)
	}

	var builder strings.Builder
	for index, char := range runes {
		if char == ' ' {
			builder.WriteRune(char)
			continue
		}
		position := from + (to-from)*float64(index)/float64(len(runes)-1)
		if t.truecolor {
			color := stopAt(stops, position)
			fmt.Fprintf(&builder, "%s\x1b[38;2;%d;%d;%dm%c", ansiBold, color.r, color.g, color.b, char)
			continue
		}
		slot := int(position * float64(len(gradient256)-1))
		if slot >= len(gradient256) {
			slot = len(gradient256) - 1
		}
		fmt.Fprintf(&builder, "%s%c", gradient256[slot], char)
	}
	builder.WriteString(ansiReset)
	return builder.String()
}

// stopAt 在渐变色标之间取 position（0~1）处的插值颜色
func stopAt(stops []rgb, position float64) rgb {
	if position <= 0 {
		return stops[0]
	}
	if position >= 1 {
		return stops[len(stops)-1]
	}
	scaled := position * float64(len(stops)-1)
	index := int(scaled)
	fraction := scaled - float64(index)
	from, to := stops[index], stops[index+1]
	return rgb{
		r: int(math.Round(float64(from.r) + float64(to.r-from.r)*fraction)),
		g: int(math.Round(float64(from.g) + float64(to.g-from.g)*fraction)),
		b: int(math.Round(float64(from.b) + float64(to.b-from.b)*fraction)),
	}
}

// pulse 让字形呼吸：亮度在 65%~100% 间缓慢起伏，转起来才像在「活着」
func (t theme) pulse(text string, frame int) string {
	if !t.enabled || text == "" {
		return text
	}
	if !t.truecolor {
		// 256 色没有可靠的亮度通道，用粗细交替制造同样的节奏
		if frame%2 == 0 {
			return t.paint(ansiBold+ansi256Orange, text)
		}
		return t.paint(ansi256Orange, text)
	}
	phase := (math.Sin(float64(frame)*0.4) + 1) / 2
	factor := 0.65 + 0.35*phase
	color := rgb{
		r: int(math.Round(217 * factor)),
		g: int(math.Round(119 * factor)),
		b: int(math.Round(87 * factor)),
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s%s", color.r, color.g, color.b, text, ansiReset)
}

// stageAt 取等待期的当前阶段：每 labelRotateInterval 轮换一次
//
// 模型等待与工具执行各有一套阶段；其它固定文案（如「加载中」）原样返回
func stageAt(base string, elapsed time.Duration) stage {
	var stages []stage
	switch base {
	case thinkingStages[0].label:
		stages = thinkingStages
	case executingStages[0].label:
		stages = executingStages
	default:
		return stage{icon: "✻", label: base}
	}
	index := int(elapsed / labelRotateInterval)
	return stages[index%len(stages)]
}

// waitDots 省略号逐帧增长（. → .. → ... → 空），让静止的文案持续有变化
func waitDots(frame int) string {
	return strings.Repeat(".", (frame/3)%4)
}

// shimmer 在文案上扫过一道高光，类似 Claude Code 的流光
//
// 高光位置随帧右移、按文案长度循环；truecolor 下逐字插值出亮度差，
// 256 色没有可靠的亮度通道，退化成整词的明暗交替
func (t theme) shimmer(text string, frame int) string {
	if !t.enabled || text == "" {
		return text
	}
	runes := []rune(text)
	if !t.truecolor {
		if (frame/4)%2 == 0 {
			return t.soft(text)
		}
		return t.paint(ansiBold+ansiSoft256, text)
	}

	highlight := float64(frame%28)/28*float64(len(runes)+8) - 4
	var builder strings.Builder
	for index, char := range runes {
		distance := math.Abs(float64(index) - highlight)
		intensity := 1 - distance/2.5
		if intensity < 0 {
			intensity = 0
		}
		color := blendRGB(rgb{214, 218, 226}, rgb{255, 232, 214}, intensity*0.9)
		fmt.Fprintf(&builder, "\x1b[38;2;%d;%d;%dm%c", color.r, color.g, color.b, char)
	}
	builder.WriteString(ansiReset)
	return builder.String()
}

// blendRGB 按比例在两色之间插值
func blendRGB(from, to rgb, ratio float64) rgb {
	return rgb{
		r: int(math.Round(float64(from.r) + float64(to.r-from.r)*ratio)),
		g: int(math.Round(float64(from.g) + float64(to.g-from.g)*ratio)),
		b: int(math.Round(float64(from.b) + float64(to.b-from.b)*ratio)),
	}
}

// progressBar 等待超过 3 秒才出现的进度点
//
// 短请求不打扰；长等待时三格刻度能让人看到「还在走」，而不是只靠秒数
func progressBar(elapsed time.Duration) string {
	seconds := int(elapsed / time.Second)
	if seconds < 3 {
		return ""
	}
	filled := (seconds / 3) % 4
	if filled == 0 {
		filled = 1
	}
	return strings.Repeat("▰", filled) + strings.Repeat("▱", 3-filled)
}

// waveFrames 心跳波形的字形表
var waveFrames = []string{"▁", "▂", "▃", "▄", "▅", "▄", "▃", "▂"}

// waveform 取波形表里随帧滑动的一小段
func waveform(frame int) string {
	var builder strings.Builder
	for offset := 0; offset < 4; offset++ {
		builder.WriteString(waveFrames[(frame+offset)%len(waveFrames)])
	}
	return builder.String()
}

// spinnerLine 渲染一行等待动效（不含行首缩进与回车清行）
//
// 形如：✻ 斟酌中… (2s · ▰▱▱ · esc 中断) ▁▂▃▄
func spinnerLine(t theme, phase stage, frame int, elapsed time.Duration, hint string) string {
	meta := t.accent(fmt.Sprintf("%ds", int(elapsed.Seconds())))
	if progress := progressBar(elapsed); progress != "" {
		meta += t.dim(" · ") + t.accent(progress)
	}
	if hint != "" {
		meta += t.dim(" · " + hint)
	}
	return fmt.Sprintf("%s %s %s%s %s%s%s %s",
		t.accent(petFace(phase, frame)),
		t.pulse(phase.icon, frame),
		t.shimmer(phase.label, frame),
		t.dim(waitDots(frame)),
		t.dim("("),
		meta,
		t.dim(")"),
		t.dim(waveform(frame)))
}

// petFace 终端小宠物的脸：等待模型时笑，执行工具时撸袖子，偶尔眨一下眼
//
// 与 Web 端共用同一套情绪设定，但终端只保留一行字符，不占额外空间
func petFace(phase stage, frame int) string {
	if frame%26 >= 24 {
		return "(-‿-)"
	}
	if phase.label == thinkingStages[0].label {
		return "(◕‿◕)"
	}
	return "(•̀ᴗ•́)و"
}

// petAngryLine 工具失败时的终端台词：与 Web 共用服务端的台词库
func petAngryLine(tool string) string {
	if tool == "" {
		tool = "工具"
	}
	return assistant.DefaultPetLines().Angry(tool)
}
