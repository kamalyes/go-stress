/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:03:36
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:18:05
 * @FilePath: \go-stress\config\jmeter.go
 * @Description: JMeter .jmx 脚本导入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/cssselect"
	"github.com/kamalyes/go-stress/pkg/types"
)

// JMXDropSeverity 未能导入的元素的严重程度
type JMXDropSeverity int

const (
	// JMXDropInfo 忽略它不影响施加的负载（如监听器、结果树）
	JMXDropInfo JMXDropSeverity = iota
	// JMXDropWarn 丢失了断言或提取等语义，负载模型不变但校验强度下降
	JMXDropWarn
	// JMXDropFatal 会改变施加的负载本身，静默忽略必然得出错误结论
	JMXDropFatal
)

func (s JMXDropSeverity) String() string {
	switch s {
	case JMXDropFatal:
		return "FATAL"
	case JMXDropWarn:
		return "WARN"
	default:
		return "INFO"
	}
}

// MarshalJSON 严重程度按名称输出，前端直接展示 INFO/WARN/FATAL
func (s JMXDropSeverity) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.String())
}

// UnmarshalJSON 按名称或枚举值还原严重程度
func (s *JMXDropSeverity) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		switch strings.ToUpper(name) {
		case "FATAL":
			*s = JMXDropFatal
		case "WARN":
			*s = JMXDropWarn
		default:
			*s = JMXDropInfo
		}
		return nil
	}
	var value int
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*s = JMXDropSeverity(value)
	return nil
}

// JMXDrop 一条未能导入的记录
type JMXDrop struct {
	Element  string          `json:"element"`  // 元素标签，如 ConstantThroughputTimer
	Name     string          `json:"name"`     // 元素的 testname
	Reason   string          `json:"reason"`   // 为什么导不了
	Severity JMXDropSeverity `json:"severity"` // 严重程度
}

// JMXReport .jmx 转换报告
//
// 这份报告是导入功能的主体而非附属品：压测工具最坏的失败模式不是报错，
// 而是静默产出一个「不是你要的那个测试」，数字却煞有介事凡是没能原样
// 搬过来的东西都必须逐条说清
type JMXReport struct {
	Source        string    // 源文件
	JMeterVersion string    // 脚本声明的 JMeter 版本
	Mapped        []string  // 已映射的条目
	Drops         []JMXDrop // 未能导入的条目
}

// HasFatal 是否存在会改变负载模型的丢失项
func (r *JMXReport) HasFatal() bool {
	for _, d := range r.Drops {
		if d.Severity == JMXDropFatal {
			return true
		}
	}
	return false
}

// FatalDrops 返回全部致命丢失项
func (r *JMXReport) FatalDrops() []JMXDrop {
	var out []JMXDrop
	for _, d := range r.Drops {
		if d.Severity == JMXDropFatal {
			out = append(out, d)
		}
	}
	return out
}

// String 渲染为可直接打印的报告文本
func (r *JMXReport) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "JMeter 脚本转换报告: %s", r.Source)
	if r.JMeterVersion != "" {
		fmt.Fprintf(&b, " (JMeter %s)", r.JMeterVersion)
	}
	b.WriteString("\n")
	b.WriteString(strings.Repeat("─", 60))
	b.WriteString("\n")

	for _, m := range r.Mapped {
		fmt.Fprintf(&b, "  ✓ %s\n", m)
	}

	if len(r.Drops) > 0 {
		b.WriteString("\n  未能导入:\n")
		for _, d := range r.Drops {
			name := d.Name
			if name != "" && name != d.Element {
				name = fmt.Sprintf(" 「%s」", name)
			} else {
				name = ""
			}
			fmt.Fprintf(&b, "  ✗ [%s] %s%s\n      %s\n",
				d.Severity, d.Element, name, d.Reason)
		}
	}
	return b.String()
}

// addMapped 记录一条成功映射
func (r *JMXReport) addMapped(format string, args ...any) {
	r.Mapped = append(r.Mapped, fmt.Sprintf(format, args...))
}

// drop 记录一条丢失
func (r *JMXReport) drop(sev JMXDropSeverity, element, name, reason string) {
	r.Drops = append(r.Drops, JMXDrop{
		Element: element, Name: name, Reason: reason, Severity: sev,
	})
}

// jmxVarPattern JMeter 的变量引用 ${name}
// 排除 ${__func(...)} 形式的函数调用：那是 JMeter 的内置函数，不是变量
var jmxVarPattern = regexp.MustCompile(`\$\{([A-Za-z0-9_\-.]+)\}`)

// jmxFuncPattern JMeter 的内置函数调用 ${__xxx(...)}
var jmxFuncPattern = regexp.MustCompile(`\$\{__[A-Za-z0-9_]+\s*\(`)

// convertVars 把 JMeter 的 ${name} 改写为 go-stress 的 {{.name}}
func convertVars(s string) string {
	if s == "" {
		return s
	}
	return jmxVarPattern.ReplaceAllString(s, "{{.$1}}")
}

// applyArguments 把 Arguments 元件登记为全局变量
//
// 测试计划级与分组级的 Arguments 走同一段登记逻辑：合并到 cfg.Variables 并报告条数，
// 两处各写一遍时，「已存在则复用 map」这类细节很容易只改一处
func (c *jmxConverter) applyArguments(node *jmxNode, cfg *Config) {
	vars := c.readArguments(node)
	if len(vars) == 0 {
		return
	}
	if cfg.Variables == nil {
		cfg.Variables = make(map[string]any, len(vars))
	}
	for k, v := range vars {
		cfg.Variables[k] = c.convertText(v)
	}
	c.report.addMapped("用户定义变量 %d 项 → variables", len(vars))
}

// hasJMeterFunc 判断文本里是否含 JMeter 内置函数调用
func hasJMeterFunc(s string) bool {
	return jmxFuncPattern.MatchString(s)
}

// jmeterFuncRules JMeter 内置函数 → go-stress 动态变量函数的映射
//
// 只收录语义等价项：
//   - __time() 返回毫秒级时间戳，与 {{timestamp}} 一致；/1000 得到秒级，对应 {{unix}}
//   - 其余格式串（如 yyyy/MM/dd）没有对应物，不翻译、保留原文交由使用者处理
var jmeterFuncRules = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`\$\{__Random\(\s*([+-]?\d+)\s*,\s*([+-]?\d+)\s*(?:,[^()]*)?\)\}`), "{{randomInt $1 $2}}"},
	{regexp.MustCompile(`\$\{__RandomString\(\s*(\d+)\s*(?:,[^()]*)?\)\}`), "{{randomString $1}}"},
	{regexp.MustCompile(`\$\{__UUID\(\s*\)\}`), "{{uuid}}"},
	{regexp.MustCompile(`\$\{__counter\(\s*(?:TRUE|FALSE|true|false)?\s*(?:,[^()]*)?\)\}`), "{{seq}}"},
	{regexp.MustCompile(`\$\{__time\(\s*/1000\s*(?:,[^()]*)?\)\}`), "{{unix}}"},
	{regexp.MustCompile(`\$\{__time\(\s*(?:/1)?\s*(?:,[^()]*)?\)\}`), "{{timestamp}}"},
}

// translateJMeterFuncs 把 JMeter 的内置函数改写为 go-stress 的动态变量函数
func translateJMeterFuncs(s string) string {
	for _, r := range jmeterFuncRules {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}

// convertText 把 JMeter 的参数化语法整体改写为 go-stress 模板：
// 先替换 CounterConfig/RandomVariableConfig 定义的变量引用，再翻译内置函数，
// 最后处理普通变量JMeter 里这类引用每次求值都取新值，与动态变量函数语义一致
func (c *jmxConverter) convertText(s string) string {
	if s == "" {
		return s
	}
	if len(c.paramVars) > 0 {
		s = jmxVarPattern.ReplaceAllStringFunc(s, func(m string) string {
			name := strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}")
			if repl, ok := c.paramVars[name]; ok {
				return repl
			}
			return m
		})
	}
	s = translateJMeterFuncs(s)
	return convertVars(s)
}

