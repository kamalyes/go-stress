/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\convert_protocols.go
 * @Description: 各协议请求配置的转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
)

func httpFromConfig(c *config.HTTPConfig, presence parsePresence) *consolepb.FlowHTTPConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowHTTPConfig{
		Http2:           c.HTTP2,
		MaxConnsPerHost: int32(c.MaxConnsPerHost),
		MaxIdleConns:    int32(c.MaxIdleConns),
		IdleConnTimeout: durOrNil(c.IdleConnTimeout),
		Network:         networkFromConfig(c.Network),
		Tls:             tlsFromConfig(c.TLS),
		Cache:           httpCacheFromConfig(c.Cache),
	}
	if presence.httpKeepAlive {
		v := c.KeepAlive
		out.Keepalive = &v
	}
	if presence.httpFollowRedirects {
		v := c.FollowRedirects
		out.FollowRedirects = &v
	}
	return out
}

func httpToConfig(c *consolepb.FlowHTTPConfig) *config.HTTPConfig {
	if c == nil {
		return nil
	}
	return &config.HTTPConfig{
		HTTP2:           c.GetHttp2(),
		KeepAlive:       c.GetKeepalive(),
		FollowRedirects: c.GetFollowRedirects(),
		MaxConnsPerHost: int(c.GetMaxConnsPerHost()),
		MaxIdleConns:    int(c.GetMaxIdleConns()),
		IdleConnTimeout: durOf(c.GetIdleConnTimeout()),
		Network:         networkToConfig(c.GetNetwork()),
		TLS:             tlsToConfig(c.GetTls()),
		Cache:           httpCacheToConfig(c.GetCache()),
	}
}

func httpCacheFromConfig(c *config.HTTPCacheConfig) *consolepb.FlowHTTPCacheConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowHTTPCacheConfig{
		AlwaysRevalidate:   c.AlwaysRevalidate,
		ClearEachIteration: c.ClearEachIteration,
		MaxEntries:         int32(c.MaxEntries),
	}
}

func httpCacheToConfig(c *consolepb.FlowHTTPCacheConfig) *config.HTTPCacheConfig {
	if c == nil {
		return nil
	}
	return &config.HTTPCacheConfig{
		AlwaysRevalidate:   c.GetAlwaysRevalidate(),
		ClearEachIteration: c.GetClearEachIteration(),
		MaxEntries:         int(c.GetMaxEntries()),
	}
}

func networkFromConfig(n *config.NetworkConfig) *consolepb.FlowNetworkConfig {
	if n == nil {
		return nil
	}
	return &consolepb.FlowNetworkConfig{
		SourceIps:    append([]string(nil), n.SourceIPs...),
		Profile:      n.Profile,
		DownloadKbps: int32(n.DownloadKbps),
		UploadKbps:   int32(n.UploadKbps),
		Latency:      durOrNil(n.Latency),
	}
}

func networkToConfig(n *consolepb.FlowNetworkConfig) *config.NetworkConfig {
	if n == nil {
		return nil
	}
	return &config.NetworkConfig{
		SourceIPs:    append([]string(nil), n.GetSourceIps()...),
		Profile:      n.GetProfile(),
		DownloadKbps: int(n.GetDownloadKbps()),
		UploadKbps:   int(n.GetUploadKbps()),
		Latency:      durOf(n.GetLatency()),
	}
}

func tlsFromConfig(c *config.TLSConfig) *consolepb.FlowTLSConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowTLSConfig{
		Enabled:            c.Enabled,
		CertFile:           c.CertFile,
		KeyFile:            c.KeyFile,
		CaFile:             c.CAFile,
		InsecureSkipVerify: c.InsecureSkipVerify,
	}
}

func tlsToConfig(c *consolepb.FlowTLSConfig) *config.TLSConfig {
	if c == nil {
		return nil
	}
	return &config.TLSConfig{
		Enabled:            c.GetEnabled(),
		CertFile:           c.GetCertFile(),
		KeyFile:            c.GetKeyFile(),
		CAFile:             c.GetCaFile(),
		InsecureSkipVerify: c.GetInsecureSkipVerify(),
	}
}

func grpcStreamFromConfig(c *config.GRPCStreamConfig) *consolepb.FlowGRPCStreamConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowGRPCStreamConfig{
		Messages: int32(c.Messages),
		Interval: durOrNil(c.Interval),
	}
}

