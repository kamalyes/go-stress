/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\infra\redis\redis_test.go
 * @Description: Redis 命令拆分测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package redis

import "testing"

func TestSplitCommand(t *testing.T) {
	args, err := splitCommand(`SET user:1 "张 三"`)
	if err != nil {
		t.Fatalf("拆分失败: %v", err)
	}
	if len(args) != 3 || args[0] != "SET" || args[1] != "user:1" || args[2] != "张 三" {
		t.Fatalf("拆分结果不对: %#v", args)
	}

	escaped, err := splitCommand(`SET key a\ b`)
	if err != nil || len(escaped) != 3 || escaped[2] != "a b" {
		t.Fatalf("反斜杠转义不对: %#v %v", escaped, err)
	}

	if _, err := splitCommand(`GET "unclosed`); err == nil {
		t.Fatalf("未闭合引号应报错")
	}
}
