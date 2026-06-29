/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\convert_test.go
 * @Description: 测试 convert.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"math"
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
)

// TestDurOrNilAndDurOf 零值转 nil，nil 转零值
func TestDurOrNilAndDurOf(t *testing.T) {
	assert.Nil(t, durOrNil(0))
	assert.Equal(t, 1500*time.Millisecond, durOrNil(1500*time.Millisecond).AsDuration())
	assert.Equal(t, time.Duration(0), durOf(nil))
	assert.Equal(t, -time.Second, durOf(durationpb.New(-time.Second)))
}

// TestCopyStringMapAndBoolPtr 空 map 返回 nil，副本与原值互不影响
func TestCopyStringMapAndBoolPtr(t *testing.T) {
	assert.Nil(t, copyStringMap(nil))
	assert.Nil(t, copyStringMap(map[string]string{}))
	src := map[string]string{"a": "1"}
	dst := copyStringMap(src)
	dst["a"] = "2"
	assert.Equal(t, "1", src["a"])

	assert.Nil(t, copyBoolPtr(nil))
	v := true
	c := copyBoolPtr(&v)
	require.NotNil(t, c)
	assert.True(t, *c)
	assert.NotSame(t, &v, c)
}

// TestNormalizeValue map[any]any 转字符串键、Duration 转字符串、递归处理切片
func TestNormalizeValue(t *testing.T) {
	in := map[any]any{
		1:      "one",
		"list": []any{map[any]any{"d": 2 * time.Second}, nil},
	}
	assert.Equal(t, map[string]any{
		"1":    "one",
		"list": []any{map[string]any{"d": "2s"}, nil},
	}, normalizeValue(in))
	assert.Nil(t, normalizeValue(nil))
	assert.Equal(t, 3, normalizeValue(3))
}

// TestToValueFromValue 往返类型：整数转 int64，小数保持 float64，不支持的类型退化为字符串
func TestToValueFromValue(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want any
	}{
		{"nil", nil, nil},
		{"bool", true, true},
		{"int", 42, int64(42)},
		{"float", 1.5, 1.5},
		{"string", "s", "s"},
		{"duration", 3 * time.Second, "3s"},
		{"list", []any{1, "a"}, []any{int64(1), "a"}},
		{"map", map[string]any{"k": []any{false}}, map[string]any{"k": []any{false}}},
		{"unsupported", struct{ A int }{1}, "{1}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, fromValue(toValue(tc.in)))
		})
	}
	assert.Nil(t, toValue(nil))
	assert.Nil(t, fromValue(&structpb.Value{}))
	assert.Nil(t, fromValue(structpb.NewNullValue()))
	assert.Equal(t, 1e300, fromValue(structpb.NewNumberValue(1e300)), "超出 int64 范围保持 float64")
	assert.Equal(t, math.Inf(1), fromValue(structpb.NewNumberValue(math.Inf(1))))
}

// TestValueMapStructRoundTrip map 与 Struct 互转
func TestValueMapStructRoundTrip(t *testing.T) {
	assert.Nil(t, structFromValueMap(nil))
	assert.Nil(t, valueMapFromStruct(nil))
	in := map[string]any{"n": int64(1), "s": "x", "nested": map[string]any{"b": true}}
	assert.Equal(t, in, valueMapFromStruct(structFromValueMap(in)))
}

// TestVariablesFromMapAndBack 变量按名排序，回转校验空名与重名
func TestVariablesFromMapAndBack(t *testing.T) {
	assert.Nil(t, variablesFromMap(nil))
	vars := variablesFromMap(map[string]any{"b": "2", "a": int64(1)})
	require.Len(t, vars, 2)
	assert.Equal(t, "a", vars[0].GetName())
	assert.Equal(t, "b", vars[1].GetName())

	back, err := mapFromVariables(vars)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"a": int64(1), "b": "2"}, back)

	empty, err := mapFromVariables(nil)
	require.NoError(t, err)
	assert.Nil(t, empty)

	_, err = mapFromVariables([]*consolepb.FlowVariable{{Name: "  "}})
	assert.ErrorContains(t, err, "变量名不能为空")
	_, err = mapFromVariables([]*consolepb.FlowVariable{{Name: "x"}, {Name: " x "}})
	assert.ErrorContains(t, err, "变量 x 重复定义")
}

