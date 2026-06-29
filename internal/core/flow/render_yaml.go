/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\render_yaml.go
 * @Description: 配置按字段顺序输出 YAML / JSON
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
	"gopkg.in/yaml.v3"
)

func marshalConfigYAML(cfg *config.Config, force map[string]bool) ([]byte, error) {
	node := buildYAMLNode(reflect.ValueOf(cfg), "", force)
	if node == nil {
		node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{node}}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("生成 YAML 失败: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("生成 YAML 失败: %w", err)
	}
	return buf.Bytes(), nil
}

func buildYAMLNode(v reflect.Value, path string, force map[string]bool) *yaml.Node {
	if !v.IsValid() {
		return nil
	}
	for v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		elem := v.Elem()
		if elem.Kind() == reflect.Struct {
			return buildStructYAML(elem, path, force)
		}
		// 指针非空即表达「显式写出」，即使指向零值也不能省略
		return encodeLeafYAML(elem)
	case reflect.Struct:
		return buildStructYAML(v, path, force)
	case reflect.Slice, reflect.Array:
		if v.Len() == 0 {
			return nil
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for i := 0; i < v.Len(); i++ {
			child := buildYAMLNode(v.Index(i), path, force)
			if child == nil {
				child = nullYAML()
			}
			seq.Content = append(seq.Content, child)
		}
		return seq
	case reflect.Map:
		if v.Len() == 0 {
			return nil
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return fmt.Sprint(keys[i].Interface()) < fmt.Sprint(keys[j].Interface())
		})
		mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, key := range keys {
			keyStr := fmt.Sprint(key.Interface())
			val := v.MapIndex(key)
			child := buildYAMLNode(val, path+"."+keyStr, force)
			if child == nil {
				child = nullYAML()
			}
			mapping.Content = append(mapping.Content, scalarYAML(keyStr), child)
		}
		return mapping
	default:
		return encodeLeafYAML(v)
	}
}

func buildStructYAML(v reflect.Value, path string, force map[string]bool) *yaml.Node {
	t := v.Type()
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		tag := field.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		fv := v.Field(i)
		fieldPath := name
		if path != "" {
			fieldPath = path + "." + name
		}
		if isZeroYAML(fv) && !force[fieldPath] {
			continue
		}
		child := buildYAMLNode(fv, fieldPath, force)
		if child == nil {
			if !force[fieldPath] {
				continue
			}
			child = nullYAML()
		}
		mapping.Content = append(mapping.Content, scalarYAML(name), child)
	}
	return mapping
}

func isZeroYAML(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	case reflect.Slice, reflect.Map:
		return v.IsNil() || v.Len() == 0
	case reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	default:
		return v.IsZero()
	}
}

func encodeLeafYAML(v reflect.Value) *yaml.Node {
	if !v.IsValid() {
		return nullYAML()
	}
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nullYAML()
		}
		v = v.Elem()
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nullYAML()
		}
		v = v.Elem()
	}
	var node yaml.Node
	if err := node.Encode(v.Interface()); err != nil {
		return scalarYAML(fmt.Sprint(v.Interface()))
	}
	return &node
}

func scalarYAML(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func nullYAML() *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}

func marshalConfigJSON(cfg *config.Config) ([]byte, error) {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("生成 JSON 失败: %w", err)
	}
	return data, nil
}
