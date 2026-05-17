/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 05:26:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 05:26:00
 * @FilePath: \go-stress\assistant\pet.go
 * @Description: 小宠物台词库：Web 与 CLI 共用一份，避免两端各写一套话术
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"fmt"
	"os"
	"strings"
	"time"

	petstore "github.com/kamalyes/go-stress/internal/pet"
)

// loadPetReminders 读取用户提醒；失败时返回空列表，不拖垮状态接口
func loadPetReminders() []petstore.Reminder {
	reminders, err := petstore.LoadReminders()
	if err != nil {
		return []petstore.Reminder{}
	}
	return reminders
}

// PetLines 小宠物台词：按情绪分组，由 /status 下发给 Web，CLI 直接复用
type PetLines struct {
	Error    []string `json:"error"`
	Happy    []string `json:"happy"`
	Thinking []string `json:"thinking"`
	Working  []string `json:"working"`
	Sleep    []string `json:"sleep"`
	// Rage 硬活降临时说的狠话：前端会同时放全屏爆炸
	Rage []string `json:"rage"`
	// 作息提醒：上班、午饭、下午茶、晚饭、下班、加班
	WorkStart []string `json:"work_start"`
	Lunch     []string `json:"lunch"`
	Break     []string `json:"break"`
	Dinner    []string `json:"dinner"`
	WorkEnd   []string `json:"work_end"`
	Overtime  []string `json:"overtime"`
	// Activity 久坐提醒：上班时段每 45 分钟喊你起来动一动
	Activity []string `json:"activity"`
}

// PetCue 宠物情绪指令：服务端按任务进度算好表情与台词，前端只负责演出
//
// 放在服务端是为了让 Web 与 CLI 看到同一套反应，也方便按难度、失败、授权
// 这些只有后端才知道的信号决定「该激动还是该紧张」
type PetCue struct {
	// Mood 情绪：thinking / working / happy / error / rage / idle
	Mood string `json:"mood"`
	// Line 台词：这里已经选好，前端直接显示，避免两端各抽一次对不上
	Line string `json:"line,omitempty"`
	// Effect 演出效果：explosion（爆炸）/ confetti（撒彩纸）/ shake（震屏）/
	// alert（等授权泛光）/ sparkle（派发子 agent 火花），留空表示不放大招
	Effect string `json:"effect,omitempty"`
	// Burst 是否放全屏特效，等价于 Effect 非空，保留给老前端判断
	Burst bool `json:"burst,omitempty"`
}

// PetClock 宠物作息时间：默认朝九晚六，用户可用环境变量改
type PetClock struct {
	WorkStart string `json:"work_start"`
	Lunch     string `json:"lunch"`
	Break     string `json:"break"`
	Dinner    string `json:"dinner"`
	WorkEnd   string `json:"work_end"`
	Overtime  string `json:"overtime"`
}

// DefaultPetClock 默认作息：9 点上班、12 点午饭、15:30 摸鱼、18:30 晚饭、19 点算加班
func DefaultPetClock() PetClock {
	return PetClock{
		WorkStart: "09:00",
		Lunch:     "12:00",
		Break:     "15:30",
		Dinner:    "18:30",
		WorkEnd:   "18:00",
		Overtime:  "19:00",
	}
}

// PetClockFromEnv 读取作息配置：格式 HH:MM，非法值回落到默认
func PetClockFromEnv() PetClock {
	clock := DefaultPetClock()
	apply := func(key string, target *string) {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			return
		}
		if _, err := time.Parse("15:04", value); err != nil {
			return
		}
		*target = value
	}
	apply("GO_STRESS_PET_WORK_START", &clock.WorkStart)
	apply("GO_STRESS_PET_LUNCH", &clock.Lunch)
	apply("GO_STRESS_PET_BREAK", &clock.Break)
	apply("GO_STRESS_PET_DINNER", &clock.Dinner)
	apply("GO_STRESS_PET_WORK_END", &clock.WorkEnd)
	apply("GO_STRESS_PET_OVERTIME", &clock.Overtime)
	return clock
}