// registerParamVar 把 CounterConfig/RandomVariableConfig 注册为动态变量
//
// 之后所有 ${var} 引用都会替换为对应的模板函数，等价于 JMeter 每次求值取新值的行为
func (c *jmxConverter) registerParamVar(n *jmxNode) {
	switch n.tag() {
	case "CounterConfig":
		// JMeter 把变量名存在 CounterConfig.name；个别老脚本直接用 name
		name := n.propString("CounterConfig.name", n.propString("name", ""))
		if name == "" {
			c.report.drop(JMXDropWarn, n.tag(), n.label(), "计数器没有变量名，无法映射到内置 seq")
			return
		}
		if c.paramVars == nil {
			c.paramVars = make(map[string]string)
		}
		c.paramVars[name] = "{{seq}}"
		c.report.addMapped("计数器「%s」→ 内置变量函数 {{seq}}", name)

	case "RandomVariableConfig":
		name := n.propString("variableName", "")
		minv := n.propString("minimumValue", "")
		maxv := n.propString("maximumValue", "")
		if name == "" || !isPlainInt(minv) || !isPlainInt(maxv) {
			c.report.drop(JMXDropWarn, n.tag(), n.label(),
				"随机变量的变量名或上下限不是纯数字，无法映射到内置 randomInt")
			return
		}
		if c.paramVars == nil {
			c.paramVars = make(map[string]string)
		}
		c.paramVars[name] = "{{randomInt " + minv + " " + maxv + "}}"
		c.report.addMapped("随机变量「%s」→ 内置变量函数 {{randomInt %s %s}}", name, minv, maxv)
	}
}

// isPlainInt 判断字符串能否直接作为 randomInt 的参数
func isPlainInt(s string) bool {
	_, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil
}

// LoadJMeterPlan 读取 .jmx 并转换为 go-stress 配置
//
// 返回的报告无论成功与否都有效，调用方应当完整呈现给使用者
// allowLossy 为 false 时，一旦存在会改变负载模型的丢失项即报错而不返回配置
func LoadJMeterPlan(path string, allowLossy bool) (*Config, *JMXReport, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("读取 JMeter 脚本失败: %w", err)
	}
	return loadJMeterPlan(data, path, filepath.Dir(path), allowLossy)
}

// LoadJMeterPlanBytes 直接从脚本内容转换，供控制台上传导入使用
//
// source 仅用于报告展示；baseDir 为空表示没有脚本所在目录，
// CSV 之类的相对路径无法还原，报告里会照常记下这一点
func LoadJMeterPlanBytes(data []byte, source string, allowLossy bool) (*Config, *JMXReport, error) {
	return loadJMeterPlan(data, source, "", allowLossy)
}

func loadJMeterPlan(data []byte, source, baseDir string, allowLossy bool) (*Config, *JMXReport, error) {
	root, version, err := parseJMX(data)
	if err != nil {
		return nil, nil, fmt.Errorf("解析 JMeter 脚本失败: %w", err)
	}

	report := &JMXReport{Source: source, JMeterVersion: version}
	if root == nil {
		return nil, report, fmt.Errorf("JMeter 脚本中没有 hashTree，文件可能不完整")
	}

	c := &jmxConverter{
		report:  report,
		baseDir: baseDir,
	}
	cfg, err := c.convert(root)
	if err != nil {
		return nil, report, err
	}

	if report.HasFatal() && !allowLossy {
		var names []string
		for _, d := range report.FatalDrops() {
			names = append(names, d.Element)
		}
		return nil, report, fmt.Errorf(
			"脚本中有 %d 处无法导入且会改变施加的负载（%s），"+
				"按原样导入会得出错误结论；确认可接受差异后加 -jmx-allow-lossy 继续",
			len(names), strings.Join(names, ", "))
	}

	return cfg, report, nil
}

// jmxConverter 承载一次转换的中间状态
type jmxConverter struct {
	report  *JMXReport
	baseDir string // .jmx 所在目录，用于解析 CSV 的相对路径

	// onSampleError 线程组的错误处理策略，决定依赖链的失败传播如何对齐
	onSampleError   string
	threadGroupName string

	// httpDefaults HTTP 请求默认值（ConfigTestElement）
	//
	// JMeter 脚本极常把域名、端口、协议统一写在这里，采样器只填 path
	// 不认它的话，那些采样器会因为「没有 domain」而全部导不进来
	httpDefaults *jmxNode

	// groupSync 当前作用域里组级的集合点（SyncTimer），对作用域内每个采样器生效
	groupSync *RendezvousConfig

	// paramVars CounterConfig/RandomVariableConfig 定义的参数化变量名 →
	// go-stress 动态变量函数，引用处直接替换
	paramVars map[string]string

	// skippedContainers 因会改变负载而跳过的容器类元素标签
	//
	// 真实脚本里采样器几乎总是嵌在某种控制器下被跳过的容器里若正好装着
	// 全部采样器，最终就会得到「没有启用的 HTTP 采样器」—— 这句话字面没错，
	// 却会让使用者以为文件损坏或版本不兼容，而真正该看的是那些控制器
	skippedContainers []string

	// timeouts 脚本里出现过的超时设定
	//
	// JMeter 的超时既可以写在 HTTP 请求默认值里，也可以逐个写在采样器上
	// （HTTP Request 界面上就有 Connect/Response Timeout 两个输入框），
	// 而 go-stress 只有一个全局 timeout先全部收集，最后统一取舍
	timeouts []jmxTimeout
}

// jmxTimeout 一处超时设定及其来源
type jmxTimeout struct {
	source string
	d      time.Duration
}

// convert 从根 hashTree 转换出配置
func (c *jmxConverter) convert(root *jmxNode) (*Config, error) {
	cfg := DefaultConfig()
	cfg.Protocol = types.ProtocolHTTP
	cfg.APIs = nil

	var threadGroups int

	for _, p := range pairsOf(root) {
		switch p.Node.tag() {
		case "TestPlan":
			if !p.Node.isEnabled() {
				continue
			}
			c.applyTestPlan(p.Node, cfg)
			// 测试计划自身的子树里放着线程组与全局元素
			threadGroups += c.walkPlanTree(p.Tree, cfg)
		default:
			c.dropUnknown(p.Node)
		}
	}

	if threadGroups == 0 {
		return nil, fmt.Errorf("脚本中没有启用的线程组（ThreadGroup），无从得出并发与请求数")
	}
	if len(cfg.APIs) == 0 {
		if len(c.skippedContainers) > 0 {
			return nil, fmt.Errorf(
				"脚本里的 HTTP 采样器都嵌在会改变负载的容器内（%s），"+
					"这些容器决定了「发哪些请求、发几次」，摊平导入得到的不是同一个测试；"+
					"请把采样器移出这些容器，或拆成不含它们的脚本后再导入",
				strings.Join(uniqueStrings(c.skippedContainers), "、"))
		}
		return nil, fmt.Errorf("脚本中没有启用的 HTTP 采样器（HTTPSamplerProxy），没有可发的请求")
	}

	// 超时统一取舍：采样器与 HTTP 请求默认值都可能带超时
	c.resolveTimeout(cfg)

	// 测试计划层的请求头按 JMeter 的作用域规则下发给每个采样器
	//
	// 挂在 TestPlan 下的 HeaderManager 对计划内所有采样器生效此前这些头只
	// 存进 cfg.Headers 就不管了，而把 cfg.Headers 合并进各 api 的
	// mergeAPIsWithCommon 只在配置文件加载器里调用 —— -jmx 这条路径压根不走它
	//
	// 后果是多接口脚本里，计划层的头在运行时全部消失：脚本里写了
	// Authorization，压出来每个请求都 401，而报告里只说「全局请求头 N 条 → headers」
	if len(cfg.Headers) > 0 && len(cfg.APIs) > 0 {
		for i := range cfg.APIs {
			cfg.APIs[i].Headers = mergeHeaders(cfg.Headers, cfg.APIs[i].Headers)
		}
		c.report.addMapped("计划层请求头 %d 条 → 已下发给全部 %d 个请求",
			len(cfg.Headers), len(cfg.APIs))
	}

	// 把采样器串成依赖链，使它们按脚本顺序逐个执行
	//
	// 这一步不能省：JMeter 的采样器在每轮循环里是全部按序执行的，而 go-stress
	// 在没有 depends_on 时走 API 选择器（轮询），每轮只发其中一个登录→查询会
	// 变成交替发送，请求配比和依赖关系双双不成立
	c.chainAPIs(cfg)

	// 单个采样器且无验证/提取/思考时间/集合点/内嵌资源时退化为单 API 写法，更贴近手写习惯
	if len(cfg.APIs) == 1 {
		only := cfg.APIs[0]
		if len(only.Verify) == 0 && len(only.Extractors) == 0 && only.ThinkTime.IsZero() && only.Rendezvous == nil &&
			only.EmbeddedResources == nil {
			cfg.URL = only.URL
			cfg.Method = only.Method
			cfg.Body = only.Body
			cfg.Headers = only.Headers
			cfg.APIs = nil
			return cfg, nil
		}
	}

	// 用 APIs 表达时清掉顶层的公共请求字段，避免 DefaultConfig 的残值
	// 经公共配置合并回落到某个采样器上
	cfg.URL, cfg.Method, cfg.Body = "", "", ""

	return cfg, nil
}

