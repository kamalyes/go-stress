/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\config\mqtt.go
 * @Description: MQTT 协议配置（设备发布压测）：broker、会话、QoS 与安全护栏
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// MQTTConfig MQTT 协议（设备发布压测）配置
//
// 协议定位：每个并发用户就是一台设备，各自持有一条 MQTT 连接，按请求体发布消息；
// 并发数即在线连接数，耗时口径为发布到 broker 确认（QoS 0 为写出，QoS 1 为 PUBACK，QoS 2 为 PUBCOMP）
type MQTTConfig struct {
	// Broker 地址：tcp:// / mqtt:// 明文，ssl:// / tls:// / mqtts:// 加密，ws:// / wss:// 走 WebSocket；支持 ${ENV}
	Broker         string `json:"broker" yaml:"broker"`
	ClientIDPrefix string `json:"client_id_prefix,omitempty" yaml:"client_id_prefix,omitempty"` // 客户端 ID 前缀，实际 ID 追加进程标识与序号保证唯一
	Username       string `json:"username,omitempty" yaml:"username,omitempty"`                 // 用户名，支持 ${ENV}
	Password       string `json:"password,omitempty" yaml:"password,omitempty"`                 // 密码，支持 ${ENV}
	Topic          string `json:"topic,omitempty" yaml:"topic,omitempty"`                       // 默认发布 topic，等价于顶层 topic

	QoS    int  `json:"qos,omitempty" yaml:"qos,omitempty"`       // 0 / 1 / 2
	Retain bool `json:"retain,omitempty" yaml:"retain,omitempty"` // 保留消息：broker 会为每个 topic 存最后一条，压测时慎用

	// PersistentSession 断线重连后保留订阅与未确认消息（clean_session=false）；默认每次全新会话
	PersistentSession bool          `json:"persistent_session,omitempty" yaml:"persistent_session,omitempty"`
	KeepAlive         time.Duration `json:"keep_alive,omitempty" yaml:"keep_alive,omitempty"`           // 心跳间隔，0 取 30s
	ConnectTimeout    time.Duration `json:"connect_timeout,omitempty" yaml:"connect_timeout,omitempty"` // 建连超时，0 取 10s
	TLS               *TLSConfig    `json:"tls,omitempty" yaml:"tls,omitempty"`                         // 证书配置；broker 用 ssl:// 等加密地址时生效

	// AllowedTopics 发布白名单：配置后只允许往列表内的 topic 发，防止模板渲染出意料之外的 topic
	AllowedTopics []string `json:"allowed_topics,omitempty" yaml:"allowed_topics,omitempty"`

	// DryRun 只渲染与校验 topic，不真正连接与发布
	DryRun bool `json:"dry_run,omitempty" yaml:"dry_run,omitempty"`
}

// mqttSchemes broker 地址允许的协议头
var mqttSchemes = map[string]bool{
	"tcp": true, "mqtt": true, "ssl": true, "tls": true, "mqtts": true, "ws": true, "wss": true,
}

// MQTTSecureScheme 判断 broker 协议头是否加密
func MQTTSecureScheme(scheme string) bool {
	switch strings.ToLower(scheme) {
	case "ssl", "tls", "mqtts", "wss":
		return true
	}
	return false
}

// Validate 校验 MQTT 协议配置
func (c *MQTTConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("mqtt 配置不能为空")
	}
	broker := strings.TrimSpace(c.Broker)
	if broker == "" {
		return fmt.Errorf("mqtt.broker 不能为空")
	}
	// ${ENV} 在运行时才展开，这里只校验写死的地址
	if !strings.Contains(broker, "${") {
		u, err := url.Parse(broker)
		if err != nil || u.Host == "" {
			return fmt.Errorf("mqtt.broker 应形如 tcp://host:1883，实际 %q", broker)
		}
		if !mqttSchemes[strings.ToLower(u.Scheme)] {
			return fmt.Errorf("mqtt.broker 协议头只支持 tcp/mqtt/ssl/tls/mqtts/ws/wss，实际 %q", u.Scheme)
		}
	}
	if c.QoS < 0 || c.QoS > 2 {
		return fmt.Errorf("mqtt.qos 只能是 0、1、2，实际 %d", c.QoS)
	}
	if c.KeepAlive < 0 {
		return fmt.Errorf("mqtt.keep_alive 不能为负数: %v", c.KeepAlive)
	}
	if c.ConnectTimeout < 0 {
		return fmt.Errorf("mqtt.connect_timeout 不能为负数: %v", c.ConnectTimeout)
	}
	if topic := strings.TrimSpace(c.Topic); topic != "" && !strings.Contains(topic, "{{") {
		if err := ValidateMQTTPublishTopic(topic); err != nil {
			return err
		}
	}
	return nil
}

// TopicAllowed 判断 topic 是否在发布白名单内（未配置白名单时全部放行）
func (c *MQTTConfig) TopicAllowed(topic string) bool {
	if c == nil || len(c.AllowedTopics) == 0 {
		return true
	}
	for _, item := range c.AllowedTopics {
		if strings.TrimSpace(item) == topic {
			return true
		}
	}
	return false
}

// ValidateMQTTPublishTopic 校验发布用 topic：非空、不含通配符与空字符
//
// + 与 # 只能用于订阅，发布时带上会被 broker 直接断开连接，提前报错比看一堆断线好排查
func ValidateMQTTPublishTopic(topic string) error {
	if topic == "" {
		return fmt.Errorf("mqtt topic 不能为空")
	}
	if strings.ContainsAny(topic, "+#") {
		return fmt.Errorf("mqtt 发布 topic 不能包含通配符 + 或 #: %q", topic)
	}
	if strings.ContainsRune(topic, 0) {
		return fmt.Errorf("mqtt topic 不能包含空字符")
	}
	if len(topic) > 65535 {
		return fmt.Errorf("mqtt topic 超过 65535 字节")
	}
	return nil
}
