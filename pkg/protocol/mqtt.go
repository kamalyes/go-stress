/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\protocol\mqtt.go
 * @Description: MQTT 协议客户端实现（设备发布压测：每个并发用户一条连接 / QoS 确认计时 / topic 护栏）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/kamalyes/go-stress/internal/config"
)

const (
	defaultMQTTClientIDPrefix   = "go-stress"
	defaultMQTTKeepAlive        = 30 * time.Second
	defaultMQTTConnectTimeout   = 10 * time.Second
	defaultMQTTDisconnectWaitMs = 250
)

var (
	// mqttProcessToken 进程级随机标识：分布式下各节点用同一份配置，
	// 只靠序号会撞客户端 ID，broker 会把先连上的那条踢下线
	mqttProcessToken = newMQTTProcessToken()
	// mqttClientSeq 进程内客户端序号
	mqttClientSeq atomic.Uint64
)

func newMQTTProcessToken() string {
	buf := make([]byte, 3)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano()%0xffffff, 16)
	}
	return hex.EncodeToString(buf)
}

// MQTTClient MQTT 协议客户端（发布者）
//
// 与 Kafka / Redis 共享一个客户端不同，这里每个 Worker 各持一条连接：
// MQTT 压测的对象是「海量设备同时在线」，并发数就是 broker 上的连接数
type MQTTClient struct {
	config *config.Config
	mqtt   *config.MQTTConfig
	dryRun bool

	broker   string
	clientID string

	// mu 保护连接状态
	mu         sync.Mutex
	client     mqtt.Client
	connectErr error // 最近一次建连失败的原因，由下一次 Send 记成失败请求
}

// NewMQTTClient 创建 MQTT 客户端
func NewMQTTClient(cfg *config.Config) (Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	if cfg.MQTT == nil {
		return nil, fmt.Errorf("mqtt 配置不能为空")
	}
	if err := cfg.MQTT.Validate(); err != nil {
		return nil, err
	}
	broker, err := config.ExpandEnv(strings.TrimSpace(cfg.MQTT.Broker))
	if err != nil {
		return nil, fmt.Errorf("mqtt.broker 解析失败: %w", err)
	}
	prefix := strings.TrimSpace(cfg.MQTT.ClientIDPrefix)
	if prefix == "" {
		prefix = defaultMQTTClientIDPrefix
	}
	return &MQTTClient{
		config:   cfg,
		mqtt:     cfg.MQTT,
		dryRun:   cfg.MQTT.DryRun,
		broker:   broker,
		clientID: fmt.Sprintf("%s-%s-%d", prefix, mqttProcessToken, mqttClientSeq.Add(1)),
	}, nil
}

