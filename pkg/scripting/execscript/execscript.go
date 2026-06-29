/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\execscript\execscript.go
 * @Description: 外部进程脚本插件引擎（Python 等语言经 stdin/stdout JSON 行协议接入，核心不引入 cgo）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

/*
协议（其他语言的 runner 按此实现即可接入，参考 python/runner.py）：

	stdin/stdout 每行一个 JSON 对象，UTF-8 编码，一问一答

	go-stress 写入的请求行：

	    {"phase":"request","source":"<脚本源码>","vars":{"k":"v"},
	     "req":{"method":"GET","url":"http://x","headers":{},"body":""},"resp":null}

	phase 为 "request"（请求钩子，req 可改写）、"response"（响应钩子，resp 只读）
	或 "tick"（后台保活钩子，req 与 resp 均为 null），
	响应阶段 resp 为 {"status":200,"headers":{},"body":"...","duration_ms":1.23}，
	此时 req 仍然带上（只读）req / resp 为 null 表示该阶段没有对应对象

	runner 写回的响应行：

	    {"vars":{"k":"v"},"req":{"method":"GET","url":"http://x","headers":{},"body":""},
	     "logs":["..."],"error":""}

	- vars：脚本执行后的最终变量表；字段缺失表示「脚本没改变量」
	- req：可省略/null，表示不改请求；给了就按整份请求写回
	- logs：逐条打到 go-stress 日志（前缀 🪄 exec 脚本:）
	- error：非空表示脚本失败，本条钩子按失败处理

	vars 与 req.headers 的值按 JSON 标量宽松转成字符串（数字、布尔都行），
	动态语言里没加引号的数字不会让整条钩子失败
*/
package execscript

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
)

const (
	// maxLineBytes 单行读写的上限
	//
	// 响应体可能很大（几 MB 的响应也会被脚本塞进变量透传），
	// Scanner 默认 64KB 一行，遇到大响应直接 token too long
	maxLineBytes = 8 << 20
	// closeGrace 关闭时等待插件进程自行退出的时间
	closeGrace = 500 * time.Millisecond
	// logPrefix 脚本日志前缀
	logPrefix = "🪄 exec 脚本:"
)

// Engine 外部进程插件引擎
type Engine struct{}

// Name 引擎名
func (Engine) Name() string { return "exec" }

// Compile 校验脚本
//
// 外部语言的语法只有解释器自己知道，启动阶段无从检查：
// 这里只拦住空脚本，真正的语法/运行时错误由 runner 在首次执行时回传
func (Engine) Compile(scope, source string) (scripting.Program, error) {
	return Compile(scope, source)
}

// NewSession 创建 Worker 运行态
func (Engine) NewSession(opts scripting.SessionOptions) scripting.Session {
	return NewSession(opts)
}

func init() {
	scripting.Register(Engine{})
}

// Program 编译产物
//
// 只带源码与作用域：每次调用都把源码随请求行发给 runner，由它自己 compile + exec
// 好处是 runner 报错用的是脚本语言原生的堆栈与行号，也不用维护第二套编译缓存
type Program struct {
	scope  string
	source string
}

// Source 源码
func (p *Program) Source() string { return p.source }

// Name 编译时的作用域名（用于错误信息）
func (p *Program) Name() string { return p.scope }

// Compile 生成编译产物
func Compile(scope, source string) (*Program, error) {
	if strings.TrimSpace(source) == "" {
		return nil, fmt.Errorf("%s 脚本源码为空", scope)
	}
	return &Program{scope: scope, source: source}, nil
}

// wireRequest 请求行
type wireRequest struct {
	Phase  string            `json:"phase"`
	Source string            `json:"source"`
	Vars   stringMap         `json:"vars"`
	Req    *wireRequestSpec  `json:"req"`
	Resp   *wireResponseSpec `json:"resp"`
}

// wireRequestSpec 脚本可见的请求
type wireRequestSpec struct {
	Method  string    `json:"method"`
	URL     string    `json:"url"`
	Headers stringMap `json:"headers"`
	Body    string    `json:"body"`
}

// wireResponseSpec 脚本可见的响应（只读）
type wireResponseSpec struct {
	Status     int       `json:"status"`
	Headers    stringMap `json:"headers"`
	Body       string    `json:"body"`
	DurationMS float64   `json:"duration_ms"`
}

