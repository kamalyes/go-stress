/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 02:45:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 02:45:00
 * @FilePath: \go-stress\assistant\pet_persona.go
 * @Description: 小宠物页面人设：按路由前缀下发台词与特效，后台改 JSON 就能换人设
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// PetPersona 一个页面的人设：前端按 Path 前缀匹配，命中即用这套台词与特效
type PetPersona struct {
	// Path 路由前缀，如 /datasource；按顺序匹配，先命中先用
	Path string `json:"path"`
	// Key 稳定标识，前端用来做动画 key
	Key string `json:"key"`
	// Name 人设名，显示在宠物身边
	Name string `json:"name"`
	// Mood 默认情绪：idle / thinking / working / happy / sleep / error
	Mood string `json:"mood"`
	// Greet 刚进页面时说的一句
	Greet []string `json:"greet"`
	// Idle 闲着时的自言自语
	Idle []string `json:"idle"`
	// FX 特效种类：tokens / chart / gear / spark / pen
	FX string `json:"fx"`
	// Glyphs 飘在宠物身边的小字
	Glyphs []string `json:"glyphs"`
	// Lines 覆盖某个情绪下的台词；不填就沿用全局台词库
	Lines *PetLines `json:"lines,omitempty"`
}

// PersonaStorePath 人设文件路径；可用 GO_STRESS_PET_PERSONAS 覆盖
func PersonaStorePath() string {
	if custom := strings.TrimSpace(os.Getenv("GO_STRESS_PET_PERSONAS")); custom != "" {
		return custom
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "go-stress-pet-personas.json")
	}
	return filepath.Join(home, ".go-stress", "pet-personas.json")
}