// DefaultPetLines 内置台词库：出错时够冲，收工时够爽，等待时不催
func DefaultPetLines() PetLines {
	return PetLines{
		Error: []string{
			"干 Ta 个猴子！这步翻车了，我来复盘",
			"Ta 大哥别慌，我扛住了，再看一眼日志",
			"吓哭了…但我还会再来一次",
			"这锅我背，下一把干回来",
			"别急着骂，先把错误码摆出来",
			"键盘先别摔，等我三秒定位",
			"这波是我大意了，重来一定稳",
			"猴子都能打通，我凭什么不行",
			"又炸了？把现场日志给我，我拆了它",
			"稳住，天塌下来我先顶着",
			"不行就再来，压测人没有认输",
			"这错误有点嚣张，我来削它",
			"Ta 个猴，链路又断了，我去接上",
			"别慌，先看成功率再说话",
			"这一步翻车，下一步我飞给你看",
			"服务器冒烟了？我先泼盆冷水",
			"问题不大，就是有点费我脑细胞",
			"错误已记小本本，回头挨个收拾",
			"这锅甩不掉，我抱着它跑完",
			"压测人的字典里没有「算了」",
			"再来一把，我就不信拿不下",
			"别急着甩锅，证据先摆桌上",
			"这次输给它，下次赢回来",
			"猴子偷桃？我把桃树都盯着",
			"报错可以，认输不行",
			"稳住心态，指标会说话",
			"我先骂它两句，再把它修了",
			"翻车不可怕，可怕的是不复盘",
			"这波算它狠，下一波我更狠",
			"Ta 大哥息怒，我这就去收拾残局",
		},
		Happy: []string{
			"漂亮，拿下！",
			"搞定，收工！",
			"这波稳，干得漂亮",
			"漂亮，一把过",
			"指标全绿，完美收官",
			"收工，喝口水去",
			"压得漂亮，稳如老狗",
			"这波操作，给自己鼓掌",
			"搞定，下一单！",
			"猴子都被我干趴了",
			"稳了，数据不会骗人",
			"拿下，这局我请客",
		},
		Thinking: []string{
			"琢磨一下，别催",
			"让我想想怎么压你最狠",
			"正在翻资料，马上有谱",
			"掐指一算，这题我会",
			"先想清楚再动手，别炸了",
			"脑细胞正在高速运转",
			"让我把链路捋直",
			"正在推演最坏情况",
			"别急，好饭不怕晚",
			"想个稳妥的打法",
		},
		Working: []string{
			"正在调用 %s",
			"键盘已冒烟，稍等",
			"手速拉满，等我结果",
			"正在跟服务器对线",
			"别催，正在干活",
			"数据正在回流",
			"正在把结果拧成结论",
			"压着呢，稳住",
		},
		Sleep: []string{
			"先去模型设置把我叫醒",
			"我睡着了，配置好再叫我",
			"没模型我可干不了活",
			"叫醒服务：填好端点与密钥",
		},
		Rage: []string{
			"这活有点硬？正好，我就爱啃硬的",
			"眼睛已红，全屏爆炸准备——开干",
			"多接口？多步骤？一起上，别怂",
			"这单我接了，谁也别拦我",
			"难度拉满是吧？那我火力也拉满",
			"链路再长，我也一节一节拆了它",
		},
		WorkStart: []string{
			"上班了，先把昨天的坑填了",
			"早，咖啡我先干为敬",
			"开机、开干，今天也要稳住指标",
			"打工人已上线，谁也别想跑",
			"新的一天，新的压测",
		},
		Lunch: []string{
			"12 点了，天大地大吃饭最大",
			"该炫饭了！键盘先放一放",
			"午饭时间到，谁拦我我跟谁急",
			"干饭不积极，压测没力气",
			"先去炫饭，回来继续干 Ta",
		},
		Break: []string{
			"起来走两步，腰比指标重要",
			"摸鱼五分钟，效率两小时",
			"眼睛歇会儿，别把 p99 看成 p9",
			"喝口水，顺便看看大盘",
			"歇一会儿，别把自己压测了",
		},
		Dinner: []string{
			"18 点多了，晚饭该安排上了",
			"炫饭时间！今天吃什么",
			"先吃饭，服务器又不会跑",
			"晚饭不吃，加班白搭",
			"收一收，去炫点好的",
		},
		WorkEnd: []string{
			"下班点到了，收工回家",
			"今天到这儿，剩下的明天干",
			"关电脑，别让工作追到梦里",
			"下班不积极，思想有问题",
			"撤！指标明天再看",
		},
		Overtime: []string{
			"7 点多了还在干？这波算你狠",
			"加班费没有，血压先上来了",
			"还在卷？我陪你，但先说好不加钱",
			"夜色渐深，指标渐远，早点回",
			"又是加班的一天，记得吃口热的",
			"再干一小时就收，别硬撑",
		},
		// 久坐提醒：只给动作，不聊吃的，坐久了就该起来动一动
		Activity: []string{
			"坐够久啦，起来走两步",
			"伸个懒腰，肩膀转两圈",
			"抬头看看远处，眼睛也歇会儿",
			"接杯水，顺便活动下脖子",
			"站起来踮踮脚，让血流一动",
			"扭扭腰，别让腰先下班",
			"动一动手指，手腕也转两圈",
			"起身走一圈，回来脑子更清楚",
		},
	}
}

