/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\pkg\pbmo\pbmo.go
 * @Description: Model 与 protobuf 消息的自动转换：同名字段配对、时间自动换算、一行注册一行转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package pbmo

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"

	"google.golang.org/protobuf/proto"
)

// 用法与 linmi 的 commonpkgs/pkg/pbmo 同形，这里是本仓的极简实现：
//
//	// 启动时注册（internal/app/server/pbmo.go）
//	pbmo.Register[model.CaseModel, consolepb.Case]()
//
//	// 模型方法里
//	out, err := pbmo.ToPB[model.CaseModel, consolepb.Case](m)
//	outs, err := pbmo.ToPBs[model.CaseModel, consolepb.Case](rows)
//	in, err := pbmo.FromPB[consolepb.Case, model.CaseModel](req.GetCase())
//
// 规则：
//   - 字段按名字配对（忽略大小写与下划线，SlaveId ↔ slave_id），模型字段可用 `pbmo:"-"` 排除
//   - 模型内嵌的结构体（如 AuditFields）按扁平字段参与配对
//   - time.Time / *time.Time 与 *timestamppb.Timestamp 自动互转，零值转缺省
//   - 配不上的目标字段保持零值，由模型自己的 ToInfo / ToDetail 方法补
//   - 未注册的类型对也能转换（首次调用时建计划并缓存），但推荐显式 Register

// planKey 一对类型的方向键：源结构体 → 目标结构体
type planKey struct{ src, dst reflect.Type }

// fieldPlan 一对接上的字段：源与目标都在各自结构体里的索引路径（内嵌结构体展开后可能多级）
type fieldPlan struct {
	srcIdx []int
	dstIdx []int
}

// plan 一对结构体的字段配对计划
type plan struct {
	src, dst reflect.Type
	fields   []fieldPlan
}

var planCache sync.Map // planKey -> *plan

// Register 注册一对 Model ↔ PB 类型
//
// 注册只建字段配对计划并缓存：没注册的类型对第一次转换时也会建，只是那时落在真实请求上。
// 第二个类型参数是消息结构体类型（如 consolepb.Case），不是指针。
func Register[M any, P any]() {
	if err := checkProto[P](); err != nil {
		panic(err)
	}
	planFor(structTypeOf[M](), structTypeOf[P]())
}

// ToPB 模型转消息：m 为空返回 nil
func ToPB[M any, P any](m *M) (*P, error) {
	if m == nil {
		return nil, nil
	}
	if err := checkProto[P](); err != nil {
		return nil, err
	}
	pl := planFor(structTypeOf[M](), structTypeOf[P]())
	src := reflect.ValueOf(m)
	for src.Kind() == reflect.Ptr {
		if src.IsNil() {
			return nil, nil
		}
		src = src.Elem()
	}
	dst := reflect.New(pl.dst)
	if err := applyPlan(pl, src, dst.Elem()); err != nil {
		return nil, err
	}
	return dst.Interface().(*P), nil
}

// ToPBs 批量模型转消息：nil 元素保持 nil，顺序不变
func ToPBs[M any, P any](models []*M) ([]*P, error) {
	if len(models) == 0 {
		return nil, nil
	}
	out := make([]*P, len(models))
	for i, m := range models {
		p, err := ToPB[M, P](m)
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		out[i] = p
	}
	return out, nil
}

// FromPB 消息转模型：pb 为空返回 nil；M 是模型结构体类型（不是指针）
func FromPB[P any, M any](pb *P) (*M, error) {
	if pb == nil {
		return nil, nil
	}
	// 第一参数必须是消息结构体（*P 实现 proto.Message），与 ToPB 的第二参数约定一致
	if _, ok := any(pb).(proto.Message); !ok {
		return nil, fmt.Errorf("pbmo: 类型 %T 不是 proto.Message（第一个类型参数应为消息结构体）", pb)
	}
	src := reflect.ValueOf(pb)
	for src.Kind() == reflect.Ptr {
		if src.IsNil() {
			return nil, nil
		}
		src = src.Elem()
	}
	dstType := structTypeOf[M]()
	pl := planFor(src.Type(), dstType)
	dst := reflect.New(dstType)
	if err := applyPlan(pl, src, dst.Elem()); err != nil {
		return nil, err
	}
	return dst.Interface().(*M), nil
}

// FromPBs 批量消息转模型
func FromPBs[P any, M any](pbs []*P) ([]*M, error) {
	if len(pbs) == 0 {
		return nil, nil
	}
	out := make([]*M, len(pbs))
	for i, p := range pbs {
		m, err := FromPB[P, M](p)
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		out[i] = m
	}
	return out, nil
}