func fullAPI() config.APIConfig {
	enabled := false
	return config.APIConfig{
		Name: "order", Host: "http://h", Path: "/o", URL: "http://h/o?x=1", Method: "POST",
		Headers: map[string]string{"X-A": "1"}, Body: `{"a":1}`, Topic: "t", Key: "k", Command: "SET", Args: []string{"a", "b"},
		Weight: 3, Repeat: 2, Ref: "def-1", RefVersion: 4, Once: true,
		Verify:     []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: int64(200), Description: "ok"}},
		Extractors: []config.ExtractorConfig{{Name: "token", Type: config.ExtractorTypeJSONPath, JSONPath: "$.t"}},
		PreProcessors: []config.ProcessorConfig{{Name: "p", Type: "sql", Enabled: &enabled, Query: "select 1",
			Timeout: time.Second}},
		PostProcessors:    []config.ProcessorConfig{{Name: "q", Command: "DEL", Args: []string{"k"}}},
		Script:            &config.ScriptConfig{Engine: "js", Request: "r()"},
		Rendezvous:        &config.RendezvousConfig{Size: 5, Timeout: time.Second},
		EmbeddedResources: &config.EmbeddedResourcesConfig{Concurrency: 2, Max: 9},
		Tags:              []string{"订单", "核心"},
	}
}

// TestRequestAPIRoundTrip 请求字段经 FlowRequestConfig 往返一致
func TestRequestAPIRoundTrip(t *testing.T) {
	in := fullAPI()
	back := requestToAPI(in.Name, requestFromAPI(in), "", nil, nil)
	assert.Equal(t, in, back)

	// req 为空时只保留名称、依赖、条件与思考时间
	api := requestToAPI("n", nil, "{{.c}}", &consolepb.FlowThinkTimeConfig{Type: "constant", Delay: durationpb.New(time.Second)}, []string{"a"})
	assert.Equal(t, config.APIConfig{Name: "n", DependsOn: []string{"a"}, Condition: "{{.c}}",
		ThinkTime: &config.ThinkTimeConfig{Type: "constant", Delay: time.Second}}, api)
}

// TestRequestTagsParseRender 接口标签经 Parse→Render 保留
func TestRequestTagsParseRender(t *testing.T) {
	src := "protocol: http\nhost: http://x\nconcurrency: 1\nrequests: 1\napis:\n  - name: order\n    path: /o\n    tags: [订单, 核心]\n"
	flow, err := Parse([]byte(src))
	require.NoError(t, err)
	out, err := Render(flow)
	require.NoError(t, err)
	again, err := Parse(out)
	require.NoError(t, err)
	var tags []string
	for _, node := range again.GetNodes() {
		if node.GetName() == "order" {
			tags = node.GetHttp().GetTags()
		}
	}
	assert.Equal(t, []string{"订单", "核心"}, tags)
	assert.Contains(t, string(out), "tags:")
}

// TestAPIConfigRoundTrip 含依赖、条件、思考时间的完整接口往返一致
func TestAPIConfigRoundTrip(t *testing.T) {
	in := fullAPI()
	in.DependsOn = []string{"login"}
	in.Condition = "{{.need}}"
	in.ThinkTime = &config.ThinkTimeConfig{Type: config.ThinkTimeUniform, Delay: time.Second, Range: 2 * time.Second}
	assert.Equal(t, in, apiConfigToConfig(apiConfigFromConfig(in)))
	assert.Equal(t, config.APIConfig{}, apiConfigToConfig(nil))
}

// TestIsRequestType 七类请求节点为真，动作与控制块为假
func TestIsRequestType(t *testing.T) {
	for typ := range shortNodeTypes {
		_, isReq := map[consolepb.FlowNodeType]bool{
			consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST: true, consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST: true,
			consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION: true, consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST: true,
			consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND: true, consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH: true,
			consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST: true,
		}[typ]
		assert.Equal(t, isReq, isRequestType(typ), typ.String())
	}
	assert.False(t, isRequestType(consolepb.FlowNodeType_FLOW_NODE_TYPE_UNSPECIFIED))
}

// TestNodeTypeForProtocol 协议名大小写与空白不敏感，未知回落 HTTP
func TestNodeTypeForProtocol(t *testing.T) {
	cases := map[string]consolepb.FlowNodeType{
		" GRPC ":    consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST,
		"websocket": consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION,
		"ws":        consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION,
		"kafka":     consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST,
		"redis":     consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND,
		"mqtt":      consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH,
		"socket":    consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST,
		"http":      consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST,
		"":          consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST,
		"ftp":       consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST,
	}
	for in, want := range cases {
		assert.Equal(t, want, nodeTypeForProtocol(in), in)
	}
}

// TestNodeTypeShortRoundTrip 短名与枚举互转，兼容带前缀与小写
func TestNodeTypeShortRoundTrip(t *testing.T) {
	for typ, name := range shortNodeTypes {
		assert.Equal(t, name, nodeTypeShort(typ))
		assert.Equal(t, typ, nodeTypeFromShort(name))
	}
	assert.Equal(t, consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP, nodeTypeFromShort(" flow_node_type_loop "))
	assert.Equal(t, consolepb.FlowNodeType_FLOW_NODE_TYPE_UNSPECIFIED, nodeTypeFromShort("nope"))
	assert.Equal(t, "UNSPECIFIED", nodeTypeShort(consolepb.FlowNodeType_FLOW_NODE_TYPE_UNSPECIFIED))
}