// chainAPIs 把采样器按脚本顺序串成一条依赖链
func (c *jmxConverter) chainAPIs(cfg *Config) {
	if len(cfg.APIs) < 2 {
		return
	}
	for i := 1; i < len(cfg.APIs); i++ {
		cfg.APIs[i].DependsOn = []string{cfg.APIs[i-1].Name}
	}
	c.report.addMapped("%d 个请求按脚本顺序串为依赖链，每轮循环依次执行", len(cfg.APIs))

	// 依赖链的副作用：上游失败时下游会被跳过
	//
	// JMeter 的默认错误处理是 continue（某个采样器失败，后面的照发），与此不同
	// 验证失败可以靠 ContinueOnFailure 抹平，但传输层失败（连不上、超时）无法，
	// 这点差异必须说清而不能默默带过
	if c.onSampleError == "" || c.onSampleError == "continue" {
		for i := range cfg.APIs {
			for j := range cfg.APIs[i].Verify {
				cfg.APIs[i].Verify[j].ContinueOnFailure = true
			}
		}
		c.report.drop(JMXDropWarn, "ThreadGroup", c.threadGroupName,
			"脚本的错误处理为 continue（某个采样器失败后面照发）"+
				"验证失败已设为不阻断后续请求；但传输层失败（连接被拒、超时）仍会"+
				"使后续请求按「依赖失败」跳过，与 JMeter 不同，统计里会多出跳过计数")
	}
}

// applyTestPlan 处理 TestPlan 自身的属性（用户定义变量）
func (c *jmxConverter) applyTestPlan(n *jmxNode, cfg *Config) {
	args := n.element("TestPlan.user_defined_variables")
	if args == nil {
		return
	}
	// 与分组级 Arguments 同一套登记逻辑
	c.applyArguments(args, cfg)
}

// walkPlanTree 遍历测试计划下的元素，返回启用的线程组个数
func (c *jmxConverter) walkPlanTree(tree *jmxNode, cfg *Config) int {
	groups := 0
	for _, p := range pairsOf(tree) {
		node := p.Node
		if !node.isEnabled() {
			c.report.drop(JMXDropInfo, node.tag(), node.label(), "元素在脚本中已禁用，JMeter 不会执行它")
			continue
		}

		switch node.tag() {
		case "ThreadGroup", "SetupThreadGroup", "PostThreadGroup":
			if node.tag() != "ThreadGroup" {
				c.report.drop(JMXDropWarn, node.tag(), node.label(),
					"setUp/tearDown 线程组没有对应概念，其中的请求不会被导入")
				continue
			}
			if groups > 0 {
				c.report.drop(JMXDropFatal, node.tag(), node.label(),
					"存在多个线程组，而 go-stress 只有一组全局并发配置；"+
						"合并会改变各组的并发比例，请拆成多个脚本分别导入")
				continue
			}
			c.applyThreadGroup(node, cfg)
			c.walkGroupTree(p.Tree, cfg, nil, nil)
			groups++

		// 全局作用域的元素：挂在测试计划下，对所有采样器生效
		case "HeaderManager":
			h := c.readHeaders(node)
			if len(h) > 0 {
				cfg.Headers = mergeHeaders(cfg.Headers, h)
				c.report.addMapped("全局请求头 %d 条 → headers", len(h))
			}
		case "CSVDataSet":
			c.applyCSVDataSet(node, cfg)
		case "CounterConfig", "RandomVariableConfig":
			c.registerParamVar(node)
		case "Arguments":
			c.applyArguments(node, cfg)
		case "ConstantTimer", "UniformRandomTimer", "GaussianRandomTimer":
			if tt := c.readTimer(node); tt != nil {
				cfg.ThinkTime = tt
				c.report.addMapped("%s → 全局思考时间 %s", node.tag(), describeThinkTime(tt))
			}
		case "ConstantThroughputTimer", "PreciseThroughputTimer":
			c.applyThroughputTimer(node, cfg)
		case "ConfigTestElement":
			c.applyHTTPDefaults(node, cfg)
		case "CacheManager":
			c.applyCacheManager(node, cfg)
		default:
			c.dropUnknown(node)
		}
	}
	return groups
}

// applyCacheManager HTTP 缓存管理器 → http.cache：每个线程一份缓存，与 go-stress 每个虚拟用户一份一致
func (c *jmxConverter) applyCacheManager(n *jmxNode, cfg *Config) {
	if cfg.HTTP == nil {
		cfg.HTTP = &HTTPConfig{}
	}
	hc := &HTTPCacheConfig{
		ClearEachIteration: n.propBool("clearEachIteration", false),
		AlwaysRevalidate:   !n.propBool("useExpires", true),
		MaxEntries:         n.propInt("maxSize", 0),
	}
	cfg.HTTP.Cache = hc
	c.report.addMapped("HTTP 缓存管理器「%s」→ http.cache（每轮清空=%v，总是验证=%v）",
		n.label(), hc.ClearEachIteration, hc.AlwaysRevalidate)
}

// applyThreadGroup 把线程组映射为并发、请求数、ramp-up 与持续时间
func (c *jmxConverter) applyThreadGroup(n *jmxNode, cfg *Config) {
	c.onSampleError = strings.ToLower(n.propString("ThreadGroup.on_sample_error", "continue"))
	c.threadGroupName = n.label()

	threads := n.propInt("ThreadGroup.num_threads", 1)
	if threads < 1 {
		threads = 1
	}
	cfg.Concurrency = uint64(threads)

	rampUp := time.Duration(n.propInt("ThreadGroup.ramp_time", 0)) * time.Second
	if rampUp > 0 {
		if cfg.Advanced == nil {
			cfg.Advanced = &AdvancedConfig{}
		}
		cfg.Advanced.RampUp = rampUp
	}

	detail := fmt.Sprintf("并发 %d", threads)

	// 循环次数在 main_controller 这个 LoopController 里
	loops := -1
	forever := false
	if lc := n.element("ThreadGroup.main_controller"); lc != nil {
		forever = lc.propBool("LoopController.continue_forever", false)
		loops = lc.propInt("LoopController.loops", -1)
	}

	// scheduler=true 时以持续时间为准，JMeter 此时忽略循环次数
	if n.propBool("ThreadGroup.scheduler", false) {
		if d := n.propInt("ThreadGroup.duration", 0); d > 0 {
			cfg.Duration = time.Duration(d) * time.Second
			cfg.Requests = 0
			detail += fmt.Sprintf("，持续 %s", cfg.Duration)
			if delay := n.propInt("ThreadGroup.delay", 0); delay > 0 {
				c.report.drop(JMXDropWarn, "ThreadGroup", n.label(),
					fmt.Sprintf("启动延迟 %ds（ThreadGroup.delay）没有对应配置，已忽略", delay))
			}
		}
	}

	if cfg.Duration == 0 {
		switch {
		case forever || loops < 0:
			c.report.drop(JMXDropFatal, "LoopController", n.label(),
				"循环次数为「永远」而线程组又没开调度器，无法推出请求总数；"+
					"请在脚本里设定循环次数或持续时间，或导入后用 -n / -duration 指定")
		case loops == 0:
			c.report.drop(JMXDropFatal, "LoopController", n.label(),
				"循环次数为 0，导入后不会发出任何请求")
		default:
			cfg.Requests = uint64(loops)
			detail += fmt.Sprintf("，每并发 %d 次", loops)
		}
	}

	if rampUp > 0 {
		detail += fmt.Sprintf("，ramp-up %s", rampUp)
	}
	c.report.addMapped("线程组「%s」→ %s", n.label(), detail)
}