// checkProto 校验第二个类型参数是 proto 消息结构体而不是指针
func checkProto[P any]() error {
	var p P
	if _, ok := any(&p).(proto.Message); !ok {
		return fmt.Errorf("pbmo: 类型 %T 不是 proto.Message（类型参数应为消息结构体，如 consolepb.Case，而不是指针）", p)
	}
	return nil
}

// structTypeOf 取类型参数去掉指针后的结构体类型
func structTypeOf[T any]() reflect.Type {
	t := reflect.TypeOf((*T)(nil)).Elem()
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t
}

// planFor 取或建一对结构体的字段计划
func planFor(src, dst reflect.Type) *plan {
	key := planKey{src, dst}
	if cached, ok := planCache.Load(key); ok {
		return cached.(*plan)
	}

	dstFields := make(map[string][]int)
	collectFields(dst, nil, func(idx []int, field reflect.StructField) {
		dstFields[normName(field.Name)] = idx
	})

	p := &plan{src: src, dst: dst}
	collectFields(src, nil, func(idx []int, field reflect.StructField) {
		if skipField(field) {
			return
		}
		dstIdx, ok := dstFields[normName(field.Name)]
		if !ok {
			return
		}
		p.fields = append(p.fields, fieldPlan{srcIdx: idx, dstIdx: dstIdx})
	})

	actual, _ := planCache.LoadOrStore(key, p)
	return actual.(*plan)
}

// skipField 模型侧用 `pbmo:"-"` 排除字段
func skipField(field reflect.StructField) bool {
	return field.Tag.Get("pbmo") == "-"
}

// normName 字段名归一：小写并去掉下划线，SlaveId / slave_id 都归一成 slaveid
func normName(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "_", ""))
}

// collectFields 收集结构体的可导出字段；匿名内嵌的结构体（时间戳除外）按扁平字段展开
func collectFields(t reflect.Type, prefix []int, fn func([]int, reflect.StructField)) {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		idx := append(append([]int(nil), prefix...), i)
		if field.PkgPath != "" { // 未导出
			continue
		}
		if field.Anonymous && field.Type.Kind() == reflect.Struct && !isTimeLike(field.Type) {
			collectFields(field.Type, idx, fn)
			continue
		}
		fn(idx, field)
	}
}

// isTimeLike 时间是值语义的转换对象，不参与内嵌展开
func isTimeLike(t reflect.Type) bool {
	return t == timeType || t == timestamppbTimestamp
}

