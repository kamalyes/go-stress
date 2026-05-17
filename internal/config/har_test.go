/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:40:00
 * @FilePath: \go-stress\config\har_test.go
 * @Description: HAR 导入的单元测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
)

const sampleHAR = `{
  "log": {
    "entries": [
      {
        "_resourceType": "xhr",
        "request": {
          "method": "GET",
          "url": "https://api.example.com/users?page=1",
          "headers": [
            {"name": ":authority", "value": "api.example.com"},
            {"name": "content-length", "value": "0"},
            {"name": "X-Token", "value": "abc"}
          ]
        },
        "response": {"status": 200}
      },
      {
        "_resourceType": "fetch",
        "request": {
          "method": "POST",
          "url": "https://api.example.com/login",
          "headers": [{"name": "Content-Type", "value": "application/json"}],
          "postData": {"text": "{\"u\":\"a\"}"}
        },
        "response": {"status": 401}
      },
      {
        "_resourceType": "image",
        "request": {"method": "GET", "url": "https://api.example.com/logo.png", "headers": []},
        "response": {"status": 200}
      },
      {
        "_resourceType": "xhr",
        "request": {
          "method": "GET",
          "url": "https://api.example.com/users?page=1",
          "headers": []
        },
        "response": {"status": 200}
      }
    ]
  }
}`

func TestParseHAR(t *testing.T) {
	cfg, err := ParseHAR([]byte(sampleHAR), logger.NewEmptyLogger())
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}

	// 图片被过滤；重复出现的 GET 属于流程里的第二步点击，保留为独立步骤
	if len(cfg.APIs) != 3 {
		t.Fatalf("期望 3 个步骤，实际 %d: %+v", len(cfg.APIs), cfg.APIs)
	}

	first := cfg.APIs[0]
	if first.Method != "GET" || first.URL != "https://api.example.com/users?page=1" {
		t.Fatalf("第一步记录不正确: %+v", first)
	}
	if first.Name != "step01_GET_users" {
		t.Fatalf("第一步名称应为 step01_GET_users，实际 %q", first.Name)
	}
	if len(first.DependsOn) != 0 {
		t.Fatalf("首步不应有依赖: %+v", first.DependsOn)
	}
	if _, ok := first.Headers[":authority"]; ok {
		t.Fatal("伪头不应导入")
	}
	if _, ok := first.Headers["content-length"]; ok {
		t.Fatal("Content-Length 不应照抄录制值")
	}
	if first.Headers["X-Token"] != "abc" {
		t.Fatalf("自定义头丢失: %+v", first.Headers)
	}
	if len(first.Verify) != 1 || first.Verify[0].Type != VerifyTypeStatusCode || first.Verify[0].Expect != 200 {
		t.Fatalf("应按录制状态码断言: %+v", first.Verify)
	}

	second := cfg.APIs[1]
	if second.Method != "POST" || second.Body != `{"u":"a"}` {
		t.Fatalf("第二步记录不正确: %+v", second)
	}
	if len(second.Verify) != 1 || second.Verify[0].Expect != 401 {
		t.Fatalf("失败录制也应保留状态码断言: %+v", second.Verify)
	}

	// 步骤链：每一步依赖上一步，顺序与录制一致
	for i := 1; i < len(cfg.APIs); i++ {
		prev := cfg.APIs[i-1].Name
		cur := cfg.APIs[i]
		if len(cur.DependsOn) != 1 || cur.DependsOn[0] != prev {
			t.Fatalf("第 %d 步应依赖 %q，实际 %+v", i+1, prev, cur.DependsOn)
		}
		if !strings.HasPrefix(cur.Name, "step") {
			t.Fatalf("步骤名称应带序号: %q", cur.Name)
		}
	}

	if cfg.URL != first.URL {
		t.Fatalf("cfg.URL 应取首个步骤: %q != %q", cfg.URL, first.URL)
	}
	if cfg.Verify != nil {
		t.Fatal("不应保留默认的顶层 200 断言")
	}
}

func TestParseHARFormParams(t *testing.T) {
	raw := `{"log":{"entries":[{"_resourceType":"xhr","request":{
		"method":"POST","url":"https://api.example.com/form","headers":[],
		"postData":{"params":[{"name":"a","value":"1"},{"name":"b","value":"2"}]}
	},"response":{"status":200}}]}}`

	cfg, err := ParseHAR([]byte(raw), nil)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if cfg.APIs[0].Body != "a=1&b=2" {
		t.Fatalf("表单应编码为 query string，实际 %q", cfg.APIs[0].Body)
	}
}

func TestParseHARRejectsEmpty(t *testing.T) {
	if _, err := ParseHAR([]byte(`{"log":{"entries":[]}}`), nil); err == nil {
		t.Fatal("空 entries 应报错")
	}
	if _, err := ParseHAR([]byte(`not json`), nil); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
}
