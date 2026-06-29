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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
)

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

// ===== 小工具 =====