// wireReply runner 返回的响应行
type wireReply struct {
	Vars  stringMap        `json:"vars"`
	Req   *wireRequestSpec `json:"req"`
	Logs  []string         `json:"logs"`
	Error string           `json:"error"`
}

// stringMap 宽松字符串表
//
// 脚本语言是动态类型，runner 里写 vars["count"] = 1 或 headers["X"] = true 很常见；
// 这里把 JSON 标量统一转成字符串，免得一个没加引号的数字让整条钩子失败
type stringMap map[string]string

// UnmarshalJSON 接受任意 JSON 对象，值按标量转字符串
//
// 字段出现即视为「有值」：空对象解码成空表（脚本清空了变量表），
// 字段缺失才是 nil（脚本没动变量表），两者语义不同，必须区分
func (m *stringMap) UnmarshalJSON(data []byte) error {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		out[key] = scalarString(value)
	}
	*m = out
	return nil
}

// scalarString 把 JSON 标量转成变量表里的字符串
func scalarString(value any) string {
	switch val := value.(type) {
	case string:
		return val
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	default:
		// 数组/对象在变量表里只能是文本，退化成 JSON 文本，脚本要解析也有据可依
		if payload, err := json.Marshal(val); err == nil {
			return string(payload)
		}
		return fmt.Sprint(val)
	}
}

// newWireRequest 构造一次调用的请求行
//
// vars 先铺静态变量、再铺调用方变量（后者覆盖同名项），与 Lua 引擎一致：
// 脚本读到的是一张合并表，写回时只落到调用方变量表
func newWireRequest(program *Program, statics, vars map[string]string,
	req *scripting.Request, resp *scripting.Response, phase scripting.Phase) *wireRequest {
	msg := &wireRequest{
		Phase:  string(phase),
		Source: program.source,
		Vars:   make(stringMap, len(statics)+len(vars)),
	}
	for k, v := range statics {
		msg.Vars[k] = v
	}
	for k, v := range vars {
		msg.Vars[k] = v
	}
	if req != nil {
		msg.Req = &wireRequestSpec{
			Method:  req.Method,
			URL:     req.URL,
			Body:    req.Body,
			Headers: stringMap(req.Headers),
		}
	}
	if resp != nil {
		msg.Resp = &wireResponseSpec{
			Status:     resp.StatusCode,
			Headers:    stringMap(resp.Headers),
			Body:       resp.Body,
			DurationMS: float64(resp.Duration) / float64(time.Millisecond),
		}
	}
	return msg
}

// encodeRequestLine 把请求行编码成一行 JSON（含行尾换行）
func encodeRequestLine(msg *wireRequest) ([]byte, error) {
	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("编码脚本请求行失败: %w", err)
	}
	// 必须补换行：runner 是按行读的
	return append(payload, '\n'), nil
}

// decodeReply 解析 runner 返回的一行 JSON
func decodeReply(line []byte) (*wireReply, error) {
	var reply wireReply
	if err := json.Unmarshal(line, &reply); err != nil {
		return nil, fmt.Errorf("脚本插件返回非法 JSON: %w", err)
	}
	return &reply, nil
}

// Session 单个 Worker 的插件进程
//
// 一个 Worker 同一时刻只跑一条请求，但超时看门狗与管道读写在不同 goroutine 上，
// 因此用互斥锁把一整轮调用串起来：一个 Session 一个进程，进程绝不复用给并行的两条请求
type Session struct {
	mu sync.Mutex

	log     logger.ILogger
	statics map[string]string
	command []string
	env     []string

	// 以下字段只在持有 mu 时读写（读写管道的 goroutine 由 Run 等待收尾）
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   io.ReadCloser
	scanner  *bufio.Scanner
	waitDone chan struct{}
}

// NewSession 创建运行态
//
// 进程懒启动：多数压测没有脚本，为每个 Worker 预先拉起一个解释器纯属浪费
func NewSession(opts scripting.SessionOptions) *Session {
	return &Session{
		log:     opts.Logger,
		statics: opts.Statics,
		command: opts.Command,
		env:     buildEnv(opts.Env),
	}
}

