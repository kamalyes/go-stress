/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:20:10
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:20:10
 * @FilePath: \go-stress\internal\distributed\slave\stats_utf8.go
 * @Description: 上报前把 proto 字符串字段修成合法 UTF-8
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// invalidUTF8Replacement 非法字节序列的替换字符
const invalidUTF8Replacement = "\uFFFD"

// sanitizeUTF8 原地把消息里所有 string 字段（含 map 键与 repeated 元素）修成合法 UTF-8，返回被修过的字段路径
//
// proto3 的 string 字段要求合法 UTF-8，否则整条消息序列化失败：一个半截汉字就会让这一秒的统计整批上报不出去
func sanitizeUTF8(m proto.Message) []string {
	if m == nil {
		return nil
	}
	var fixed []string
	sanitizeMessage(m.ProtoReflect(), string(m.ProtoReflect().Descriptor().Name()), &fixed)
	return fixed
}

func sanitizeMessage(msg protoreflect.Message, path string, fixed *[]string) {
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		fieldPath := path + "." + string(fd.Name())
		switch {
		case fd.IsMap():
			sanitizeMap(msg.Mutable(fd).Map(), fd, fieldPath, fixed)
		case fd.IsList():
			sanitizeList(msg.Mutable(fd).List(), fd, fieldPath, fixed)
		case fd.Kind() == protoreflect.StringKind:
			if s := v.String(); !utf8.ValidString(s) {
				msg.Set(fd, protoreflect.ValueOfString(strings.ToValidUTF8(s, invalidUTF8Replacement)))
				*fixed = append(*fixed, fieldPath)
			}
		case fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind:
			sanitizeMessage(msg.Mutable(fd).Message(), fieldPath, fixed)
		}
		return true
	})
}

func sanitizeList(list protoreflect.List, fd protoreflect.FieldDescriptor, path string, fixed *[]string) {
	for i := 0; i < list.Len(); i++ {
		switch fd.Kind() {
		case protoreflect.StringKind:
			if s := list.Get(i).String(); !utf8.ValidString(s) {
				list.Set(i, protoreflect.ValueOfString(strings.ToValidUTF8(s, invalidUTF8Replacement)))
				*fixed = append(*fixed, path+"[]")
			}
		case protoreflect.MessageKind, protoreflect.GroupKind:
			sanitizeMessage(list.Get(i).Message(), path+"[]", fixed)
		}
	}
}

func sanitizeMap(m protoreflect.Map, fd protoreflect.FieldDescriptor, path string, fixed *[]string) {
	keyIsString := fd.MapKey().Kind() == protoreflect.StringKind
	valueKind := fd.MapValue().Kind()
	var badKeys []protoreflect.MapKey
	m.Range(func(k protoreflect.MapKey, v protoreflect.Value) bool {
		if keyIsString && !utf8.ValidString(k.String()) {
			badKeys = append(badKeys, k)
		}
		switch valueKind {
		case protoreflect.StringKind:
			if s := v.String(); !utf8.ValidString(s) {
				m.Set(k, protoreflect.ValueOfString(strings.ToValidUTF8(s, invalidUTF8Replacement)))
				*fixed = append(*fixed, path+"{}")
			}
		case protoreflect.MessageKind, protoreflect.GroupKind:
			sanitizeMessage(v.Message(), path+"{}", fixed)
		}
		return true
	})
	// map 键不能原地改：先取出值再按修好的键放回，修复后撞键时保留后放入的一条
	for _, k := range badKeys {
		v := m.Get(k)
		m.Clear(k)
		m.Set(protoreflect.ValueOfString(strings.ToValidUTF8(k.String(), invalidUTF8Replacement)).MapKey(), v)
		*fixed = append(*fixed, path+"{key}")
	}
}