// fieldByIndex 按索引路径取值：途中遇到 nil 内嵌指针返回无效值
func fieldByIndex(v reflect.Value, idx []int) reflect.Value {
	for _, i := range idx {
		if !v.IsValid() {
			return reflect.Value{}
		}
		if v.Kind() == reflect.Ptr {
			if v.IsNil() {
				return reflect.Value{}
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v
}

// applyPlan 按计划逐字段搬运
func applyPlan(p *plan, src, dst reflect.Value) error {
	for _, f := range p.fields {
		sv := fieldByIndex(src, f.srcIdx)
		if !sv.IsValid() {
			continue
		}
		dv := fieldByIndex(dst, f.dstIdx)
		if !dv.IsValid() || !dv.CanSet() {
			continue
		}
		if err := convertValue(dv, sv); err != nil {
			return fmt.Errorf("pbmo: %s → %s 字段 %s: %w",
				p.src.Name(), p.dst.Name(), p.dst.FieldByIndex(f.dstIdx).Name, err)
		}
	}
	return nil
}

// convertValue 把 src 的值转换进 dst
func convertValue(dst, src reflect.Value) error {
	if !src.IsValid() || !dst.CanSet() {
		return nil
	}
	if handled, err := convertTime(dst, src); handled {
		return err
	}

	// 源是指针：nil 保持目标零值；非 nil 剥一层按值继续（目标是指针则先分配）
	if src.Kind() == reflect.Ptr {
		if src.IsNil() {
			return nil
		}
		if dst.Kind() == reflect.Ptr {
			if dst.IsNil() {
				dst.Set(reflect.New(dst.Type().Elem()))
			}
			return convertValue(dst.Elem(), src.Elem())
		}
		return convertValue(dst, src.Elem())
	}

	// 目标是结构体指针：分配后按结构体转换
	if dst.Kind() == reflect.Ptr {
		if dst.Type().Elem().Kind() == reflect.Struct {
			nv := reflect.New(dst.Type().Elem())
			if err := convertValue(nv.Elem(), src); err != nil {
				return err
			}
			dst.Set(nv)
			return nil
		}
		return nil
	}

	// 同类型直接赋值（字符串、字节串、同型切片/映射都在这里）
	if src.Type() == dst.Type() {
		dst.Set(src)
		return nil
	}

	// 基础类型同 kind：命名类型、proto 枚举与 int32 之间
	if isBasicKind(src.Kind()) && src.Kind() == dst.Kind() {
		dst.Set(src.Convert(dst.Type()))
		return nil
	}

	// 不同宽度的数值：模型常用的 int ↔ proto 的 int32 / int64，越界报错而不是静默截断
	if handled, err := convertNumeric(dst, src); handled {
		return err
	}

	// 切片：逐元素转换
	if src.Kind() == reflect.Slice || src.Kind() == reflect.Array {
		if dst.Kind() != reflect.Slice {
			return fmt.Errorf("类型不匹配：%s → %s", src.Type(), dst.Type())
		}
		if src.Kind() == reflect.Slice && src.IsNil() {
			return nil
		}
		out := reflect.MakeSlice(dst.Type(), src.Len(), src.Len())
		for i := 0; i < src.Len(); i++ {
			if err := convertValue(out.Index(i), src.Index(i)); err != nil {
				return fmt.Errorf("[%d] %w", i, err)
			}
		}
		dst.Set(out)
		return nil
	}

	// 嵌套结构体：按同名字段递归配对
	if src.Kind() == reflect.Struct && dst.Kind() == reflect.Struct {
		return applyPlan(planFor(src.Type(), dst.Type()), src, dst)
	}

	if src.Type().AssignableTo(dst.Type()) {
		dst.Set(src)
		return nil
	}
	return fmt.Errorf("类型不匹配：%s → %s", src.Type(), dst.Type())
}

// convertNumeric 整数之间与浮点之间的宽度转换：越界返回错误，不静默截断
//
// 整数与浮点之间不做隐式转换：那会同时丢掉精度与原始语义，需要时由模型方法显式处理
//
// [EN] Converts between integer widths and between float widths; an out-of-range value is an error
// [EN] rather than a silent truncation. Integer/float mixing stays explicit in model methods.
func convertNumeric(dst, src reflect.Value) (bool, error) {
	if isIntKind(src.Kind()) {
		if isIntKind(dst.Kind()) {
			n := src.Int()
			if err := checkIntRange(n, dst.Type().Bits()); err != nil {
				return true, err
			}
			dst.SetInt(n)
			return true, nil
		}
		if isUintKind(dst.Kind()) {
			n := src.Int()
			if n < 0 {
				return true, fmt.Errorf("数值 %d 超出无符号类型 %s 范围", n, dst.Type())
			}
			if err := checkUintRange(uint64(n), dst.Type().Bits()); err != nil {
				return true, err
			}
			dst.SetUint(uint64(n))
			return true, nil
		}
		return false, nil
	}

	if isUintKind(src.Kind()) {
		u := src.Uint()
		if isIntKind(dst.Kind()) {
			bits := dst.Type().Bits()
			max := uint64(math.MaxInt64)
			if bits < 64 {
				max = uint64(1)<<(bits-1) - 1
			}
			if u > max {
				return true, fmt.Errorf("数值 %d 超出有符号类型 %s 范围", u, dst.Type())
			}
			dst.SetInt(int64(u))
			return true, nil
		}
		if isUintKind(dst.Kind()) {
			if err := checkUintRange(u, dst.Type().Bits()); err != nil {
				return true, err
			}
			dst.SetUint(u)
			return true, nil
		}
		return false, nil
	}

	if isFloatKind(src.Kind()) && isFloatKind(dst.Kind()) {
		f := src.Float()
		if dst.Type().Bits() == 32 && (f > math.MaxFloat32 || f < -math.MaxFloat32) {
			return true, fmt.Errorf("数值 %v 超出 %s 范围", f, dst.Type())
		}
		dst.SetFloat(f)
		return true, nil
	}

	return false, nil
}

// checkIntRange 有符号目标类型的范围检查
func checkIntRange(n int64, bits int) error {
	if bits >= 64 {
		return nil
	}
	min := -(int64(1) << (bits - 1))
	max := int64(1)<<(bits-1) - 1
	if n < min || n > max {
		return fmt.Errorf("数值 %d 超出 %d 位有符号整数范围", n, bits)
	}
	return nil
}

// checkUintRange 无符号目标类型的范围检查
func checkUintRange(u uint64, bits int) error {
	if bits >= 64 {
		return nil
	}
	max := uint64(1)<<bits - 1
	if u > max {
		return fmt.Errorf("数值 %d 超出 %d 位无符号整数范围", u, bits)
	}
	return nil
}

// isIntKind 有符号整数 kind
func isIntKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return true
	}
	return false
}

// isUintKind 无符号整数 kind
func isUintKind(k reflect.Kind) bool {
	switch k {
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

// isFloatKind 浮点 kind
func isFloatKind(k reflect.Kind) bool {
	return k == reflect.Float32 || k == reflect.Float64
}

// isBasicKind 基础标量类型：数值、字符串、布尔
func isBasicKind(k reflect.Kind) bool {
	switch k {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64,
		reflect.String:
		return true
	}
	return false
}