// loadNeutralControllers 纯分组容器：只影响脚本的组织与报表，不改变发出的请求
//
// 真实脚本极少把采样器直接挂在线程组下，绝大多数会先套一层分组容器
// 345 份真实脚本的语料里，有 86 份只因为采样器嵌在这类容器里就被判成
// 「没有启用的 HTTP 采样器」而整份拒绝 —— 占全部语料的四分之一
//
//   - GenericController       GUI 里的「简单控制器」，纯分组，零逻辑
//   - TransactionController   把若干采样器归并成一次事务来统计；
//     parent / includeTimers 只影响报表里是否生成父样本，
//     子采样器仍按顺序逐个发出
//   - RecordingController     脚本录制器存放采样结果的容器，运行时无行为
//
// 其余控制器（If / Loop / Throughput / OnceOnly / Module / Random /
// TestFragment 等）都会改变「发哪些请求、发几次」，仍按 FATAL 拒绝 ——
// 尤其 TestFragment 在没有 ModuleController 引用时根本不执行，
// 下探进去等于凭空多发一批 JMeter 不会发的请求
//
// 纯分组容器（GenericController / TransactionController / RecordingController）
// 的清单直接写在 walkGroupTree 的 switch 里，不再用一张只有一处引用的表

// walkGroupTree 遍历线程组下的元素
//
// inheritedHeaders / inherited 为来自上层作用域的请求头与思考时间，
// 下探进分组容器时原样传入 —— JMeter 的配置元件对其所在层级之下的
// 全部采样器生效，嵌套一层不会让外层的头失效
func (c *jmxConverter) walkGroupTree(tree *jmxNode, cfg *Config, inheritedHeaders map[string]string, inherited *ThinkTimeConfig) {
	// 先扫一遍，收集作用于整组的元素（JMeter 的作用域规则：
	// 同层级的配置元件对该层级下所有采样器生效，与书写顺序无关）
	groupHeaders := map[string]string{}
	for k, v := range inheritedHeaders {
		groupHeaders[k] = v
	}
	ownHeaders := 0
	groupThink := inherited
	// 组级集合点只在本层及以下生效，退出时恢复上一层的
	defer func(prev *RendezvousConfig) { c.groupSync = prev }(c.groupSync)
	for _, p := range pairsOf(tree) {
		n := p.Node
		if !n.isEnabled() {
			continue
		}
		switch n.tag() {
		case "HeaderManager":
			for k, v := range c.readHeaders(n) {
				groupHeaders[k] = v
				ownHeaders++
			}
		case "ConstantTimer", "UniformRandomTimer", "GaussianRandomTimer":
			if tt := c.readTimer(n); tt != nil {
				groupThink = tt
			}
		case "CSVDataSet":
			c.applyCSVDataSet(n, cfg)
		case "CounterConfig", "RandomVariableConfig":
			c.registerParamVar(n)
		case "ConstantThroughputTimer", "PreciseThroughputTimer":
			c.applyThroughputTimer(n, cfg)
		case "ConfigTestElement":
			c.applyHTTPDefaults(n, cfg)
		case "CacheManager":
			c.applyCacheManager(n, cfg)
		case "SyncTimer":
			c.groupSync = c.readSyncTimer(n, cfg)
			c.report.addMapped("组级集合点「%s」→ 作用域内每个请求发出前集合 %d 人", n.label(), c.groupSync.Size)
		}
	}
	if ownHeaders > 0 {
		c.report.addMapped("线程组级请求头 %d 条 → 应用到该组所有请求", ownHeaders)
	}
	if groupThink != nil && groupThink != inherited {
		c.report.addMapped("线程组级思考时间 → %s", describeThinkTime(groupThink))
	}

	for _, p := range pairsOf(tree) {
		n := p.Node
		if !n.isEnabled() {
			c.report.drop(JMXDropInfo, n.tag(), n.label(), "元素在脚本中已禁用，JMeter 不会执行它")
			continue
		}

		switch n.tag() {
		case "HTTPSamplerProxy", "HTTPSampler", "HTTPSampler2":
			api := c.buildAPI(n, p.Tree, groupHeaders, groupThink)
			if api != nil {
				cfg.APIs = append(cfg.APIs, *api)
			}

		// 纯分组容器：下探进去，其子元素等同于摊平在本层
		case "GenericController", "TransactionController", "RecordingController":
			before := len(cfg.APIs)
			c.walkGroupTree(p.Tree, cfg, groupHeaders, groupThink)
			c.report.addMapped("%s「%s」→ 纯分组容器，已展开其中 %d 个请求（不影响发出的负载）",
				n.tag(), n.label(), len(cfg.APIs)-before)

		// 上面已统一处理过，这里不再重复报告
		case "HeaderManager", "ConstantTimer", "UniformRandomTimer", "GaussianRandomTimer",
			"CSVDataSet", "ConstantThroughputTimer", "PreciseThroughputTimer", "ConfigTestElement",
			"CounterConfig", "RandomVariableConfig", "SyncTimer", "CacheManager":

		case "Arguments":
			c.applyArguments(n, cfg)

		default:
			c.dropUnknown(n)
		}
	}
}

// buildAPI 把一个 HTTP 采样器及其子树转换为 APIConfig
func (c *jmxConverter) buildAPI(n, tree *jmxNode, groupHeaders map[string]string, groupThink *ThinkTimeConfig) *APIConfig {
	// 配置元件先于 URL/报文解析注册：采样器自身的 URL 就可能引用它们
	for _, p := range pairsOf(tree) {
		if p.Node.isEnabled() {
			switch p.Node.tag() {
			case "CounterConfig", "RandomVariableConfig":
				c.registerParamVar(p.Node)
			}
		}
	}

	// 采样器自身的超时同样登记为候选：JMeter 的 HTTP Request 界面上就有
	// Connect/Response Timeout，逐个采样器填写比写在默认值里更常见
	c.readTimeout(n, fmt.Sprintf("采样器「%s」", n.label()))

	rawURL, err := c.samplerURL(n)
	if err != nil {
		c.report.drop(JMXDropFatal, n.tag(), n.label(), err.Error())
		return nil
	}

	api := &APIConfig{
		Name:   sanitizeAPIName(n.label()),
		URL:    rawURL,
		Method: strings.ToUpper(n.propString("HTTPSampler.method", "GET")),
	}
	api.EmbeddedResources = c.readEmbeddedResources(n)

	// 请求头：组级为底，采样器自身的覆盖之
	headers := map[string]string{}
	for k, v := range groupHeaders {
		headers[k] = v
	}

	think := groupThink
	sync := c.groupSync
	var detail []string

	for _, p := range pairsOf(tree) {
		child := p.Node
		if !child.isEnabled() {
			c.report.drop(JMXDropInfo, child.tag(), child.label(), "元素在脚本中已禁用，JMeter 不会执行它")
			continue
		}

		switch child.tag() {
		case "HeaderManager":
			for k, v := range c.readHeaders(child) {
				headers[k] = v
			}

		case "ResponseAssertion":
			api.Verify = append(api.Verify, c.readResponseAssertion(child)...)
		case "JSONPathAssertion":
			if v := c.readJSONPathAssertion(child); v != nil {
				api.Verify = append(api.Verify, *v)
			}
		case "DurationAssertion":
			if ms := child.propInt("DurationAssertion.duration", 0); ms > 0 {
				api.Verify = append(api.Verify, VerifyConfig{
					Type:        types.VerifyTypeResponseTime,
					Operator:    types.OpLTE,
					Expect:      ms,
					Description: "由 DurationAssertion 转换",
				})
			}
		case "SizeAssertion":
			if v := c.readSizeAssertion(child); v != nil {
				api.Verify = append(api.Verify, *v)
			}

		case "JSONPostProcessor":
			api.Extractors = append(api.Extractors, c.readJSONExtractors(child)...)
		case "RegexExtractor":
			if e := c.readRegexExtractor(child); e != nil {
				api.Extractors = append(api.Extractors, *e)
			}
		case "BoundaryExtractor":
			if e := c.readBoundaryExtractor(child); e != nil {
				api.Extractors = append(api.Extractors, *e)
			}
		case "HtmlExtractor":
			if e := c.readHTMLExtractor(child); e != nil {
				api.Extractors = append(api.Extractors, *e)
			}

		case "ConstantTimer", "UniformRandomTimer", "GaussianRandomTimer":
			if tt := c.readTimer(child); tt != nil {
				think = tt
			}

		case "SyncTimer":
			sync = c.readSyncTimer(child, nil)

		case "CounterConfig", "RandomVariableConfig":
			// 已在 buildAPI 开头提前注册，这里跳过即可

		default:
			c.dropUnknown(child)
		}
	}

	if len(headers) > 0 {
		api.Headers = headers
	}
	if !think.IsZero() {
		api.ThinkTime = think
	}
	if sync != nil {
		r := *sync
		api.Rendezvous = &r
		detail = append(detail, fmt.Sprintf("集合点 %d 人", r.Size))
	}

	if body, ok := c.samplerBody(n); ok {
		api.Body = body
	}

	if len(api.Verify) > 0 {
		detail = append(detail, fmt.Sprintf("%d 条验证", len(api.Verify)))
	}
	if len(api.Extractors) > 0 {
		detail = append(detail, fmt.Sprintf("%d 个提取器", len(api.Extractors)))
	}
	if !api.ThinkTime.IsZero() {
		detail = append(detail, "思考时间 "+describeThinkTime(api.ThinkTime))
	}
	suffix := ""
	if len(detail) > 0 {
		suffix = "（" + strings.Join(detail, "、") + "）"
	}
	c.report.addMapped("请求「%s」%s %s%s", api.Name, api.Method, api.URL, suffix)

	return api
}

