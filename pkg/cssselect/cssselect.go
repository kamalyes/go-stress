/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 12:00:00
 * @FilePath: \go-stress\pkg\cssselect\cssselect.go
 * @Description: 提取器用的 CSS 选择器子集：标签、#id、.class、属性匹配、后代与子代组合、逗号分组
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package cssselect

import (
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

// Selector 逗号分隔的一组选择器，任一条命中即算命中
type Selector []complexSel

// complexSel 由组合符串起来的复合选择器，parts[i] 与 parts[i+1] 之间的关系是 combs[i]
type complexSel struct {
	parts []compound
	combs []byte // ' ' 后代，'>' 子代
}

// compound 一个元素要同时满足的条件：标签、id、class 与属性
type compound struct {
	tag     string // 空或 * 表示任意标签
	id      string
	classes []string
	attrs   []attrCond
}

// attrCond 属性条件：op 为空表示只要求存在
type attrCond struct {
	name, op, value string
}

// Parse 解析选择器；遇到不支持的语法直接报错，不会悄悄匹配不到
func Parse(raw string) (Selector, error) {
	src := strings.TrimSpace(raw)
	if src == "" {
		return nil, fmt.Errorf("CSS 选择器不能为空")
	}
	var out Selector
	for _, group := range splitTopLevel(src, ',') {
		complex, err := parseComplex(strings.TrimSpace(group))
		if err != nil {
			return nil, fmt.Errorf("CSS 选择器 %q：%w", raw, err)
		}
		out = append(out, complex)
	}
	return out, nil
}

// splitTopLevel 按分隔符切分，跳过方括号与引号里的分隔符
func splitTopLevel(s string, sep byte) []string {
	var parts []string
	depth, quote, start := 0, byte(0), 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '[':
			depth++
		case c == ']':
			depth--
		case c == sep && depth == 0:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

func parseComplex(s string) (complexSel, error) {
	if s == "" {
		return complexSel{}, fmt.Errorf("逗号之间缺少选择器")
	}
	var out complexSel
	i := 0
	pendingComb := byte(0)
	for i < len(s) {
		// 吃掉空白与组合符
		sawSpace := false
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
			sawSpace = true
			i++
		}
		if i < len(s) && s[i] == '>' {
			pendingComb = '>'
			i++
			for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
				i++
			}
		} else if sawSpace && len(out.parts) > 0 {
			pendingComb = ' '
		}
		if i >= len(s) {
			break
		}
		if s[i] == '+' || s[i] == '~' {
			return complexSel{}, fmt.Errorf("不支持兄弟组合符 %q", s[i])
		}
		compound, n, err := parseCompound(s[i:])
		if err != nil {
			return complexSel{}, err
		}
		if len(out.parts) > 0 {
			if pendingComb == 0 {
				return complexSel{}, fmt.Errorf("第 %d 个字符附近缺少组合符", i+1)
			}
			out.combs = append(out.combs, pendingComb)
		} else if pendingComb == '>' {
			return complexSel{}, fmt.Errorf("开头不能是 >")
		}
		out.parts = append(out.parts, compound)
		pendingComb = 0
		i += n
	}
	if len(out.parts) == 0 {
		return complexSel{}, fmt.Errorf("缺少选择器")
	}
	if pendingComb == '>' {
		return complexSel{}, fmt.Errorf("结尾不能是 >")
	}
	return out, nil
}

// parseCompound 解析一个复合选择器，返回消耗的字节数
func parseCompound(s string) (compound, int, error) {
	var c compound
	i := 0
	name := func() string {
		start := i
		for i < len(s) && isNameChar(s[i]) {
			i++
		}
		return s[start:i]
	}
	if i < len(s) && s[i] == '*' {
		i++
	} else if i < len(s) && isNameChar(s[i]) {
		c.tag = strings.ToLower(name())
	}
	for i < len(s) {
		switch s[i] {
		case '#':
			i++
			if c.id = name(); c.id == "" {
				return c, i, fmt.Errorf("# 后缺少 id")
			}
		case '.':
			i++
			cls := name()
			if cls == "" {
				return c, i, fmt.Errorf(". 后缺少 class")
			}
			c.classes = append(c.classes, cls)
		case '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return c, i, fmt.Errorf("属性条件缺少 ]")
			}
			attr, err := parseAttr(s[i+1 : i+end])
			if err != nil {
				return c, i, err
			}
			c.attrs = append(c.attrs, attr)
			i += end + 1
		case ':':
			return c, i, fmt.Errorf("不支持伪类 %q，取第几个请用 match_number", s[i:])
		case ' ', '\t', '\n', '>', '+', '~':
			return c, i, nil
		default:
			return c, i, fmt.Errorf("无法识别的字符 %q", s[i])
		}
	}
	return c, i, nil
}

func parseAttr(body string) (attrCond, error) {
	body = strings.TrimSpace(body)
	for _, op := range []string{"^=", "$=", "*=", "~=", "="} {
		if idx := strings.Index(body, op); idx > 0 {
			value := strings.TrimSpace(body[idx+len(op):])
			if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
				value = value[1 : len(value)-1]
			}
			return attrCond{name: strings.ToLower(strings.TrimSpace(body[:idx])), op: op, value: value}, nil
		}
	}
	if body == "" {
		return attrCond{}, fmt.Errorf("属性条件为空")
	}
	return attrCond{name: strings.ToLower(body)}, nil
}

func isNameChar(c byte) bool {
	return c == '-' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// MatchAll 按文档顺序返回命中的元素
func (sel Selector) MatchAll(root *html.Node) []*html.Node {
	var out []*html.Node
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && sel.matches(n) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func (sel Selector) matches(n *html.Node) bool {
	for _, complex := range sel {
		if complex.matchAt(n, len(complex.parts)-1) {
			return true
		}
	}
	return false
}

// matchAt 从右往左匹配：parts[idx] 要命中 n，再按组合符往祖先找前一段
func (c complexSel) matchAt(n *html.Node, idx int) bool {
	if !c.parts[idx].matches(n) {
		return false
	}
	if idx == 0 {
		return true
	}
	switch c.combs[idx-1] {
	case '>':
		p := n.Parent
		return p != nil && p.Type == html.ElementNode && c.matchAt(p, idx-1)
	default:
		for p := n.Parent; p != nil && p.Type == html.ElementNode; p = p.Parent {
			if c.matchAt(p, idx-1) {
				return true
			}
		}
		return false
	}
}

func (c compound) matches(n *html.Node) bool {
	if c.tag != "" && !strings.EqualFold(n.Data, c.tag) {
		return false
	}
	if c.id != "" {
		if v, ok := Attr(n, "id"); !ok || v != c.id {
			return false
		}
	}
	if len(c.classes) > 0 {
		v, _ := Attr(n, "class")
		have := strings.Fields(v)
		for _, want := range c.classes {
			if !containsString(have, want) {
				return false
			}
		}
	}
	for _, a := range c.attrs {
		v, ok := Attr(n, a.name)
		if !ok {
			return false
		}
		switch a.op {
		case "=":
			ok = v == a.value
		case "^=":
			ok = a.value != "" && strings.HasPrefix(v, a.value)
		case "$=":
			ok = a.value != "" && strings.HasSuffix(v, a.value)
		case "*=":
			ok = a.value != "" && strings.Contains(v, a.value)
		case "~=":
			ok = containsString(strings.Fields(v), a.value)
		}
		if !ok {
			return false
		}
	}
	return true
}

// Attr 读元素的属性，属性名不区分大小写
func Attr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val, true
		}
	}
	return "", false
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// Text 元素内的全部文本，空白折叠成单个空格
func Text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}
