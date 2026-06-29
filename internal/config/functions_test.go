/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\config\functions_test.go
 * @Description: 内置函数手册与注册表一致性测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFunctionCatalogAligned 手册必须与 funcMap 完全对齐
//
// funcMap 由 builtinFunctions 派生，理论上不会漏；这条测试守的是表格本身：
// 标签写错、scope 标错、脚本专用函数被顺手注册进模板，都会在这里失败
func TestFunctionCatalogAligned(t *testing.T) {
	catalog := FunctionCatalog()
	byName := make(map[string]FunctionDoc, len(catalog))
	for _, doc := range catalog {
		_, dup := byName[doc.Name]
		require.False(t, dup, "函数 %s 的说明重复", doc.Name)
		byName[doc.Name] = doc

		assert.NotEmpty(t, doc.Summary, "%s 缺少用途说明", doc.Name)
		assert.NotEmpty(t, doc.Group, "%s 缺少分组", doc.Name)
		assert.NotEmpty(t, doc.Snippet, "%s 缺少示例", doc.Name)
		assert.Equal(t, doc.Name, strings.Fields(doc.Snippet)[0], "%s 的示例应以函数名开头", doc.Name)
	}

	names := FunctionNames()
	assert.Len(t, names, 80, "模板函数应为 80 个")
	for _, name := range names {
		doc, ok := byName[name]
		require.True(t, ok, "缺少模板函数 %s 的说明", name)
		assert.Equal(t, FunctionScopeTemplate, doc.Scope, "%s 是模板函数", name)
		assert.Empty(t, doc.GoName, "模板函数 %s 的 Go 导出名由规则推导，不需要手写", name)
	}

	// 脚本专用函数不能在模板注册表里，否则说明模板也能用
	for _, doc := range catalog {
		if doc.Scope != FunctionScopeScript {
			continue
		}
		assert.NotContains(t, names, doc.Name, "%s 标成了脚本专用，但模板里也注册了", doc.Name)
		assert.NotEmpty(t, doc.GoName, "脚本专用函数 %s 需要给出 Go 引擎写法", doc.Name)
	}

	assert.Len(t, catalog, len(names)+3, "手册 = 80 个模板函数 + 3 个脚本专用函数")
}

// TestBuiltinFunctionsHaveImplementation 模板函数必须有实现，脚本专用函数必须没有
//
// 表格同时承载实现与说明：漏写 fn 会在解析模板时报「函数不存在」，
// 这里提前挡住；脚本专用函数若带了实现，说明它本该能被模板调用
func TestBuiltinFunctionsHaveImplementation(t *testing.T) {
	for _, spec := range builtinFunctions() {
		hasImpl := spec.fn != nil || spec.bind != nil
		if spec.scope == FunctionScopeScript {
			assert.False(t, hasImpl, "脚本专用函数 %s 不该有模板实现", spec.name)
			continue
		}
		assert.True(t, hasImpl, "模板函数 %s 缺少实现", spec.name)
		assert.False(t, spec.fn != nil && spec.bind != nil, "函数 %s 只能有一种实现", spec.name)
	}
}

// TestFunctionCatalogGroupsOrdered 分组必须是连续块，前端按首次出现顺序渲染
func TestFunctionCatalogGroupsOrdered(t *testing.T) {
	seen := make(map[string]bool)
	var last string
	for _, doc := range FunctionCatalog() {
		if seen[doc.Group] {
			assert.Equal(t, last, doc.Group, "分组 %s 被拆成了多段", doc.Group)
			continue
		}
		seen[doc.Group] = true
		last = doc.Group
	}
	assert.Equal(t, []string{
		FunctionGroupRandom,
		FunctionGroupTime,
		FunctionGroupString,
		FunctionGroupEncoding,
		FunctionGroupNumber,
		FunctionGroupEnv,
		FunctionGroupScript,
	}, keysInOrder(FunctionCatalog()))
}

// keysInOrder 按首次出现顺序返回分组名
func keysInOrder(docs []FunctionDoc) []string {
	out := make([]string, 0, len(docs))
	seen := make(map[string]bool, len(docs))
	for _, doc := range docs {
		if seen[doc.Group] {
			continue
		}
		seen[doc.Group] = true
		out = append(out, doc.Group)
	}
	return out
}

// TestRSAOAEPEncrypt 公钥加密结果必须能被服务端同一套参数解开
//
// 服务端用 rsa.DecryptOAEP(sha256.New(), ...) 解密，这里用同样的调用验证：
// PKIX 与 PKCS#1 两种 PEM 都要能用，非法 PEM 必须报错而不是发出空密文
func TestRSAOAEPEncrypt(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	pkixPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: mustMarshalPKIX(t, &key.PublicKey)}))
	pkcs1PEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)}))

	for name, publicKeyPEM := range map[string]string{"PKIX": pkixPEM, "PKCS1": pkcs1PEM} {
		plaintext := "p@ss中文-" + name
		ciphertext, err := RSAOAEPEncrypt(publicKeyPEM, plaintext)
		require.NoError(t, err, name)

		raw, err := base64.StdEncoding.DecodeString(ciphertext)
		require.NoError(t, err, name)
		decrypted, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, raw, nil)
		require.NoError(t, err, name)
		assert.Equal(t, plaintext, string(decrypted), name)
	}

	_, err = RSAOAEPEncrypt("not-a-pem", "x")
	require.Error(t, err, "非法 PEM 必须报错")
}

// TestHMACSHA256Base64 签名结果必须是标准 Base64，且与网关 HMAC 口径一致
//
// 用 RFC 4231 的第二组用例做基线：任何「先 hex 再 base64」之类的偏差都会失败
func TestHMACSHA256Base64(t *testing.T) {
	// RFC 4231 case 2: key=Jefe, data=what do ya want for nothing?
	assert.Equal(t,
		"W9zBRr9gdU5qBCQmCJV1x1oAPwidJzmDnexYuWTsOEM=",
		HMACSHA256Base64("Jefe", "what do ya want for nothing?"))

	// 中文与空 key 也要稳定：签名字段里出现非 ASCII 很常见
	assert.NotEmpty(t, HMACSHA256Base64("", "中文"))
	assert.NotEqual(t, HMACSHA256Base64("a", "中文"), HMACSHA256Base64("b", "中文"))
}

// mustMarshalPKIX 把公钥编成 PKIX DER
func mustMarshalPKIX(t *testing.T, publicKey *rsa.PublicKey) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(publicKey)
	require.NoError(t, err)
	return der
}