// samplerURL 由 protocol/domain/port/path 拼出完整 URL
func (c *jmxConverter) samplerURL(n *jmxNode) (string, error) {
	// 空字段回落到 HTTP 请求默认值，与 JMeter 的行为一致：
	// 默认值只填补采样器留空的字段，不做前缀拼接
	field := func(name string) string {
		if v := n.propString(name, ""); v != "" {
			return c.convertText(v)
		}
		if c.httpDefaults != nil {
			return c.convertText(c.httpDefaults.propString(name, ""))
		}
		return ""
	}

	path := field("HTTPSampler.path")
	domain := field("HTTPSampler.domain")

	// path 本身可能已是完整 URL（脚本里常直接写死）
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path, nil
	}

	if domain == "" {
		return "", fmt.Errorf("采样器与 HTTP 请求默认值里都没有 domain，" +
			"且 path 也不是完整 URL，无从得出请求地址")
	}

	scheme := strings.ToLower(field("HTTPSampler.protocol"))
	if scheme != "http" && scheme != "https" {
		scheme = "http"
	}

	host := domain
	if port := field("HTTPSampler.port"); port != "" && port != "0" {
		// 默认端口不写进 URL，保持与脚本观感一致
		if !(scheme == "http" && port == "80") && !(scheme == "https" && port == "443") {
			host = domain + ":" + port
		}
	}

	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return scheme + "://" + host + path, nil
}

// samplerBody 取请求体
//
// JMeter 有两种写法：postBodyRaw=true 时 Arguments 的首个值即原始报文；
// 否则 Arguments 是「名=值」的表单参数
func (c *jmxConverter) samplerBody(n *jmxNode) (string, bool) {
	args := n.element("HTTPsampler.Arguments")
	if args == nil {
		args = n.element("HTTPSampler.Arguments")
	}
	if args == nil {
		return "", false
	}

	items := args.collection("Arguments.arguments")
	if len(items) == 0 {
		return "", false
	}

	if n.propBool("HTTPSampler.postBodyRaw", false) {
		raw, _ := items[0].propRaw("Argument.value")
		if raw == "" {
			return "", false
		}
		converted := c.convertText(raw)
		if hasJMeterFunc(converted) {
			c.report.drop(JMXDropWarn, "HTTPSamplerProxy", n.label(),
				"请求体里的某些 JMeter 内置函数没有等价物（如带格式串的 __time），"+
					"已原样保留但不会被求值")
		}
		return converted, true
	}

	// 表单参数：拼成 a=1&b=2
	var parts []string
	for i := range items {
		name := items[i].propString("Argument.name", "")
		val := items[i].propString("Argument.value", "")
		if name == "" {
			continue
		}
		parts = append(parts, c.convertText(name)+"="+c.convertText(val))
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "&"), true
}

// readHeaders 读 HeaderManager
func (c *jmxConverter) readHeaders(n *jmxNode) map[string]string {
	out := map[string]string{}
	for _, item := range n.collection("HeaderManager.headers") {
		name := item.propString("Header.name", "")
		if name == "" {
			continue
		}
		out[c.convertText(name)] = c.convertText(item.propString("Header.value", ""))
	}
	return out
}

// readArguments 读 Arguments / 用户定义变量
func (c *jmxConverter) readArguments(n *jmxNode) map[string]string {
	out := map[string]string{}
	for _, item := range n.collection("Arguments.arguments") {
		name := item.propString("Argument.name", "")
		if name == "" {
			continue
		}
		out[name] = item.propString("Argument.value", "")
	}
	return out
}

// readTimer 把 JMeter 的定时器转成思考时间
// readSyncTimer 读 JMeter 的 Synchronizing Timer
//
// groupSize 为 0 表示线程组的全部线程，取已导入的并发；timeoutInMs 为 0 表示一直等，
// 这里留给默认超时：按请求数压测时最后一批凑不满，一直等会让整轮卡死
func (c *jmxConverter) readSyncTimer(n *jmxNode, cfg *Config) *RendezvousConfig {
	size := int(n.propFloat("groupSize", 0))
	if size <= 0 && cfg != nil {
		size = int(cfg.Concurrency)
	}
	if size <= 0 {
		size = 1
	}
	r := &RendezvousConfig{Size: size, Timeout: msToDuration(n.propFloat("timeoutInMs", 0))}
	if r.Timeout == 0 {
		r.Timeout = rendezvousDefaultTimeout
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("集合点没有设超时（JMeter 会一直等），已按默认 %s 超时放行，避免最后一批凑不满时卡住", rendezvousDefaultTimeout))
	}
	return r
}

func (c *jmxConverter) readTimer(n *jmxNode) *ThinkTimeConfig {
	switch n.tag() {
	case "ConstantTimer":
		d := msToDuration(n.propFloat("ConstantTimer.delay", 0))
		if d <= 0 {
			return nil
		}
		return (&ThinkTimeConfig{Type: ThinkTimeConstant, Delay: d}).Normalize()

	case "UniformRandomTimer":
		// JMeter 的 UniformRandomTimer: delay 为固定偏移，range 为随机上界
		delay := msToDuration(n.propFloat("ConstantDelayOffset", 0))
		rng := msToDuration(n.propFloat("RandomTimer.range", 0))
		if delay <= 0 && rng <= 0 {
			return nil
		}
		return (&ThinkTimeConfig{Type: ThinkTimeUniform, Delay: delay, Range: rng}).Normalize()

	case "GaussianRandomTimer":
		delay := msToDuration(n.propFloat("ConstantDelayOffset", 0))
		dev := msToDuration(n.propFloat("RandomTimer.range", 0))
		if delay <= 0 && dev <= 0 {
			return nil
		}
		return (&ThinkTimeConfig{Type: ThinkTimeGaussian, Delay: delay, Deviation: dev}).Normalize()
	}
	return nil
}

// applyCSVDataSet 把 CSVDataSet 转成 CSV 数据源配置
func (c *jmxConverter) applyCSVDataSet(n *jmxNode, cfg *Config) {
	path := n.propString("filename", "")
	if path == "" {
		c.report.drop(JMXDropFatal, n.tag(), n.label(), "CSVDataSet 没有 filename，无法确定数据文件")
		return
	}
	// JMeter 脚本里多为相对 .jmx 的路径
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.baseDir, path)
	}

	if cfg.CSVData != nil {
		c.report.drop(JMXDropFatal, n.tag(), n.label(),
			"存在多个 CSVDataSet，而 go-stress 目前只支持一个数据源；"+
				"多份数据会改变参数组合，请合并成一个 CSV 后再导入")
		return
	}

	var names []string
	if raw := n.propString("variableNames", ""); raw != "" {
		for _, s := range strings.Split(raw, ",") {
			if s = strings.TrimSpace(s); s != "" {
				names = append(names, s)
			}
		}
	}

	recycle := n.propBool("recycle", true)
	sharing := CSVSharingAll
	switch mode := n.propString("shareMode", ""); {
	case strings.Contains(mode, "thread") && !strings.Contains(mode, "group"):
		// shareMode.thread = 每线程独立
		sharing = CSVSharingWorker
	case mode != "" && !strings.Contains(mode, "all"):
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("shareMode=%q 没有完全对应的语义，已按全局共享处理", mode))
	}

	cfg.CSVData = &CSVDataConfig{
		Path:            path,
		Variables:       names,
		Delimiter:       n.propString("delimiter", ","),
		Recycle:         &recycle,
		IgnoreFirstLine: n.propBool("ignoreFirstLine", false),
		Sharing:         sharing,
	}

	if n.propBool("stopThread", false) && recycle {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"同时配了 recycle=true 与 stopThread=true，JMeter 以 recycle 优先，此处同样按回绕处理")
	}

	c.report.addMapped("CSVDataSet「%s」→ csv_data（%s，sharing=%s，recycle=%v）",
		n.label(), path, sharing, recycle)
}

