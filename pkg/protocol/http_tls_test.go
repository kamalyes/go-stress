/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\protocol\http_tls_test.go
 * @Description: HTTPS 证书校验、私有 CA、双向认证与 HTTP/2 协商测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testPKI 测试用的一套证书：CA、服务端证书（127.0.0.1）、客户端证书，PEM 文件落在临时目录
type testPKI struct {
	caFile, clientCert, clientKey string
	caPool                        *x509.CertPool
	server                        tls.Certificate
}

func newTestPKI(t *testing.T) testPKI {
	t.Helper()
	dir := t.TempDir()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	caTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "go-stress test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	caCert, err := x509.ParseCertificate(caDER)
	require.NoError(t, err)

	issue := func(serial int64, cn string, usage x509.ExtKeyUsage, ips []net.IP) ([]byte, []byte) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
		tpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: cn},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{usage},
			IPAddresses:  ips,
		}
		der, err := x509.CreateCertificate(rand.Reader, tpl, caCert, &key.PublicKey, caKey)
		require.NoError(t, err)
		keyDER, err := x509.MarshalECPrivateKey(key)
		require.NoError(t, err)
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
			pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	}
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, data, 0o600))
		return path
	}

	srvCert, srvKey := issue(2, "server", x509.ExtKeyUsageServerAuth, []net.IP{net.ParseIP("127.0.0.1")})
	server, err := tls.X509KeyPair(srvCert, srvKey)
	require.NoError(t, err)
	cliCert, cliKey := issue(3, "load-client", x509.ExtKeyUsageClientAuth, nil)

	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return testPKI{
		caFile:     write("ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		clientCert: write("client.pem", cliCert),
		clientKey:  write("client.key", cliKey),
		caPool:     pool,
		server:     server,
	}
}

// startTLSServer 用测试 CA 签的证书起 HTTPS 服务；requireClient 时要求并校验客户端证书，回写客户端证书 CN
func startTLSServer(t *testing.T, pki testPKI, requireClient, http2 bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cn := ""
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
			cn = r.TLS.PeerCertificates[0].Subject.CommonName
		}
		w.Header().Set("X-Client-CN", cn)
	}))
	srv.EnableHTTP2 = http2
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{pki.server}, MinVersion: tls.VersionTLS12}
	if requireClient {
		srv.TLS.ClientAuth = tls.RequireAndVerifyClientCert
		srv.TLS.ClientCAs = pki.caPool
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// httpsClient 按 http.tls 配置走 NewHTTPClient 的同一条构造路径
func httpsClient(t *testing.T, httpCfg *config.HTTPConfig) (*http.Client, error) {
	t.Helper()
	c, err := NewHTTPClient(&config.Config{HTTP: httpCfg})
	if err != nil {
		return nil, err
	}
	return c.client, nil
}

// TestHTTPSVerification 不配置时自签证书被拒；跳过校验或信任私有 CA 后能通
func TestHTTPSVerification(t *testing.T) {
	pki := newTestPKI(t)
	srv := startTLSServer(t, pki, false, false)

	plain, err := httpsClient(t, &config.HTTPConfig{KeepAlive: true})
	require.NoError(t, err)
	_, err = plain.Get(srv.URL)
	assert.Error(t, err, "未配置 http.tls 时不认识测试 CA")

	for name, tlsCfg := range map[string]*config.TLSConfig{
		"insecure": {InsecureSkipVerify: true},
		"ca_file":  {CAFile: pki.caFile},
	} {
		client, err := httpsClient(t, &config.HTTPConfig{KeepAlive: true, TLS: tlsCfg})
		require.NoError(t, err, name)
		resp, err := client.Get(srv.URL)
		require.NoError(t, err, name)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode, name)
	}
}

// TestHTTPSMutualTLS 服务端要求客户端证书：不带证书握手失败，带上后服务端看到客户端身份
func TestHTTPSMutualTLS(t *testing.T) {
	pki := newTestPKI(t)
	srv := startTLSServer(t, pki, true, false)

	noCert, err := httpsClient(t, &config.HTTPConfig{KeepAlive: true, TLS: &config.TLSConfig{CAFile: pki.caFile}})
	require.NoError(t, err)
	_, err = noCert.Get(srv.URL)
	assert.Error(t, err, "服务端要求客户端证书")

	client, err := httpsClient(t, &config.HTTPConfig{KeepAlive: true, TLS: &config.TLSConfig{
		CAFile: pki.caFile, CertFile: pki.clientCert, KeyFile: pki.clientKey,
	}})
	require.NoError(t, err)
	resp, err := client.Get(srv.URL)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, "load-client", resp.Header.Get("X-Client-CN"))
}

// TestHTTPSKeepsHTTP2 设了证书配置后 http2: true 仍能协商出 HTTP/2
func TestHTTPSKeepsHTTP2(t *testing.T) {
	pki := newTestPKI(t)
	srv := startTLSServer(t, pki, false, true)

	client, err := httpsClient(t, &config.HTTPConfig{KeepAlive: true, HTTP2: true, TLS: &config.TLSConfig{CAFile: pki.caFile}})
	require.NoError(t, err)
	resp, err := client.Get(srv.URL)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, 2, resp.ProtoMajor)
}

// TestHTTPSBadCertFile 证书文件读不到时建客户端就报错，任务不会带着错误配置跑起来
func TestHTTPSBadCertFile(t *testing.T) {
	_, err := httpsClient(t, &config.HTTPConfig{TLS: &config.TLSConfig{CertFile: "/nonexistent.pem", KeyFile: "/nonexistent.key"}})
	assert.Error(t, err)
	_, err = httpsClient(t, &config.HTTPConfig{TLS: &config.TLSConfig{CAFile: "/nonexistent-ca.pem"}})
	assert.Error(t, err)
}