// DefaultPetPersonas 内置人设：后台没放配置文件时用这套
func DefaultPetPersonas() []PetPersona {
	return []PetPersona{
		{
			Path:   "/datasource",
			Key:    "datasource",
			Name:   "数据矿工 · 阿查",
			Mood:   "thinking",
			Greet:  []string{"库我接好了，写 SQL 吧，慢查询我替你盯着", "表结构我捋过一遍了，放心查"},
			Idle:   []string{"这条要不要加个索引？", "我又数了一遍表，没漏", "写坏了也没事，我记着你的草稿"},
			FX:     "tokens",
			Glyphs: []string{"SELECT", "{}", ";", "⛏"},
			Lines: &PetLines{
				Happy:    []string{"查出来了，干净利落", "这一下走索引了"},
				Error:    []string{"SQL 报错了，我看看…", "别急，改一句再来"},
				Thinking: []string{"先把执行计划想清楚"},
			},
		},
		{
			Path:   "/dashboard",
			Key:    "dashboard",
			Name:   "盯盘监工 · 阿量",
			Mood:   "thinking",
			Greet:  []string{"大屏我盯着，曲线一抖我就喊", "每 2 秒刷一次，我眼睛都不眨"},
			Idle:   []string{"吞吐掉了一点，要不要看看？", "节点延迟稳住了，能收工"},
			FX:     "chart",
			Glyphs: []string{"QPS", "↑", "●", "99%"},
			Lines: &PetLines{
				Happy: []string{"曲线漂亮，继续保持"},
				Error: []string{"指标不对劲，我盯上了"},
			},
		},
		{
			Path:   "/nodes",
			Key:    "nodes",
			Name:   "机房夜巡 · 阿巡",
			Mood:   "idle",
			Greet:  []string{"节点我转一圈，谁发烧我记下来", "8 个 Slave，我逐个点名"},
			Idle:   []string{"CPU 有点烫，风扇声不小", "这台负载高，我盯着"},
			FX:     "gear",
			Glyphs: []string{"⚙", "♥", "▮", "℃"},
			Lines: &PetLines{
				Error: []string{"有节点不对劲，我去看看"},
				Happy: []string{"都活着，状态漂亮"},
			},
		},
		{
			Path:   "/hub",
			Key:    "hub",
			Name:   "值班队长 · 阿管",
			Mood:   "happy",
			Greet:  []string{"Hub 我坐镇：谁在跑、谁在等授权，一眼看清", "有审批我就喊你，别晾着人"},
			Idle:   []string{"有人在等授权，记得点一下", "今天 token 花得挺克制"},
			FX:     "spark",
			Glyphs: []string{"✦", "✓", "◎", "·"},
			Lines: &PetLines{
				Thinking: []string{"我看看谁卡住了"},
				Happy:    []string{"这一轮都跑完了"},
			},
		},
		{
			Path:   "/runs",
			Key:    "runs",
			Name:   "复盘员 · 阿看",
			Mood:   "idle",
			Greet:  []string{"每次跑完我都留档，回头能对着报告说话", "要对比两次运行就喊我"},
			Idle:   []string{"上次那条 99 线抖得厉害", "报告我都收好了"},
			FX:     "chart",
			Glyphs: []string{"▤", "%", "↑", "⌛"},
		},
		{
			Path:   "/create",
			Key:    "authoring",
			Name:   "用例工匠 · 阿写",
			Mood:   "working",
			Greet:  []string{"用例我来搭，导入的东西我替你捋顺", "变量注入我盯着，别写死"},
			Idle:   []string{"步骤顺序我再看一遍", "这个断言有点松，要不要加严"},
			FX:     "pen",
			Glyphs: []string{"✎", "{}", "→", "§"},
			Lines: &PetLines{
				Working: []string{"正在拆这份录制…"},
				Error:   []string{"这份文件有问题，我标出来了"},
			},
		},
		{
			Path:   "/tools",
			Key:    "tools",
			Name:   "工具管家 · 阿具",
			Mood:   "idle",
			Greet:  []string{"工具和技能都在这儿，缺啥跟我说", "新技能导入就生效，不用重启"},
			Idle:   []string{"这个 MCP 挺顺手", "要不要把常用技能钉到前面"},
			FX:     "gear",
			Glyphs: []string{"⚒", "MCP", "★", "·"},
		},
		{
			Path:   "/har",
			Key:    "har",
			Name:   "抓包侠 · 阿抓",
			Mood:   "working",
			Greet:  []string{"HAR 我拆过了，请求都按顺序排好", "要复现线上那条慢请求？把抓包丢给我"},
			Idle:   []string{"这条 302 跳了三次，有点绕", "响应头里藏着不少线索", "静态资源我帮你剔掉了"},
			FX:     "pen",
			Glyphs: []string{"HTTP", "302", "HAR", "→"},
			Lines: &PetLines{
				Working: []string{"正在按域名归类请求…", "把重复请求折叠一下"},
				Happy:   []string{"抓包清干净了，可以导用例"},
				Error:   []string{"这份 HAR 缺响应体，我标出来了"},
			},
		},
		{
			Path:   "/jmx",
			Key:    "jmx",
			Name:   "探针师 · 阿探",
			Mood:   "thinking",
			Greet:  []string{"JMX 脚本我扫了一遍，变量都能对上", "脚本里的断言我替你检查"},
			Idle:   []string{"这个 CSV 数据集要记得给路径", "线程组参数别写死", "断言太宽会放过问题"},
			FX:     "chart",
			Glyphs: []string{"JMX", "ms", "%", "▮"},
			Lines: &PetLines{
				Thinking: []string{"看看脚本入口对不对"},
				Error:    []string{"脚本里有未定义的变量"},
			},
		},
		{
			Path:   "/swagger",
			Key:    "swagger",
			Name:   "契约官 · 阿约",
			Mood:   "idle",
			Greet:  []string{"接口契约我摆好了，字段一个不差", "要按 OpenAPI 生成用例就喊我"},
			Idle:   []string{"这个 schema 的必填项有点多", "枚举值最好在用例里覆盖全", "200 与 4xx 都要有断言"},
			FX:     "pen",
			Glyphs: []string{"API", "200", "schema", "§"},
			Lines: &PetLines{
				Happy: []string{"契约对上了，字段都齐"},
				Error: []string{"这份 spec 有引用缺失"},
			},
		},
		{
			Path:   "/record",
			Key:    "record",
			Name:   "录制员 · 阿录",
			Mood:   "working",
			Greet:  []string{"录制我接着，点一下就开始", "回放的时候我帮你盯着请求顺序"},
			Idle:   []string{"这条依赖上一条的 token", "请求间隔要不要保留原样", "录制里混进静态资源了，我筛掉"},
			FX:     "spark",
			Glyphs: []string{"REC", "⏺", "↻", "→"},
			Lines: &PetLines{
				Working: []string{"正在记录第 12 个请求…"},
				Happy:   []string{"录制完成，可以导用例了"},
				Error:   []string{"录制断了，我重新挂上"},
			},
		},
		{
			Path:   "/tasks",
			Key:    "task-detail",
			Name:   "跟单员 · 阿盯",
			Mood:   "working",
			Greet:  []string{"这一单我从头跟到尾", "进度、错误、重试我都记着"},
			Idle:   []string{"失败重试还剩两次", "这单的并发别开太猛", "跑完我把报告放你桌上"},
			FX:     "gear",
			Glyphs: []string{"▶", "✓", "⚑", "⏱"},
			Lines: &PetLines{
				Working: []string{"正在盯着这一轮执行…"},
				Happy:   []string{"这一单跑完了，漂亮"},
				Error:   []string{"这单卡住了，我去看日志"},
			},
		},
		{
			Path:   "/slaves",
			Key:    "slave-detail",
			Name:   "机位长 · 阿机",
			Mood:   "idle",
			Greet:  []string{"这台机器的脾气我摸清了", "CPU、内存、连接数，我逐个看"},
			Idle:   []string{"风扇有点响，负载不低", "网络抖动我记一笔", "这台还能再加点并发"},
			FX:     "gear",
			Glyphs: []string{"node", "℃", "♥", "▮"},
			Lines: &PetLines{
				Thinking: []string{"拉一下这台机的指标"},
				Error:    []string{"这台机心率不齐，我去看看"},
			},
		},
		{
			Path:   "/",
			Key:    "tasks",
			Name:   "调度员 · 阿调",
			Mood:   "working",
			Greet:  []string{"任务列表我看过了，下一步点哪个？", "要我起一个小流量试跑吗"},
			Idle:   []string{"失败重试我记着呢", "并发别一上来就拉满"},
			FX:     "gear",
			Glyphs: []string{"▶", "▮▮", "·", "⏱"},
			Lines: &PetLines{
				Happy:   []string{"任务起来了"},
				Working: []string{"正在分发到各个节点…"},
				Error:   []string{"有任务挂了，我看下日志"},
			},
		},
	}
}

