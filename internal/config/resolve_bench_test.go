/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 09:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 09:00:00
 * @FilePath: \go-stress\config\resolve_bench_test.go
 * @Description: 变量解析热路径基准（URL/请求体里的模板解析）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "testing"

// BenchmarkResolveNoTemplate 无模板语法：应走快速路径，零分配
func BenchmarkResolveNoTemplate(b *testing.B) {
	resolver := NewVariableResolver()
	input := "http://localhost:3000/api/v1/users/health"

	b.ReportAllocs()
	for b.Loop() {
		if _, err := resolver.Resolve(input); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkResolveVariable 变量替换：{{.token}}
func BenchmarkResolveVariable(b *testing.B) {
	resolver := NewVariableResolver()
	resolver.SetVariable("token", "abc123")
	input := "http://localhost:3000/api/v1/users/{{.token}}"

	b.ReportAllocs()
	for b.Loop() {
		if _, err := resolver.Resolve(input); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkResolveFunction 函数调用：{{randomInt 1 100}}
func BenchmarkResolveFunction(b *testing.B) {
	resolver := NewVariableResolver()
	input := "http://localhost:3000/api/v1/users?id={{randomInt 1 100}}"

	b.ReportAllocs()
	for b.Loop() {
		if _, err := resolver.Resolve(input); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkResolveRequestBody 典型请求体：变量 + 函数混用
func BenchmarkResolveRequestBody(b *testing.B) {
	resolver := NewVariableResolver()
	resolver.SetVariable("token", "abc123")
	input := `{"token":"{{.token}}","ts":{{unix}},"name":"{{randomName}}","qty":{{randomInt 1 100}}}`

	b.ReportAllocs()
	for b.Loop() {
		if _, err := resolver.Resolve(input); err != nil {
			b.Fatal(err)
		}
	}
}