// buildEnv 继承宿主环境变量，再叠加配置里的附加变量
func buildEnv(extra map[string]string) []string {
	env := os.Environ()
	if len(extra) == 0 {
		return env
	}
	// 同名变量以配置为准：先剔除继承来的同名项，避免子进程读到旧值
	for name := range extra {
		prefix := name + "="
		kept := env[:0]
		for _, kv := range env {
			if !strings.HasPrefix(kv, prefix) {
				kept = append(kept, kv)
			}
		}
		env = kept
	}
	for name, value := range extra {
		env = append(env, name+"="+value)
	}
	return env
}

// Close 释放运行态（幂等，重复调用无副作用）
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

// Run 执行一次钩子：resp 为 nil 表示请求阶段
func (s *Session) Run(ctx context.Context, program scripting.Program, timeout time.Duration,
	vars map[string]string, req *scripting.Request, resp *scripting.Response) error {
	phase := scripting.PhaseRequest
	if resp != nil {
		phase = scripting.PhaseResponse
	}
	return s.call(ctx, program, timeout, vars, req, resp, phase)
}

// Tick 执行一次后台保活脚本：不挂任何请求，req / resp 均为 null
//
// 外部进程（Python 等）本来就能自己发网络请求，因此协议里不需要额外的
// HTTP 通道：runner 收到 phase=tick 后照常执行脚本即可
func (s *Session) Tick(ctx context.Context, program scripting.Program, timeout time.Duration,
	vars map[string]string) error {
	return s.call(ctx, program, timeout, vars, nil, nil, scripting.PhaseTick)
}

