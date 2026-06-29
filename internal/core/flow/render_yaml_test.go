/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\render_yaml_test.go
 * @Description: 测试 render_yaml.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// TestMarshalConfigYAMLFieldOrder 按结构体字段顺序输出，零值省略，Duration 写成字符串
func TestMarshalConfigYAMLFieldOrder(t *testing.T) {
	cfg := &config.Config{
		Protocol: config.ProtocolHTTP, Concurrency: 2, Duration: 90 * time.Second,
		Headers: map[string]string{"b": "2", "a": "1"},
	}
	out, err := marshalConfigYAML(cfg, nil)
	require.NoError(t, err)
	assert.Equal(t, "protocol: http\nconcurrency: 2\nduration: 1m30s\nheaders:\n  a: \"1\"\n  b: \"2\"\n", string(out))
}

// TestMarshalConfigYAMLForce 强制路径即使零值也写出
func TestMarshalConfigYAMLForce(t *testing.T) {
	out, err := marshalConfigYAML(&config.Config{}, map[string]bool{"requests": true, "http": true, "http.keepalive": true})
	require.NoError(t, err)
	assert.Equal(t, "requests: 0\nhttp: null\n", string(out))

	out, err = marshalConfigYAML(&config.Config{HTTP: &config.HTTPConfig{}}, map[string]bool{"http.keepalive": true})
	require.NoError(t, err)
	assert.Contains(t, string(out), "keepalive: false")

	out, err = marshalConfigYAML(nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "{}\n", string(out))
}

// TestMarshalConfigYAMLPointerBool 非空指针指向 false 也写出
func TestMarshalConfigYAMLPointerBool(t *testing.T) {
	recycle := false
	out, err := marshalConfigYAML(&config.Config{CSVData: &config.CSVDataConfig{Path: "a.csv", Recycle: &recycle}}, nil)
	require.NoError(t, err)
	var back config.Config
	require.NoError(t, yaml.Unmarshal(out, &back))
	require.NotNil(t, back.CSVData.Recycle)
	assert.False(t, *back.CSVData.Recycle)
	assert.Contains(t, string(out), "recycle: false")
}

// TestBuildYAMLNode 切片中的 nil 写 null，map 键排序，接口 nil 返回 nil
func TestBuildYAMLNode(t *testing.T) {
	assert.Nil(t, buildYAMLNode(reflect.Value{}, "", nil))
	var iface any
	assert.Nil(t, buildYAMLNode(reflect.ValueOf(&iface).Elem(), "", nil))
	assert.Nil(t, buildYAMLNode(reflect.ValueOf([]int{}), "", nil))
	assert.Nil(t, buildYAMLNode(reflect.ValueOf(map[string]int{}), "", nil))

	seq := buildYAMLNode(reflect.ValueOf([]any{1, nil}), "", nil)
	require.Equal(t, yaml.SequenceNode, seq.Kind)
	assert.Equal(t, "1", seq.Content[0].Value)
	assert.Equal(t, "!!null", seq.Content[1].Tag)

	m := buildYAMLNode(reflect.ValueOf(map[int]any{2: "b", 1: nil}), "", nil)
	require.Equal(t, yaml.MappingNode, m.Kind)
	require.Len(t, m.Content, 4)
	assert.Equal(t, []string{"1", "null", "2", "b"}, []string{m.Content[0].Value, m.Content[1].Value, m.Content[2].Value, m.Content[3].Value})
}

// TestBuildStructYAML 跳过未导出与 yaml:"-" 字段，无标签时用小写字段名
func TestBuildStructYAML(t *testing.T) {
	type sample struct {
		Plain    string
		Tagged   int    `yaml:"tagged_name,omitempty"`
		Skipped  string `yaml:"-"`
		internal string
	}
	node := buildStructYAML(reflect.ValueOf(sample{Plain: "p", Tagged: 3, Skipped: "s", internal: "i"}), "", nil)
	var keys []string
	for i := 0; i < len(node.Content); i += 2 {
		keys = append(keys, node.Content[i].Value)
	}
	assert.Equal(t, []string{"plain", "tagged_name"}, keys)
}

// TestIsZeroYAML 各种类型的零值判定
func TestIsZeroYAML(t *testing.T) {
	var nilPtr *int
	cases := []struct {
		name string
		v    reflect.Value
		want bool
	}{
		{"invalid", reflect.Value{}, true},
		{"nil 指针", reflect.ValueOf(nilPtr), true},
		{"空切片", reflect.ValueOf([]int{}), true},
		{"非空 map", reflect.ValueOf(map[string]int{"a": 1}), false},
		{"空串", reflect.ValueOf(""), true},
		{"false", reflect.ValueOf(false), true},
		{"int", reflect.ValueOf(int64(-1)), false},
		{"uint 零", reflect.ValueOf(uint8(0)), true},
		{"float", reflect.ValueOf(0.1), false},
		{"零结构体", reflect.ValueOf(struct{ A int }{}), true},
		{"非零结构体", reflect.ValueOf(struct{ A int }{1}), false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, isZeroYAML(tc.v), tc.name)
	}
}

// TestEncodeLeafYAML 叶子值编码，nil 写 null
func TestEncodeLeafYAML(t *testing.T) {
	assert.Equal(t, "!!null", encodeLeafYAML(reflect.Value{}).Tag)
	var nilPtr *int
	assert.Equal(t, "!!null", encodeLeafYAML(reflect.ValueOf(nilPtr)).Tag)
	var iface any
	assert.Equal(t, "!!null", encodeLeafYAML(reflect.ValueOf(&iface).Elem()).Tag)
	n := 5
	assert.Equal(t, "5", encodeLeafYAML(reflect.ValueOf(&n)).Value)
	assert.Equal(t, "2s", encodeLeafYAML(reflect.ValueOf(2*time.Second)).Value)
}

// TestScalarAndNullYAML 标量固定为字符串标签
func TestScalarAndNullYAML(t *testing.T) {
	assert.Equal(t, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "123"}, scalarYAML("123"))
	assert.Equal(t, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nullYAML())
}

// TestMarshalConfigJSON 缩进 JSON 且可反序列化回原值
func TestMarshalConfigJSON(t *testing.T) {
	cfg := &config.Config{Protocol: config.ProtocolGRPC, Concurrency: 3, Host: "h"}
	out, err := marshalConfigJSON(cfg)
	require.NoError(t, err)
	assert.Contains(t, string(out), "\n  \"protocol\": \"grpc\"")
	var back config.Config
	require.NoError(t, json.Unmarshal(out, &back))
	assert.Equal(t, cfg.Host, back.Host)
	assert.Equal(t, uint64(3), back.Concurrency)

	_, err = marshalConfigJSON(&config.Config{Variables: map[string]any{"bad": make(chan int)}})
	assert.ErrorContains(t, err, "生成 JSON 失败")
}