// LoadPetPersonas 读人设配置：文件里的覆盖内置，解析失败就退回内置
//
// 文件格式既可以是数组，也可以是 {"personas": [...]}：
//
//	{
//	  "personas": [
//	    { "path": "/datasource", "name": "数据矿工 · 阿查", "mood": "thinking", ... }
//	  ]
//	}
func LoadPetPersonas() []PetPersona {
	personas := DefaultPetPersonas()
	path := PersonaStorePath()
	raw, err := os.ReadFile(path)
	if err != nil {
		return personas
	}
	var list []PetPersona
	if err := json.Unmarshal(raw, &list); err != nil {
		var wrapped struct {
			Personas []PetPersona `json:"personas"`
		}
		if err := json.Unmarshal(raw, &wrapped); err != nil {
			return personas
		}
		list = wrapped.Personas
	}
	if len(list) == 0 {
		return personas
	}

	// 按 path 覆盖：同名替换，新路径追加到最前面，匹配优先级交给人设作者
	merged := make([]PetPersona, 0, len(personas)+len(list))
	index := make(map[string]int, len(personas))
	for _, persona := range personas {
		index[persona.Path] = len(merged)
		merged = append(merged, persona)
	}
	for _, persona := range list {
		if strings.TrimSpace(persona.Path) == "" {
			continue
		}
		if at, ok := index[persona.Path]; ok {
			merged[at] = persona
			continue
		}
		index[persona.Path] = len(merged)
		merged = append(merged, persona)
	}
	return merged
}