func grpcStreamToConfig(c *consolepb.FlowGRPCStreamConfig) *config.GRPCStreamConfig {
	if c == nil {
		return nil
	}
	return &config.GRPCStreamConfig{
		Messages: int(c.GetMessages()),
		Interval: durOf(c.GetInterval()),
	}
}

func grpcFromConfig(c *config.GRPCConfig) *consolepb.FlowGRPCConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowGRPCConfig{
		UseReflection: c.UseReflection,
		Service:       c.Service,
		Method:        c.Method,
		ProtoFile:     c.ProtoFile,
		Metadata:      copyStringMap(c.Metadata),
		Tls:           tlsFromConfig(c.TLS),
		Codec:         c.Codec,
		Stream:        grpcStreamFromConfig(c.Stream),
	}
}

func grpcToConfig(c *consolepb.FlowGRPCConfig) *config.GRPCConfig {
	if c == nil {
		return nil
	}
	return &config.GRPCConfig{
		UseReflection: c.GetUseReflection(),
		Service:       c.GetService(),
		Method:        c.GetMethod(),
		ProtoFile:     c.GetProtoFile(),
		Metadata:      copyStringMap(c.GetMetadata()),
		TLS:           tlsToConfig(c.GetTls()),
		Codec:         c.GetCodec(),
		Stream:        grpcStreamToConfig(c.GetStream()),
	}
}

func wsFromConfig(c *config.WebSocketConfig) *consolepb.FlowWebSocketConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowWebSocketConfig{
		PingInterval: durOrNil(c.PingInterval),
		PingTimeout:  durOrNil(c.PingTimeout),
	}
}

func wsToConfig(c *consolepb.FlowWebSocketConfig) *config.WebSocketConfig {
	if c == nil {
		return nil
	}
	return &config.WebSocketConfig{
		PingInterval: durOf(c.GetPingInterval()),
		PingTimeout:  durOf(c.GetPingTimeout()),
	}
}

func kafkaFromConfig(c *config.KafkaConfig) *consolepb.FlowKafkaConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowKafkaConfig{
		Brokers:            append([]string(nil), c.Brokers...),
		DialHosts:          copyStringMap(c.DialHosts),
		ClientId:           c.ClientID,
		Tls:                tlsFromConfig(c.TLS),
		SaslMechanism:      c.SASLMechanism,
		Username:           c.Username,
		Password:           c.Password,
		Topic:              c.Topic,
		Key:                c.Key,
		Codec:              c.Codec,
		ProtoFile:          c.ProtoFile,
		MessageType:        c.MessageType,
		Compression:        c.Compression,
		Acks:               c.Acks,
		Idempotent:         copyBoolPtr(c.Idempotent),
		Linger:             durOrNil(c.Linger),
		BatchBytes:         c.BatchBytes,
		MaxBufferedRecords: int32(c.MaxBufferedRecords),
		Partitioner:        c.Partitioner,
		HotKeyRatio:        c.HotKeyRatio,
		HotKeys:            append([]string(nil), c.HotKeys...),
		AllowedTopics:      append([]string(nil), c.AllowedTopics...),
		DryRun:             c.DryRun,
	}
}

func kafkaToConfig(c *consolepb.FlowKafkaConfig) *config.KafkaConfig {
	if c == nil {
		return nil
	}
	return &config.KafkaConfig{
		Brokers:            append([]string(nil), c.GetBrokers()...),
		DialHosts:          copyStringMap(c.GetDialHosts()),
		ClientID:           c.GetClientId(),
		TLS:                tlsToConfig(c.GetTls()),
		SASLMechanism:      c.GetSaslMechanism(),
		Username:           c.GetUsername(),
		Password:           c.GetPassword(),
		Topic:              c.GetTopic(),
		Key:                c.GetKey(),
		Codec:              c.GetCodec(),
		ProtoFile:          c.GetProtoFile(),
		MessageType:        c.GetMessageType(),
		Compression:        c.GetCompression(),
		Acks:               c.GetAcks(),
		Idempotent:         copyBoolPtr(c.Idempotent),
		Linger:             durOf(c.GetLinger()),
		BatchBytes:         c.GetBatchBytes(),
		MaxBufferedRecords: int(c.GetMaxBufferedRecords()),
		Partitioner:        c.GetPartitioner(),
		HotKeyRatio:        c.GetHotKeyRatio(),
		HotKeys:            append([]string(nil), c.GetHotKeys()...),
		AllowedTopics:      append([]string(nil), c.GetAllowedTopics()...),
		DryRun:             c.GetDryRun(),
	}
}

