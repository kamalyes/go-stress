/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 19:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 19:20:00
 * @FilePath: \go-stress\recorder\ca.go
 * @Description: 录制代理的本地 CA：为 HTTPS 中间人签发站点证书
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package recorder

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	caCertFile = "go-stress-record-ca.pem"
	caKeyFile  = "go-stress-record-ca.key"
)

// CA 录制代理的根证书
//
// HTTPS 站点要能录制，必须在浏览器与目标站点之间解密一次；这要求本地有一个
// 被系统信任的根证书证书在首次启用录制时生成并落盘，用户只需要安装一次
type CA struct {
	cert    *x509.Certificate
	key     crypto.Signer
	certPEM []byte
	dir     string

	mu     sync.Mutex
	leaves map[string]*tls.Certificate
}

// LoadOrCreateCA 从 dir 加载根证书，不存在则生成并写入
func LoadOrCreateCA(dir string) (*CA, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("无法定位用户目录: %w", err)
		}
		dir = filepath.Join(home, ".go-stress", "record-ca")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建 CA 目录失败: %w", err)
	}

	certPath := filepath.Join(dir, caCertFile)
	keyPath := filepath.Join(dir, caKeyFile)

	if certPEM, err := os.ReadFile(certPath); err == nil {
		if keyPEM, err := os.ReadFile(keyPath); err == nil {
			ca, err := parseCA(certPEM, keyPEM)
			if err == nil {
				ca.dir = dir
				return ca, nil
			}
		}
	}

	ca, err := generateCA()
	if err != nil {
		return nil, err
	}
	ca.dir = dir

	keyPEM, err := marshalKeyPEM(ca.key)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(certPath, ca.certPEM, 0o600); err != nil {
		return nil, fmt.Errorf("写入 CA 证书失败: %w", err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("写入 CA 私钥失败: %w", err)
	}
	return ca, nil
}

// CertPath 返回根证书文件路径，供界面提示用户安装
func (ca *CA) CertPath() string {
	return filepath.Join(ca.dir, caCertFile)
}

// CertPEM 返回根证书 PEM，用于下载安装
func (ca *CA) CertPEM() []byte {
	return ca.certPEM
}

// TLSConfig 为指定站点生成中间人用的 TLS 配置
func (ca *CA) TLSConfig(host string) (*tls.Config, error) {
	leaf, err := ca.certificateFor(host)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{*leaf},
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// certificateFor 为 host 签发/复用叶子证书
func (ca *CA) certificateFor(host string) (*tls.Certificate, error) {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" {
		return nil, fmt.Errorf("站点证书缺少 host")
	}

	ca.mu.Lock()
	defer ca.mu.Unlock()

	if leaf, ok := ca.leaves[host]; ok {
		return leaf, nil
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("生成站点私钥失败: %w", err)
	}

	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(host); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = []string{host}
	}

	der, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		return nil, fmt.Errorf("签发站点证书失败: %w", err)
	}

	leaf := &tls.Certificate{
		Certificate: [][]byte{der, ca.cert.Raw},
		PrivateKey:  key,
	}
	ca.leaves[host] = leaf
	return leaf, nil
}

// generateCA 生成自签名的根证书
func generateCA() (*CA, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("生成 CA 私钥失败: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}

	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "go-stress Record CA", Organization: []string{"go-stress"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("生成 CA 证书失败: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("解析 CA 证书失败: %w", err)
	}

	return &CA{
		cert:    cert,
		key:     key,
		certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		leaves:  make(map[string]*tls.Certificate),
	}, nil
}

// parseCA 解析已存在的根证书与私钥
func parseCA(certPEM, keyPEM []byte) (*CA, error) {
	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil {
		return nil, fmt.Errorf("CA 证书 PEM 无法解析")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("解析 CA 证书失败: %w", err)
	}

	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, fmt.Errorf("CA 私钥 PEM 无法解析")
	}

	var key crypto.Signer
	switch keyBlock.Type {
	case "RSA PRIVATE KEY":
		parsed, err := x509.ParsePKCS1PrivateKey(keyBlock.Bytes)
		if err != nil {
			return nil, fmt.Errorf("解析 CA 私钥失败: %w", err)
		}
		key = parsed
	default:
		parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
		if err != nil {
			return nil, fmt.Errorf("解析 CA 私钥失败: %w", err)
		}
		signer, ok := parsed.(crypto.Signer)
		if !ok {
			return nil, fmt.Errorf("CA 私钥类型不支持")
		}
		key = signer
	}

	return &CA{
		cert:    cert,
		key:     key,
		certPEM: certPEM,
		leaves:  make(map[string]*tls.Certificate),
	}, nil
}

// marshalKeyPEM 把私钥序列化为 PKCS8 PEM
func marshalKeyPEM(key crypto.Signer) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("序列化 CA 私钥失败: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// randomSerial 生成证书序列号
func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, fmt.Errorf("生成证书序列号失败: %w", err)
	}
	return serial, nil
}