// call 执行一轮「写一行、读一行」
func (s *Session) call(ctx context.Context, program scripting.Program, timeout time.Duration,
	vars map[string]string, req *scripting.Request, resp *scripting.Response, phase scripting.Phase) error {
	hook, ok := program.(*Program)
	if !ok || hook == nil {
		return errors.New("exec 引擎收到无效的编译产物")
	}
	if s == nil {
		return errors.New("exec 运行态不可用")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureProcessLocked(); err != nil {
		return err
	}
	line, err := encodeRequestLine(newWireRequest(hook, s.statics, vars, req, resp, phase))
	if err != nil {
		return err
	}
	proc := s.cmd.Process
	if proc == nil {
		s.stopLocked()
		return errors.New("exec 插件进程状态异常（无进程句柄）")
	}

	// 读写放到独立 goroutine：主协程才能同时盯着超时与 ctx 取消，
	// 否则一条卡住的脚本会把 Worker 永远挂在一次 Read 上
	done := make(chan runResult, 1)
	go func() {
		reply, err := s.roundTrip(line)
		done <- runResult{reply: reply, err: err}
	}()

	runCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	select {
	case res := <-done:
		if res.err != nil {
			// 管道异常说明进程状态已不可信：清空后下次调用自动重启
			s.stopLocked()
			return fmt.Errorf("exec 脚本 [%s] 通信失败: %w", hook.scope, res.err)
		}
		return s.applyReply(hook, res.reply, vars, req)
	case <-runCtx.Done():
		// 杀掉进程，阻塞中的读写立刻返回；必须等 goroutine 退出再清状态，
		// 否则它可能碰到下一轮刚重启的进程
		_ = proc.Kill()
		<-done
		s.stopLocked()
		return fmt.Errorf("exec 脚本 [%s] 执行超时或已取消（%s 内未返回，已终止插件进程）: %w",
			hook.scope, timeout, runCtx.Err())
	}
}

// runResult 一轮读写的产物
type runResult struct {
	reply *wireReply
	err   error
}

// roundTrip 写入一行请求并读回一行响应
func (s *Session) roundTrip(payload []byte) (*wireReply, error) {
	if s.stdin == nil || s.scanner == nil {
		return nil, errors.New("插件进程状态不可用")
	}
	if _, err := s.stdin.Write(payload); err != nil {
		return nil, fmt.Errorf("写入插件进程失败: %w", err)
	}
	if !s.scanner.Scan() {
		if err := s.scanner.Err(); err != nil {
			return nil, fmt.Errorf("读取插件进程输出失败: %w", err)
		}
		// stdout EOF：runner 自己退出了（崩溃、缺依赖、协议没实现）
		return nil, errors.New("插件进程已退出（stdout 关闭）")
	}
	return decodeReply(s.scanner.Bytes())
}

// applyReply 把 runner 的结果落到调用方对象上
func (s *Session) applyReply(program *Program, reply *wireReply, vars map[string]string,
	req *scripting.Request) error {
	for _, line := range reply.Logs {
		s.logInfo("%s %s", logPrefix, line)
	}
	if reply.Error != "" {
		return fmt.Errorf("exec 脚本 [%s] 执行失败: %s", program.scope, reply.Error)
	}
	applyVars(reply.Vars, vars, s.statics)
	if req != nil && reply.Req != nil {
		applyRequest(reply.Req, req)
	}
	return nil
}

// applyVars 把 runner 返回的变量表同步回调用方
//
// 语义与 Lua 引擎一致：runner 返回的就是最终变量表，先清空再回填
// 两点例外：
//   - 缺失（nil）表示脚本没动变量表，整体跳过
//   - 静态变量原样返回的跳过，避免每请求把一份配置复制进变量表
func applyVars(reply stringMap, vars, statics map[string]string) {
	if vars == nil || reply == nil {
		return
	}
	clear(vars)
	for key, value := range reply {
		if seed, ok := statics[key]; ok && seed == value {
			continue
		}
		vars[key] = value
	}
}

// applyRequest 把脚本改写后的请求写回 Go 结构
func applyRequest(src *wireRequestSpec, req *scripting.Request) {
	req.Method = src.Method
	req.URL = src.URL
	req.Body = src.Body
	// headers 缺失（null）表示脚本没碰请求头，保留原表；给了就整表替换
	if src.Headers != nil {
		req.Headers = map[string]string(src.Headers)
	}
}

// ensureProcessLocked 懒启动插件进程
func (s *Session) ensureProcessLocked() error {
	if s.cmd != nil {
		return nil
	}
	if len(s.command) == 0 {
		return errors.New(`exec 引擎缺少启动命令，请在配置里设置 script.exec.command（如 ["python3", "runner.py"]）`)
	}

	cmd := exec.Command(s.command[0], s.command[1:]...)
	cmd.Env = s.env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("创建插件进程 stdin 管道失败: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("创建插件进程 stdout 管道失败: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("创建插件进程 stderr 管道失败: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动脚本插件进程失败（%s）: %w", strings.Join(s.command, " "), err)
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)

	waitDone := make(chan struct{})
	go func() {
		// 只用 Process.Wait 回收进程，不走 cmd.Wait：后者会顺手关闭 stdout 管道，
		// 与读取方竞争，进程退出时的最后一行响应可能被截断
		_, _ = cmd.Process.Wait()
		close(waitDone)
	}()
	go s.forwardStderr(stderr)

	s.cmd, s.stdin, s.stdout, s.scanner, s.waitDone = cmd, stdin, stdout, scanner, waitDone
	return nil
}

// forwardStderr 逐行转发插件进程的错误输出
//
// 走 Debug 级别：runner 里 print 到 stderr 的调试信息不该混进压测主日志
func (s *Session) forwardStderr(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 4*1024), 64*1024)
	for scanner.Scan() {
		s.logDebug("exec 插件 stderr: %s", scanner.Text())
	}
}

// stopLocked 关闭管道并等待进程退出，然后清空全部进程状态
//
// 先关 stdin 让 runner 读到 EOF 自己收尾，超时未退再 Kill：
// 给 runner 机会刷完日志、关掉自己的资源
func (s *Session) stopLocked() {
	cmd, stdin, stdout, waitDone := s.cmd, s.stdin, s.stdout, s.waitDone
	s.cmd, s.stdin, s.stdout, s.scanner, s.waitDone = nil, nil, nil, nil, nil

	if stdin != nil {
		_ = stdin.Close()
	}
	if waitDone != nil {
		select {
		case <-waitDone:
		case <-time.After(closeGrace):
			if cmd != nil && cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			<-waitDone
		}
	}
	if stdout != nil {
		_ = stdout.Close()
	}
}

// logInfo 输出一条脚本日志（Logger 未注入时静默）
func (s *Session) logInfo(format string, args ...any) {
	if s.log == nil {
		return
	}
	s.log.Infof(format, args...)
}

// logDebug 输出一条调试日志（Logger 未注入时静默）
func (s *Session) logDebug(format string, args ...any) {
	if s.log == nil {
		return
	}
	s.log.Debugf(format, args...)
}