// readResponseAssertion 转换 ResponseAssertion
//
// JMeter 用位掩码表达匹配方式：MATCH=1 CONTAINS=2 NOT=4 EQUALS=8 SUBSTRING=16 OR=32
func (c *jmxConverter) readResponseAssertion(n *jmxNode) []VerifyConfig {
	const (
		flagMatch     = 1
		flagContains  = 2
		flagNot       = 4
		flagEquals    = 8
		flagSubstring = 16
		flagOr        = 32
	)

	field := n.propString("Assertion.test_field", "Assertion.response_data")
	testType := n.propInt("Assertion.test_type", flagSubstring)
	negate := testType&flagNot != 0

	// JMeter 的 collectionProp 名字确实拼错成 Asserion，两种都认
	items := n.collection("Asserion.test_strings")
	if items == nil {
		items = n.collection("Assertion.test_strings")
	}

	var values []string
	for i := range items {
		if v := strings.TrimSpace(items[i].Text); v != "" {
			values = append(values, c.convertText(v))
		}
	}
	if len(values) == 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "断言没有填任何期望值，已忽略")
		return nil
	}

	if testType&flagOr != 0 && len(values) > 1 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"断言用了「或」组合多个期望值，而 go-stress 的多条验证之间是「与」；"+
				"已逐条转换，校验会比脚本更严格")
	}

	var out []VerifyConfig
	for _, v := range values {
		switch field {
		case "Assertion.response_code":
			op := types.OpEQ
			if negate {
				op = types.OpNE
			}
			out = append(out, VerifyConfig{
				Type:        types.VerifyTypeStatusCode,
				Operator:    op,
				Expect:      v,
				Description: "由 ResponseAssertion(response_code) 转换",
			})

		case "Assertion.response_data":
			switch {
			case testType&flagMatch != 0:
				if negate {
					c.report.drop(JMXDropWarn, n.tag(), n.label(),
						"「不匹配正则」没有对应的验证类型，该条已跳过")
					continue
				}
				out = append(out, VerifyConfig{
					Type:        types.VerifyTypeRegex,
					Expect:      v,
					Description: "由 ResponseAssertion(matches) 转换",
				})
			case testType&(flagSubstring|flagContains) != 0:
				op := types.OpContains
				if negate {
					op = types.OpNotContains
				}
				out = append(out, VerifyConfig{
					Type:        types.VerifyTypeContains,
					Operator:    op,
					Expect:      v,
					Description: "由 ResponseAssertion(substring) 转换",
				})
			case testType&flagEquals != 0:
				c.report.drop(JMXDropWarn, n.tag(), n.label(),
					"「响应体全文相等」没有对应的验证类型，该条已跳过")
				continue
			default:
				c.report.drop(JMXDropWarn, n.tag(), n.label(),
					fmt.Sprintf("无法识别的断言匹配方式 test_type=%d，该条已跳过", testType))
				continue
			}

		default:
			c.report.drop(JMXDropWarn, n.tag(), n.label(),
				fmt.Sprintf("断言作用于 %s，go-stress 只支持 response_code 与 response_data，该条已跳过", field))
			continue
		}
	}
	return out
}

// readJSONPathAssertion 转换 JSON Assertion
func (c *jmxConverter) readJSONPathAssertion(n *jmxNode) *VerifyConfig {
	path := n.propString("JSON_PATH", "")
	if path == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "JSON 断言没有填 JSONPath，已忽略")
		return nil
	}

	v := VerifyConfig{
		Type:        types.VerifyTypeJSONPath,
		JSONPath:    c.convertText(path),
		Description: "由 JSONPathAssertion 转换",
	}

	if !n.propBool("JSONVALIDATION", false) {
		// 只校验路径存在，没有期望值
		v.Operator = types.OpNotEmpty
		return &v
	}

	expect := c.convertText(n.propString("EXPECTED_VALUE", ""))
	if n.propBool("ISREGEX", false) {
		v.Operator = types.OpRegex
		v.Regex = true
	} else if n.propBool("INVERT", false) {
		v.Operator = types.OpNE
	} else {
		v.Operator = types.OpEQ
	}
	v.Expect = expect
	return &v
}

// readSizeAssertion 转换 SizeAssertion
func (c *jmxConverter) readSizeAssertion(n *jmxNode) *VerifyConfig {
	size := n.propInt("SizeAssertion.size", -1)
	if size < 0 {
		return nil
	}

	// SizeAssertion.operator: 1=等于 2=不等于 3=大于 4=小于 5=大于等于 6=小于等于
	var op types.ExpectOperator
	switch n.propInt("SizeAssertion.operator", 1) {
	case 2:
		op = types.OpNE
	case 3:
		op = types.OpGT
	case 4:
		op = types.OpLT
	case 5:
		op = types.OpGTE
	case 6:
		op = types.OpLTE
	default:
		op = types.OpEQ
	}

	return &VerifyConfig{
		Type:        types.VerifyTypeResponseSize,
		Operator:    op,
		Expect:      size,
		Description: "由 SizeAssertion 转换",
	}
}

// readJSONExtractors 转换 JSON Extractor（一个元素可声明多个变量，以分号分隔）
func (c *jmxConverter) readJSONExtractors(n *jmxNode) []ExtractorConfig {
	names := splitJMeterList(n.propString("JSONPostProcessor.referenceNames", ""))
	paths := splitJMeterList(n.propString("JSONPostProcessor.jsonPathExprs", ""))
	defaults := splitJMeterList(n.propString("JSONPostProcessor.defaultValues", ""))

	if len(names) == 0 || len(paths) == 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "JSON 提取器缺少变量名或 JSONPath，已忽略")
		return nil
	}
	if len(names) != len(paths) {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("变量名 %d 个与 JSONPath %d 个数量不符，按较少者转换", len(names), len(paths)))
	}

	count := min(len(names), len(paths))
	out := make([]ExtractorConfig, 0, count)
	for i := 0; i < count; i++ {
		e := ExtractorConfig{
			Name:     names[i],
			Type:     types.ExtractorTypeJSONPath,
			JSONPath: c.convertText(paths[i]),
			Source:   ExtractorSourceResponse,
		}
		if i < len(defaults) {
			e.Default = defaults[i]
		}
		out = append(out, e)
	}
	return out
}

// readRegexExtractor 转换正则提取器
func (c *jmxConverter) readRegexExtractor(n *jmxNode) *ExtractorConfig {
	name := n.propString("RegexExtractor.refname", "")
	expr, _ := n.propRaw("RegexExtractor.regex")
	if name == "" || expr == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "正则提取器缺少变量名或表达式，已忽略")
		return nil
	}

	match, ok := c.readBodyExtractorOptions(n, 1)
	if !ok {
		return nil
	}
	if tpl := n.propString("RegexExtractor.template", "$1$"); tpl != "$1$" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("模板 %q 不受支持，只取第一个捕获组", tpl))
	}

	defaultValue, _ := n.propRaw("RegexExtractor.default")
	return &ExtractorConfig{
		Name:        name,
		Type:        types.ExtractorTypeRegex,
		Regex:       expr,
		MatchNumber: match,
		Source:      ExtractorSourceResponse,
		Default:     defaultValue,
	}
}

// readBodyExtractorOptions 只映射响应正文上的确定性匹配，无法等价转换的模式明确跳过
func (c *jmxConverter) readBodyExtractorOptions(n *jmxNode, defaultMatch int) (int, bool) {
	if field := n.propString(n.tag()+".useHeaders", "false"); field != "false" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("提取源 useHeaders=%q 不受支持，该提取器已跳过", field))
		return 0, false
	}
	if scope := n.propString("Sample.scope", "parent"); scope != "parent" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("提取作用域 %q 不受支持，该提取器已跳过", scope))
		return 0, false
	}
	raw := n.propString(n.tag()+".match_number", strconv.Itoa(defaultMatch))
	match, err := strconv.Atoi(raw)
	if err != nil || match <= 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("match_number=%q 不支持；仅支持正整数第 N 次匹配，随机/全部/动态匹配已跳过", raw))
		return 0, false
	}
	return match, true
}

