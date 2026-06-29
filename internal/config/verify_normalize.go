/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 12:00:00
 * @FilePath: \go-stress\internal\config\verify_normalize.go
 * @Description: 断言类型归一化与校验：配置里大小写写法统一成实际注册的枚举值
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/pkg/types"
)

// supportedVerifyTypes 实际有运行时实现的断言类型（与 pkg/verify 的注册表保持一致）
var supportedVerifyTypes = []VerifyType{
	types.VerifyTypeStatusCode,
	types.VerifyTypeJSONPath,
	types.VerifyTypeContains,
	types.VerifyTypeRegex,
	types.VerifyTypeJSONSchema,
	types.VerifyTypeJSONValid,
	types.VerifyTypeJSONEqual,
	types.VerifyTypeJSONSubset,
	types.VerifyTypeHeader,
	types.VerifyTypeResponseTime,
	types.VerifyTypeResponseSize,
	types.VerifyTypeEmail,
	types.VerifyTypeIP,
	types.VerifyTypeURL,
	types.VerifyTypeUUID,
	types.VerifyTypeBase64,
	types.VerifyTypeLength,
	types.VerifyTypePrefix,
	types.VerifyTypeSuffix,
	types.VerifyTypeEmpty,
	types.VerifyTypeNotEmpty,
}

// NormalizeVerifyType 把大小写/连字符写法归一成标准枚举值
func NormalizeVerifyType(raw VerifyType) (VerifyType, bool) {
	value := strings.ToUpper(strings.TrimSpace(string(raw)))
	value = strings.ReplaceAll(value, "-", "_")
	value = strings.ReplaceAll(value, " ", "_")
	switch value {
	case "STATUS", "CODE", "STATUSCODE":
		value = string(types.VerifyTypeStatusCode)
	case "JSON_PATH":
		value = string(types.VerifyTypeJSONPath)
	case "JSONEQUAL":
		value = string(types.VerifyTypeJSONEqual)
	case "JSONSUBSET":
		value = string(types.VerifyTypeJSONSubset)
	case "JSONSCHEMA":
		value = string(types.VerifyTypeJSONSchema)
	case "JSONVALID":
		value = string(types.VerifyTypeJSONValid)
	case "RESPONSETIME":
		value = string(types.VerifyTypeResponseTime)
	case "RESPONSESIZE":
		value = string(types.VerifyTypeResponseSize)
	case "NOTEMPTY":
		value = string(types.VerifyTypeNotEmpty)
	}
	for _, item := range supportedVerifyTypes {
		if string(item) == value {
			return item, true
		}
	}
	return VerifyType(value), false
}

// NormalizeVerifyOperator 归一化比较操作符，兼容大小写、驼峰与常见别名
func NormalizeVerifyOperator(raw ExpectOperator) (ExpectOperator, bool) {
	value := strings.TrimSpace(string(raw))
	if value == "" {
		// 留空由各验证器按自己的默认操作符处理（如 JSONPATH 为存在性校验）
		return "", true
	}
	value = strings.ToLower(value)
	switch value {
	case "==", "equal":
		value = "="
	case "not_equal":
		value = "!="
	case "hasprefix", "starts_with", "startswith":
		value = "has_prefix"
	case "hassuffix", "ends_with", "endswith":
		value = "has_suffix"
	case "notcontains":
		value = "not_contains"
	case "notempty":
		value = "not_empty"
	case "isempty":
		value = "empty"
	}
	for _, item := range supportedVerifyOperators {
		if item == value {
			return ExpectOperator(item), true
		}
	}
	return ExpectOperator(value), false
}

var supportedVerifyOperators = []string{
	"=", "!=", ">", ">=", "<", "<=",
	"eq", "ne", "gt", "gte", "lt", "lte",
	"contains", "not_contains", "has_prefix", "has_suffix",
	"empty", "not_empty", "regex",
}

// normalizeAndValidateVerifies 归一化配置中的断言类型；不支持的类型在启动前直接拦下
//
// 大小写写错此前会被运行时静默当作「未匹配类型」跳过，压测看起来全绿其实没断言；
// 这里统一归一化，并对未实现类型给出明确错误
func normalizeAndValidateVerifies(cfg *Config) error {
	if cfg == nil {
		return nil
	}
	if cfg.Verify != nil {
		single := []VerifyConfig{*cfg.Verify}
		if err := normalizeVerifyList(single, "verify"); err != nil {
			return err
		}
		cfg.Verify = &single[0]
	}
	normalizeAPIVerifies := func(apis []APIConfig, prefix string) error {
		for i := range apis {
			scope := fmt.Sprintf("%s[%d]", prefix, i+1)
			if name := apis[i].Name; name != "" {
				scope = fmt.Sprintf("%s[%d](%s)", prefix, i+1, name)
			}
			if err := normalizeVerifyList(apis[i].Verify, scope+".verify"); err != nil {
				return err
			}
		}
		return nil
	}
	if err := normalizeAPIVerifies(cfg.APIs, "apis"); err != nil {
		return err
	}
	if cfg.Hook != nil {
		if err := normalizeAPIVerifies(cfg.Hook.APIs, "hook.apis"); err != nil {
			return err
		}
	}
	if cfg.Setup != nil {
		if err := normalizeAPIVerifies(cfg.Setup.APIs, "setup.apis"); err != nil {
			return err
		}
	}
	return nil
}

func normalizeVerifyList(list []VerifyConfig, field string) error {
	for i := range list {
		raw := strings.TrimSpace(string(list[i].Type))
		if raw == "" {
			return fmt.Errorf("%s[%d].type 不能为空（如 STATUS_CODE / JSONPATH）", field, i+1)
		}
		normalized, ok := NormalizeVerifyType(list[i].Type)
		if !ok {
			names := make([]string, 0, len(supportedVerifyTypes))
			for _, item := range supportedVerifyTypes {
				names = append(names, string(item))
			}
			return fmt.Errorf("%s[%d].type 不支持 %q（可选: %s）", field, i+1, raw, strings.Join(names, ", "))
		}
		list[i].Type = normalized
		operator, ok := NormalizeVerifyOperator(list[i].Operator)
		if !ok {
			return fmt.Errorf("%s[%d].operator 不支持 %q（可选: %s）",
				field, i+1, list[i].Operator, strings.Join(supportedVerifyOperators, ", "))
		}
		list[i].Operator = operator
	}
	return nil
}
