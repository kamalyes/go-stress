/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:00:00
 * @FilePath: \go-stress\config\secret.go
 * @Description: 连接信息加解密（Master 落盘 / 下发 Slave 的密码保护）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"
)

// EncryptedPrefix 密文前缀
//
// 带前缀的值一律视为密文，不带前缀按明文处理：这样同一份配置里可以混放
// 明文与密文，也不会因为重复加密而把密文再加一层
const EncryptedPrefix = "enc:v1:"

// EnvConnectionKey 连接加密口令环境变量（Master 与 Slave 必须一致）
const EnvConnectionKey = "GO_STRESS_CONN_KEY"

// DefaultConnectionSecret 未配置环境变量时的内置口令
//
// 内置口令只防「明文落盘/明文过网」，挡不住拿到二进制的人；生产部署请通过
// GO_STRESS_CONN_KEY 注入，文档里已注明
const DefaultConnectionSecret = "go-stress-connection-key"

// ConnectionSecret 解析连接加密口令
func ConnectionSecret() string {
	if value := strings.TrimSpace(os.Getenv(EnvConnectionKey)); value != "" {
		return value
	}
	return DefaultConnectionSecret
}

// ConnectionSecretFromEnv 环境变量是否显式配置了口令
func ConnectionSecretFromEnv() bool {
	return strings.TrimSpace(os.Getenv(EnvConnectionKey)) != ""
}

// ConnectionKey 派生 AES-256 密钥
//
// 用 sha256 抹平口令长度差异，任意字符串都能得到合法长度的密钥
func ConnectionKey() []byte {
	return ConnectionKeyFrom(ConnectionSecret())
}

// ConnectionKeyFrom 从指定口令派生密钥（测试与显式注入用）
func ConnectionKeyFrom(secret string) []byte {
	sum := sha256.Sum256([]byte("go-stress/connection/" + secret))
	return sum[:]
}

// IsSealed 值是否为密文
func IsSealed(value string) bool {
	return strings.HasPrefix(value, EncryptedPrefix)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("初始化加密算法失败: %w", err)
	}
	return cipher.NewGCM(block)
}

// SealSecret 加密单个值（AES-256-GCM，随机 nonce）
func SealSecret(key []byte, plain string) (string, error) {
	if plain == "" || IsSealed(plain) {
		return plain, nil
	}
	aead, err := newGCM(key)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("生成随机数失败: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plain), nil)
	return EncryptedPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// OpenSecret 解密单个值，非密文原样返回
func OpenSecret(key []byte, value string) (string, error) {
	if !IsSealed(value) {
		return value, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, EncryptedPrefix))
	if err != nil {
		return "", fmt.Errorf("密文格式不合法: %w", err)
	}

	aead, err := newGCM(key)
	if err != nil {
		return "", err
	}
	if len(raw) < aead.NonceSize() {
		return "", fmt.Errorf("密文长度不合法")
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("解密失败，请确认 Master 与 Slave 的 %s 一致", EnvConnectionKey)
	}
	return string(plain), nil
}

// containsEnvRef 值里是否引用了环境变量
//
// 写成 ${REDIS_PASSWORD} 的字段本身不含密文，保留占位符让目标机器用环境变量
// 注入，比加密一份「空秘密」更实用
func containsEnvRef(value string) bool {
	return strings.Contains(value, "${")
}

// SealConnFields 就地加密连接里的敏感字段
//
// 加密 DSN 而不只是加密密码：MySQL/PostgreSQL 的连接串里密码通常直接写在
// user:pass@host 中，只盖 password 字段等于没盖
func SealConnFields(conn *ConnConfig, key []byte) error {
	if conn == nil {
		return nil
	}
	if conn.Password != "" && !containsEnvRef(conn.Password) {
		sealed, err := SealSecret(key, conn.Password)
		if err != nil {
			return err
		}
		conn.Password = sealed
	}
	if conn.DSN != "" && !containsEnvRef(conn.DSN) {
		sealed, err := SealSecret(key, conn.DSN)
		if err != nil {
			return err
		}
		conn.DSN = sealed
	}
	return nil
}

// OpenConnFields 就地解密连接里的敏感字段
func OpenConnFields(conn *ConnConfig, key []byte) error {
	if conn == nil {
		return nil
	}
	password, err := OpenSecret(key, conn.Password)
	if err != nil {
		return err
	}
	dsn, err := OpenSecret(key, conn.DSN)
	if err != nil {
		return err
	}
	conn.Password = password
	conn.DSN = dsn
	return nil
}

// SealConnections 批量加密
func SealConnections(conns map[string]ConnConfig, key []byte) error {
	for name, conn := range conns {
		if err := SealConnFields(&conn, key); err != nil {
			return fmt.Errorf("连接 %q 加密失败: %w", name, err)
		}
		conns[name] = conn
	}
	return nil
}

// OpenConnections 批量解密
func OpenConnections(conns map[string]ConnConfig, key []byte) error {
	for name, conn := range conns {
		if err := OpenConnFields(&conn, key); err != nil {
			return fmt.Errorf("连接 %q 解密失败: %w", name, err)
		}
		conns[name] = conn
	}
	return nil
}

// SealConfigConnections 加密配置里的全部数据源连接（nil 安全）
func SealConfigConnections(cfg *Config, key []byte) error {
	if cfg == nil || len(cfg.Connections) == 0 {
		return nil
	}
	return SealConnections(cfg.Connections, key)
}

// OpenConfigConnections 解密配置里的全部数据源连接（nil 安全）
func OpenConfigConnections(cfg *Config, key []byte) error {
	if cfg == nil || len(cfg.Connections) == 0 {
		return nil
	}
	return OpenConnections(cfg.Connections, key)
}

// HasSealedConnections 配置里是否存在未解密的连接字段
func HasSealedConnections(cfg *Config) bool {
	if cfg == nil {
		return false
	}
	for _, conn := range cfg.Connections {
		if IsSealed(conn.DSN) || IsSealed(conn.Password) {
			return true
		}
	}
	return false
}