func (c *jmxConverter) readBoundaryExtractor(n *jmxNode) *ExtractorConfig {
	name := n.propString("BoundaryExtractor.refname", "")
	if name == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "边界提取器缺少变量名，已忽略")
		return nil
	}
	match, ok := c.readBodyExtractorOptions(n, 0)
	if !ok {
		return nil
	}
	left, _ := n.propRaw("BoundaryExtractor.lboundary")
	right, _ := n.propRaw("BoundaryExtractor.rboundary")
	if jmxVarPattern.MatchString(left+right) || hasJMeterFunc(left+right) {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "动态边界不受支持，该提取器已跳过")
		return nil
	}
	defaultValue, _ := n.propRaw("BoundaryExtractor.default")
	c.report.addMapped("边界提取器「%s」→ BOUNDARY，第 %d 次匹配", name, match)
	return &ExtractorConfig{Name: name, Type: types.ExtractorTypeBoundary,
		LeftBoundary: left, RightBoundary: right, MatchNumber: match,
		Source: ExtractorSourceResponse, Default: defaultValue}
}

// readEmbeddedResources 导入「Retrieve All Embedded Resources」
//
// JMeter 不限制域名，只按 URL 正则过滤，所以导入为 all_hosts；没勾并行下载时逐个拉，即并发 1
func (c *jmxConverter) readEmbeddedResources(n *jmxNode) *EmbeddedResourcesConfig {
	if !n.propBool("HTTPSampler.image_parser", false) {
		return nil
	}
	cfg := &EmbeddedResourcesConfig{AllHosts: true, Concurrency: 1}
	if n.propBool("HTTPSampler.concurrentDwn", false) {
		cfg.Concurrency = n.propInt("HTTPSampler.concurrentPool", resourcesDefaultConcurrency)
	}
	cfg.Include, _ = n.propRaw("HTTPSampler.embedded_url_re")
	cfg.Exclude, _ = n.propRaw("HTTPSampler.embedded_url_exclude_re")
	for _, expr := range []string{cfg.Include, cfg.Exclude} {
		if _, err := regexp.Compile(expr); err != nil {
			c.report.drop(JMXDropWarn, n.tag(), n.label(), fmt.Sprintf("内嵌资源 URL 正则 %q 不合法，已不下载内嵌资源", expr))
			return nil
		}
	}
	c.report.addMapped("采样器「%s」下载内嵌资源 → embedded_resources，并发 %d", n.label(), cfg.Concurrency)
	return cfg
}

// readHTMLExtractor 导入 CSS 选择器提取器；选择器按运行期同一套规则校验，不支持的写法导入时就跳过
func (c *jmxConverter) readHTMLExtractor(n *jmxNode) *ExtractorConfig {
	name := n.propString("HtmlExtractor.refname", "")
	if name == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "CSS 选择器提取器缺少变量名，已忽略")
		return nil
	}
	match, ok := c.readBodyExtractorOptions(n, 0)
	if !ok {
		return nil
	}
	expr, _ := n.propRaw("HtmlExtractor.expr")
	attribute, _ := n.propRaw("HtmlExtractor.attribute")
	if jmxVarPattern.MatchString(expr+attribute) || hasJMeterFunc(expr+attribute) {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "动态选择器不受支持，该提取器已跳过")
		return nil
	}
	if _, err := cssselect.Parse(expr); err != nil {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), err.Error()+"，该提取器已跳过")
		return nil
	}
	defaultValue, _ := n.propRaw("HtmlExtractor.default")
	c.report.addMapped("CSS 选择器提取器「%s」→ CSS，第 %d 次匹配", name, match)
	return &ExtractorConfig{Name: name, Type: types.ExtractorTypeCSS,
		Selector: expr, Attribute: strings.TrimSpace(attribute), MatchNumber: match,
		Source: ExtractorSourceResponse, Default: defaultValue}
}

// readTimeout 从元素上读超时并登记为候选，返回登记的时长（0 表示没有）
//
// go-stress 的 Timeout 是整个请求的截止时间，而 JMeter 把连接与等待响应
// 分成两个值，最坏情况是两者之和，故按和登记
func (c *jmxConverter) readTimeout(n *jmxNode, source string) time.Duration {
	connect := time.Duration(n.propInt("HTTPSampler.connect_timeout", 0)) * time.Millisecond
	response := time.Duration(n.propInt("HTTPSampler.response_timeout", 0)) * time.Millisecond
	total := connect + response
	if total <= 0 {
		return 0
	}

	// 两项都填了才需要解释：go-stress 没有独立的连接超时，
	// 按「连接 + 等待」之和折算成整体截止时间
	if connect > 0 && response > 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("连接超时 %s 与响应超时 %s 没有各自独立的配置项，"+
				"已按两者之和 %s 并入请求整体超时 —— 只取响应超时会让"+
				"「连接慢但各自未超限」的请求被提前判失败", connect, response, total))
	}

	c.timeouts = append(c.timeouts, jmxTimeout{source: source, d: total})
	return total
}

// resolveTimeout 把收集到的多处超时归并成一个全局 timeout
//
// 取最大值而非最小：取最小会让本来允许跑更久的请求被提前判超时，
// 凭空制造失败，而失败计数是压测结论里最敏感的那个数
func (c *jmxConverter) resolveTimeout(cfg *Config) {
	if len(c.timeouts) == 0 {
		return
	}

	max := c.timeouts[0]
	differ := false
	for _, t := range c.timeouts[1:] {
		if t.d != max.d {
			differ = true
		}
		if t.d > max.d {
			max = t
		}
	}

	cfg.Timeout = max.d
	if differ {
		c.report.drop(JMXDropWarn, "timeout", "",
			fmt.Sprintf("脚本里有 %d 处不同的超时设定，而 go-stress 只有一个全局 timeout；"+
				"已取最大的 %s（来自%s）—— 取最小会让本可跑更久的请求被提前判超时",
				len(c.timeouts), max.d, max.source))
	} else {
		c.report.addMapped("超时 %s → timeout", max.d)
	}
}