func redisFromConfig(c *config.RedisConfig) *consolepb.FlowRedisConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowRedisConfig{
		Addr:         c.Addr,
		Username:     c.Username,
		Password:     c.Password,
		Db:           int32(c.DB),
		ClientName:   c.ClientName,
		Tls:          tlsFromConfig(c.TLS),
		PoolSize:     int32(c.PoolSize),
		MinIdleConns: int32(c.MinIdleConns),
		DialTimeout:  durOrNil(c.DialTimeout),
		ReadTimeout:  durOrNil(c.ReadTimeout),
		WriteTimeout: durOrNil(c.WriteTimeout),
		MaxRetries:   int32(c.MaxRetries),
		DryRun:       c.DryRun,
	}
}

func redisToConfig(c *consolepb.FlowRedisConfig) *config.RedisConfig {
	if c == nil {
		return nil
	}
	return &config.RedisConfig{
		Addr:         c.GetAddr(),
		Username:     c.GetUsername(),
		Password:     c.GetPassword(),
		DB:           int(c.GetDb()),
		ClientName:   c.GetClientName(),
		TLS:          tlsToConfig(c.GetTls()),
		PoolSize:     int(c.GetPoolSize()),
		MinIdleConns: int(c.GetMinIdleConns()),
		DialTimeout:  durOf(c.GetDialTimeout()),
		ReadTimeout:  durOf(c.GetReadTimeout()),
		WriteTimeout: durOf(c.GetWriteTimeout()),
		MaxRetries:   int(c.GetMaxRetries()),
		DryRun:       c.GetDryRun(),
	}
}

func mqttFromConfig(c *config.MQTTConfig) *consolepb.FlowMQTTConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowMQTTConfig{
		Broker:            c.Broker,
		ClientIdPrefix:    c.ClientIDPrefix,
		Username:          c.Username,
		Password:          c.Password,
		Topic:             c.Topic,
		Qos:               int32(c.QoS),
		Retain:            c.Retain,
		PersistentSession: c.PersistentSession,
		KeepAlive:         durOrNil(c.KeepAlive),
		ConnectTimeout:    durOrNil(c.ConnectTimeout),
		Tls:               tlsFromConfig(c.TLS),
		AllowedTopics:     append([]string(nil), c.AllowedTopics...),
		DryRun:            c.DryRun,
	}
}

func mqttToConfig(c *consolepb.FlowMQTTConfig) *config.MQTTConfig {
	if c == nil {
		return nil
	}
	return &config.MQTTConfig{
		Broker:            c.GetBroker(),
		ClientIDPrefix:    c.GetClientIdPrefix(),
		Username:          c.GetUsername(),
		Password:          c.GetPassword(),
		Topic:             c.GetTopic(),
		QoS:               int(c.GetQos()),
		Retain:            c.GetRetain(),
		PersistentSession: c.GetPersistentSession(),
		KeepAlive:         durOf(c.GetKeepAlive()),
		ConnectTimeout:    durOf(c.GetConnectTimeout()),
		TLS:               tlsToConfig(c.GetTls()),
		AllowedTopics:     append([]string(nil), c.GetAllowedTopics()...),
		DryRun:            c.GetDryRun(),
	}
}

func socketFromConfig(c *config.SocketConfig) *consolepb.FlowSocketConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowSocketConfig{
		Encoding:        c.Encoding,
		Delimiter:       c.Delimiter,
		LengthPrefix:    int32(c.LengthPrefix),
		ReadBytes:       int32(c.ReadBytes),
		NoResponse:      c.NoResponse,
		ShortConnection: c.ShortConnection,
		ConnectTimeout:  durOrNil(c.ConnectTimeout),
		MaxResponseSize: int32(c.MaxResponseSize),
		Tls:             tlsFromConfig(c.TLS),
	}
}

func socketToConfig(c *consolepb.FlowSocketConfig) *config.SocketConfig {
	if c == nil {
		return nil
	}
	return &config.SocketConfig{
		Encoding:        c.GetEncoding(),
		Delimiter:       c.GetDelimiter(),
		LengthPrefix:    int(c.GetLengthPrefix()),
		ReadBytes:       int(c.GetReadBytes()),
		NoResponse:      c.GetNoResponse(),
		ShortConnection: c.GetShortConnection(),
		ConnectTimeout:  durOf(c.GetConnectTimeout()),
		MaxResponseSize: int(c.GetMaxResponseSize()),
		TLS:             tlsToConfig(c.GetTls()),
	}
}