// Connect 建立连接
//
// 建连失败不返回错误：Worker 拿到错误会直接退出，失败只留在日志里，报告却看不到；
// 这里把原因记下来，由下一次 Send 记成一条失败请求并重试建连，连接风暴时的失败率才算得准
func (c *MQTTClient) Connect(ctx context.Context) error {
	if c.dryRun {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, _ = c.ensureConnectedLocked(ctx)
	return nil
}

// Send 发布一条消息
//
// 请求体即消息内容，topic 取渲染后的 req.Topic（为空时退回 mqtt.topic）；
// 耗时为发布到 broker 确认：QoS 0 写出即完成，QoS 1 等 PUBACK，QoS 2 等 PUBCOMP
func (c *MQTTClient) Send(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	if req == nil {
		req = &Request{}
	}
	topic := strings.TrimSpace(req.Topic)
	if topic == "" {
		topic = strings.TrimSpace(c.mqtt.Topic)
	}
	if err := config.ValidateMQTTPublishTopic(topic); err != nil {
		return c.errorResponse(req, topic, err, start), err
	}
	if !c.mqtt.TopicAllowed(topic) {
		err := fmt.Errorf("topic %q 不在 mqtt.allowed_topics 白名单内", topic)
		return c.errorResponse(req, topic, err, start), err
	}
	if c.dryRun {
		return c.successResponse(req, topic, false, start), nil
	}

	c.mu.Lock()
	client, reconnected := c.ensureConnectedLocked(ctx)
	err := c.connectErr
	c.mu.Unlock()
	if client == nil {
		return c.errorResponse(req, topic, err, start), err
	}

	token := client.Publish(topic, byte(c.mqtt.QoS), c.mqtt.Retain, []byte(req.Body))
	if err := c.waitToken(ctx, token); err != nil {
		return c.errorResponse(req, topic, err, start), err
	}
	return c.successResponse(req, topic, reconnected, start), nil
}

// waitToken 等待发布确认：受请求上下文与 config.timeout 双重约束
func (c *MQTTClient) waitToken(ctx context.Context, token mqtt.Token) error {
	var timeout <-chan time.Time
	if c.config.Timeout > 0 {
		timer := time.NewTimer(c.config.Timeout)
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case <-token.Done():
		return token.Error()
	case <-ctx.Done():
		return ctx.Err()
	case <-timeout:
		return fmt.Errorf("等待 broker 确认超时（%s，QoS %d）", c.config.Timeout, c.mqtt.QoS)
	}
}

// ensureConnectedLocked 拿到可用连接；断开时重连，返回是否刚建立了新连接
//
// 调用方持有 c.mu
func (c *MQTTClient) ensureConnectedLocked(ctx context.Context) (mqtt.Client, bool) {
	if c.client != nil && c.client.IsConnectionOpen() {
		return c.client, false
	}
	if c.client != nil {
		c.client.Disconnect(0)
		c.client = nil
	}
	opts, err := c.clientOptions()
	if err != nil {
		c.connectErr = err
		return nil, false
	}
	client := mqtt.NewClient(opts)
	token := client.Connect()
	timeout := opts.ConnectTimeout
	var waitErr error
	select {
	case <-token.Done():
		waitErr = token.Error()
	case <-ctx.Done():
		waitErr = ctx.Err()
	case <-time.After(timeout + time.Second):
		waitErr = fmt.Errorf("建连超时（%s）", timeout)
	}
	if waitErr != nil {
		client.Disconnect(0)
		c.connectErr = fmt.Errorf("连接 MQTT broker 失败: %w", waitErr)
		return nil, false
	}
	c.client = client
	c.connectErr = nil
	return client, true
}

// clientOptions 按配置组装 paho 连接参数
func (c *MQTTClient) clientOptions() (*mqtt.ClientOptions, error) {
	mc := c.mqtt
	u, err := url.Parse(c.broker)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("mqtt.broker 应形如 tcp://host:1883，实际 %q", c.broker)
	}
	username, err := config.ExpandEnv(mc.Username)
	if err != nil {
		return nil, fmt.Errorf("mqtt.username 解析失败: %w", err)
	}
	password, err := config.ExpandEnv(mc.Password)
	if err != nil {
		return nil, fmt.Errorf("mqtt.password 解析失败: %w", err)
	}

	keepAlive := mc.KeepAlive
	if keepAlive <= 0 {
		keepAlive = defaultMQTTKeepAlive
	}
	connectTimeout := mc.ConnectTimeout
	if connectTimeout <= 0 {
		connectTimeout = defaultMQTTConnectTimeout
	}

	opts := mqtt.NewClientOptions().
		AddBroker(c.broker).
		SetClientID(c.clientID).
		SetUsername(username).
		SetPassword(password).
		SetCleanSession(!mc.PersistentSession).
		SetKeepAlive(keepAlive).
		SetConnectTimeout(connectTimeout).
		// 断线由 Send 重连并记成失败：交给库自动重连，断线期间的发布会排队，失败率与耗时都会失真
		SetAutoReconnect(false).
		SetConnectRetry(false).
		// 消息回调顺序与发布无关，关掉可避免一个慢回调拖住整条连接
		SetOrderMatters(false)

	if config.MQTTSecureScheme(u.Scheme) || (mc.TLS != nil && mc.TLS.Enabled) {
		tlsSettings := mc.TLS
		if tlsSettings == nil {
			tlsSettings = &config.TLSConfig{}
		}
		tlsCfg, err := buildTLSConfig(tlsSettings)
		if err != nil {
			return nil, err
		}
		opts.SetTLSConfig(tlsCfg)
	}
	return opts, nil
}

// Close 断开连接
//
// 不置永久关闭标记：Worker 结束后客户端会归还池中复用，下次 Connect/Send 时重新建连
func (c *MQTTClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		c.client.Disconnect(defaultMQTTDisconnectWaitMs)
		c.client = nil
	}
	c.connectErr = nil
	return nil
}

// Type 返回协议类型
func (c *MQTTClient) Type() ProtocolType {
	return ProtocolMQTT
}

func (c *MQTTClient) requestURL(topic string) string {
	return strings.TrimRight(c.broker, "/") + "/" + strings.TrimLeft(topic, "/")
}

func (c *MQTTClient) successResponse(req *Request, topic string, reconnected bool, start time.Time) *Response {
	headers := map[string]string{
		"X-MQTT-Topic":     topic,
		"X-MQTT-QoS":       strconv.Itoa(c.mqtt.QoS),
		"X-MQTT-Client-ID": c.clientID,
	}
	if reconnected {
		headers["X-MQTT-Reconnected"] = "true"
	}
	return &Response{
		StatusCode:     200,
		Headers:        headers,
		Body:           []byte{},
		Duration:       time.Since(start),
		RequestURL:     c.requestURL(topic),
		RequestMethod:  "PUBLISH",
		RequestHeaders: req.Headers,
		RequestBody:    req.Body,
	}
}

func (c *MQTTClient) errorResponse(req *Request, topic string, err error, start time.Time) *Response {
	return &Response{
		StatusCode:     0,
		Headers:        map[string]string{"X-MQTT-Topic": topic, "X-MQTT-Client-ID": c.clientID},
		Duration:       time.Since(start),
		Error:          err,
		RequestURL:     c.requestURL(topic),
		RequestMethod:  "PUBLISH",
		RequestHeaders: req.Headers,
		RequestBody:    req.Body,
	}
}