// pickLine 按种子稳定取一句，避免同一条消息刷新一次换一句
func pickLine(lines []string, seed string) string {
	if len(lines) == 0 {
		return ""
	}
	index := 0
	for _, char := range seed {
		index += int(char)
	}
	return lines[index%len(lines)]
}

// Angry 工具失败时的台词；seed 用工具名，保证同一错误话术一致
func (p PetLines) Angry(seed string) string {
	return pickLine(p.Error, seed)
}

// HappyLine 收工台词
func (p PetLines) HappyLine(seed string) string {
	return pickLine(p.Happy, seed)
}

// ThinkingLine 思考台词
func (p PetLines) ThinkingLine(seed string) string {
	return pickLine(p.Thinking, seed)
}

// WorkingLine 执行台词：带工具名时替换 %s
func (p PetLines) WorkingLine(tool string) string {
	line := pickLine(p.Working, tool)
	if line == "" {
		return ""
	}
	if tool == "" {
		return fmt.Sprintf(line, "工具")
	}
	return fmt.Sprintf(line, tool)
}

// SleepLine 未配置模型时的台词
func (p PetLines) SleepLine(seed string) string {
	return pickLine(p.Sleep, seed)
}

// RageLine 硬活降临时放的狠话
func (p PetLines) RageLine(seed string) string {
	return pickLine(p.Rage, seed)
}

// petCueFor 按一轮里的事件决定宠物此刻的情绪：表情与台词都由服务端定
//
// seed 给需要随机一点的场景（开局、收工）用，避免每次都同一句；
// 工具相关的话术用工具名做种子，同一个工具反复失败时说法保持一致
func petCueFor(event Event, difficulty, seed string, lines PetLines) *PetCue {
	switch event.Type {
	case "meta":
		// 硬活先把气势给足：红眼 + 全屏爆炸
		if difficulty == "hard" {
			return &PetCue{Mood: "rage", Line: lines.RageLine(seed), Effect: "explosion", Burst: true}
		}
		return &PetCue{Mood: "thinking", Line: lines.ThinkingLine(seed)}
	case "tool_start":
		return &PetCue{Mood: "working", Line: lines.WorkingLine(event.Name)}
	case "tool_end":
		// 成功不打扰，失败必须炸一下：震屏 + 红光，这是整套演出最带感的一刻
		if event.OK != nil && !*event.OK {
			return &PetCue{Mood: "error", Line: lines.Angry(event.Name), Effect: "shake", Burst: true}
		}
	case "approval":
		// 等授权：橙光扫一圈提醒「该你了」，别让会话干等
		return &PetCue{Mood: "thinking", Line: "卡在授权这关，等你点头", Effect: "alert", Burst: true}
	case "agent_start":
		return &PetCue{
			Mood:   "working",
			Line:   "「" + petRole(event.Role) + "」上场了，我盯着它",
			Effect: "sparkle",
			Burst:  true,
		}
	case "agent_end":
		return &PetCue{Mood: "thinking", Line: "「" + petRole(event.Role) + "」交活了，我汇总一下"}
	case "error":
		return &PetCue{Mood: "error", Line: lines.Angry(seed), Effect: "shake", Burst: true}
	case "stopped":
		return &PetCue{Mood: "idle", Line: "先停这儿，说句话就能接着干"}
	case "done":
		// 收工必须庆祝：撒彩纸 + 一句爽话，压完一轮就该有点仪式感
		return &PetCue{Mood: "happy", Line: lines.HappyLine(seed), Effect: "confetti", Burst: true}
	}
	return nil
}

// petRole 事件里没带角色名时的兜底称呼
func petRole(role string) string {
	if role = strings.TrimSpace(role); role != "" {
		return role
	}
	return "子 agent"
}