// dropUnknown 记录一个未支持的元素，并按其是否影响负载定级
func (c *jmxConverter) dropUnknown(n *jmxNode) {
	tag := n.tag()

	// 会改变施加的负载：静默忽略必然得出错误结论
	fatal := map[string]string{
		"PoissonRandomTimer":        "泊松分布定时器没有对应的思考时间类型",
		"ThroughputController":      "吞吐量控制器按比例裁剪请求，忽略它会改变各请求的占比",
		"IfController":              "条件控制器决定请求是否发出，忽略它会多发请求",
		"WhileController":           "循环控制器决定请求发几次，忽略它会改变请求总数",
		"LoopController":            "嵌套循环控制器会改变请求总数",
		"ForeachController":         "遍历控制器按数据条数决定请求次数，忽略它会改变请求总数",
		"RandomController":          "随机控制器每轮只执行其中一个子项，忽略它会把全部子项都发出去",
		"RandomOrderController":     "随机顺序控制器会改变请求顺序",
		"InterleaveControl":         "交替控制器每轮只执行一个子项，忽略它会把全部子项都发出去",
		"SwitchController":          "分支控制器每轮只执行一个子项",
		"RunTime":                   "运行时间控制器限定子项的执行时长",
		"JSR223PreProcessor":        "脚本前置处理器可改写请求内容，无法转换",
		"JSR223PostProcessor":       "脚本后置处理器可改写提取结果，无法转换",
		"JSR223Sampler":             "脚本采样器自行发起请求，无法转换",
		"BeanShellPreProcessor":     "BeanShell 前置处理器可改写请求内容，无法转换",
		"BeanShellPostProcessor":    "BeanShell 后置处理器可改写提取结果，无法转换",
		"BeanShellSampler":          "BeanShell 采样器自行发起请求，无法转换",
		"AuthManager":               "HTTP 授权管理器会自动附加认证头，缺了它请求可能全部被拒",
		"CookieManager":             "Cookie 管理器维护会话，缺了它依赖登录态的请求会失败",
		"ModuleController":          "模块控制器引用别处的可控制器，内容不在本处",
		"IncludeController":         "包含控制器引用外部 .jmx 文件，内容不在本处",
		"TestFragmentController":    "测试片段需由模块控制器引用才会执行",
		"CriticalSectionController": "临界区控制器会串行化子项的执行",
	}

	// 只影响校验强度或统计呈现，不改变发出的请求
	warn := map[string]string{
		// 这三个纯分组容器在 walkGroupTree 里会被下探，正常不会走到这里；
		// 若出现在不该出现的层级（如直接挂在测试计划下），只提示口径差异
		"TransactionController": "事务控制器的子请求已逐个导入，但「一次事务」的合并耗时统计不复现",
		"GenericController":     "简单控制器的子请求已逐个导入",
		"RecordingController":   "录制容器的子请求已逐个导入",
		"XPathAssertion":        "XPath 断言不受支持（go-stress 面向 JSON，无 XML 路径验证）",
		"XPath2Assertion":       "XPath2 断言不受支持",
		"HTMLAssertion":         "HTML 合法性断言不受支持",
		"MD5HexAssertion":       "MD5 断言不受支持",
		"SMIMEAssertion":        "SMIME 断言不受支持",
		"CompareAssertion":      "比较断言不受支持",
		"XPathExtractor":        "XPath 提取器不受支持",
		"XPath2Extractor":       "XPath2 提取器不受支持",
		"DebugPostProcessor":    "调试后置处理器只产出调试信息，无需转换",
		"DebugSampler":          "调试采样器不发真实请求",
		"UserParameters":        "用户参数（按线程轮换的变量）不受支持，可改用 CSV 数据源",
		"DNSCacheManager":       "DNS 缓存管理器不受支持",
		"KeystoreConfig":        "密钥库配置不受支持",
		"LoginConfig":           "登录配置不受支持",
	}

	// 纯粹的结果收集与展示，对负载没有任何影响
	info := map[string]bool{
		"ResultCollector": true, "ViewResultsFullVisualizer": true,
		"SummaryReport": true, "StatVisualizer": true, "TableVisualizer": true,
		"GraphVisualizer": true, "SplineVisualizer": true, "MonitorHealthVisualizer": true,
		"SimpleDataWriter": true, "AssertionVisualizer": true, "ComparisonVisualizer": true,
		"MailerResultCollector": true, "BackendListener": true, "TestPlan": true,
		"WorkBench": true, "kg.apc.jmeter.vizualizers.CorrectedResultCollector": true,
	}

	// 记下被跳过的容器类元素，供「一个采样器都没找到」时给出有用的原因
	if strings.HasSuffix(tag, "Controller") || tag == "InterleaveControl" || tag == "RunTime" {
		c.skippedContainers = append(c.skippedContainers, tag)
	}

	switch {
	case info[tag]:
		c.report.drop(JMXDropInfo, tag, n.label(), "监听器/结果展示元素，不影响施加的负载")
	case fatal[tag] != "":
		c.report.drop(JMXDropFatal, tag, n.label(), fatal[tag])
	case warn[tag] != "":
		c.report.drop(JMXDropWarn, tag, n.label(), warn[tag])
	default:
		// 认不出来的一律按会影响负载处理：宁可挡下让人确认，不可默默放过
		c.report.drop(JMXDropFatal, tag, n.label(),
			"未知元素，无法判断它是否影响施加的负载；请确认后决定是否忽略")
	}
}

// ===== 小工具 =====

// msToDuration 把 JMeter 的毫秒数转为 Duration
func msToDuration(ms float64) time.Duration {
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms * float64(time.Millisecond))
}

// splitJMeterList 拆分 JMeter 的分号分隔列表
func splitJMeterList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

// sanitizeAPIName 把采样器名整理成可用作变量前缀的 API 名
// 提取变量以 "apiName.varName" 为键，名字里带点号会把键切错
func sanitizeAPIName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "request"
	}
	s = strings.NewReplacer(".", "_", " ", "_", "\t", "_").Replace(s)
	return s
}

// describeThinkTime 渲染思考时间用于报告
func describeThinkTime(c *ThinkTimeConfig) string {
	if c.IsZero() {
		return "无"
	}
	switch c.Type {
	case ThinkTimeUniform:
		return fmt.Sprintf("%s + [0,%s) 均匀分布", c.Delay, c.Range)
	case ThinkTimeGaussian:
		return fmt.Sprintf("%s ± %s 正态分布", c.Delay, c.Deviation)
	default:
		return c.Delay.String()
	}
}

// applyThroughputTimer 把吞吐量定时器转为目标速率
//
// JMeter 的 throughput 单位是「每分钟请求数」，此处换成每秒
// 它与思考时间是两套机制：思考时间约束的是单个虚拟用户的操作间隔（闭环），
// 吞吐量定时器约束的是全局到达率（开环），两者可以共存
func (c *jmxConverter) applyThroughputTimer(n *jmxNode, cfg *Config) {
	perMinute := n.propFloat("throughput", 0)
	if perMinute <= 0 {
		// PreciseThroughputTimer 用的是另一组字段名
		perMinute = n.propFloat("throughputPeriod", 0)
		if perMinute <= 0 {
			c.report.drop(JMXDropWarn, n.tag(), n.label(), "吞吐量定时器没有有效的速率值，已忽略")
			return
		}
	}

	qps := perMinute / 60

	// calcMode 决定脚本里的速率是「全局共享」还是「每线程各自」：
	//   0 = 仅当前线程（每个线程各跑这个速率）
	//   1~4 = 当前线程组内/全部线程共享（含 shared 变体）
	// go-stress 的限流器是全局共享的，对应 1 及以上mode=0 时总到达率应为
	// 速率 × 并发数，据此换算而非原样照搬——照搬会让实际压力小到并发倍数分之一
	if n.propInt("calcMode", 1) == 0 {
		threads := cfg.Concurrency
		if threads == 0 {
			threads = 1
		}
		total := qps * float64(threads)
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("calcMode=0 表示每个线程各跑 %.2f/s，而 go-stress 只有全局速率；"+
				"已按并发 %d 换算为全局 %.2f/s", qps, threads, total))
		qps = total
	}

	if cfg.Advanced == nil {
		cfg.Advanced = &AdvancedConfig{}
	}
	if cfg.Advanced.TargetQPS > 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("已有目标速率 %.2f/s，此处的 %.2f/s 被忽略；go-stress 只有一个全局速率",
				cfg.Advanced.TargetQPS, qps))
		return
	}

	cfg.Advanced.TargetQPS = qps

	c.report.addMapped("%s → 定速 %.2f 请求/秒（脚本写的是 %.0f/分钟）", n.tag(), qps, perMinute)
}

// applyHTTPDefaults 记录 HTTP 请求默认值（ConfigTestElement / HttpDefaultsGui）
//
// JMeter 脚本极常把域名、端口、协议统一写在这里，采样器只填 path
// 之前把它判为无法导入，等于让这类脚本的全部采样器都因缺 domain 而失败
func (c *jmxConverter) applyHTTPDefaults(n *jmxNode, cfg *Config) {
	// ConfigTestElement 是个通用标签，HTTP 默认值只是它的一种用法；
	// 靠是否带 HTTPSampler.* 字段来判别，比认 guiclass 更宽容
	hasHTTPFields := false
	for _, name := range []string{
		"HTTPSampler.domain", "HTTPSampler.port", "HTTPSampler.protocol",
		"HTTPSampler.path", "HTTPSampler.response_timeout", "HTTPSampler.connect_timeout",
	} {
		if v, ok := n.prop(name); ok && v != "" {
			hasHTTPFields = true
			break
		}
	}
	if !hasHTTPFields {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"该配置元件没有 HTTP 相关字段，无法判断其作用，已忽略")
		return
	}

	if c.httpDefaults != nil {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"存在多份 HTTP 请求默认值，后者已忽略；go-stress 只保留一份")
		return
	}
	c.httpDefaults = n

	var parts []string
	if v := n.propString("HTTPSampler.protocol", ""); v != "" {
		parts = append(parts, "protocol="+v)
	}
	if v := n.propString("HTTPSampler.domain", ""); v != "" {
		parts = append(parts, "domain="+v)
	}
	if v := n.propString("HTTPSampler.port", ""); v != "" && v != "0" {
		parts = append(parts, "port="+v)
	}

	// 超时登记为候选，由 resolveTimeout 统一取舍
	if d := c.readTimeout(n, "HTTP 请求默认值"); d > 0 {
		parts = append(parts, "timeout="+d.String())
	}

	c.report.addMapped("HTTP 请求默认值「%s」→ %s", n.label(), strings.Join(parts, " "))
}

// uniqueStrings 去重且保持原序
func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
