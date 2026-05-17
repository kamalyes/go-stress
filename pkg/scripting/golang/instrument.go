/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\golang\instrument.go
 * @Description: Go 脚本中断检查点注入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package golang

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"strconv"
)

// instrument 在脚本的每个函数入口与循环体开头插入中断检查点
//
// yaegi 没有从外部打断解释执行的手段：一个纯 for{} 循环会把协程永远钉住
// 检查点让脚本自己有机会退出——超时后引擎只负责置位信号，
// 脚本在下一次经过检查点时执行 runtime.Goexit，协程随即结束（不再泄漏）
//
// 调用前先拒绝阻塞原语：能卡在 Sleep / 通道 / select 上的脚本到不了检查点，
// 与其运行期留下无法回收的协程，不如启动期直接报错
//
// key 是本次运行实例的中断信号名，由 Session 生成并注册到 scripting 包
func instrument(name, source, key string) (string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, source, parser.ParseComments)
	if err != nil {
		return "", err
	}

	if err := rejectBlocking(file); err != nil {
		return "", err
	}

	// 检查点必须写成「包名.CheckAbort(...)」，因此脚本必须已经具名导入了 scripting 包；
	// 而脚本的钩子签名本来就要用到 *rt.GoContext，正常写法一定满足
	alias, err := abortAlias(file)
	if err != nil {
		return "", err
	}

	checkpoint := func() ast.Stmt {
		return &ast.ExprStmt{X: &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X:   ast.NewIdent(alias),
				Sel: ast.NewIdent("CheckAbort"),
			},
			Args: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(key)}},
		}}
	}
	inject := func(body *ast.BlockStmt) {
		if body == nil {
			return
		}
		body.List = append([]ast.Stmt{checkpoint()}, body.List...)
	}

	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncDecl:
			inject(n.Body)
		case *ast.FuncLit:
			inject(n.Body)
		case *ast.ForStmt:
			inject(n.Body)
		case *ast.RangeStmt:
			inject(n.Body)
		}
		return true
	})

	var buf bytes.Buffer
	if err := format.Node(&buf, fset, file); err != nil {
		return "", fmt.Errorf("生成注入后的源码失败: %w", err)
	}
	return buf.String(), nil
}

// abortAlias 找出脚本导入 scripting 包时用的名字
func abortAlias(file *ast.File) (string, error) {
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || importPath != scriptingPkgPath {
			continue
		}
		if imp.Name == nil {
			return scriptingPkgName, nil
		}
		switch imp.Name.Name {
		case "_", ".":
			return "", fmt.Errorf("Go 脚本不能用 %q 导入 %s：中断检查点需要具名引用，请改成别名导入（如 rt）",
				imp.Name.Name, scriptingPkgPath)
		default:
			return imp.Name.Name, nil
		}
	}
	return "", fmt.Errorf("Go 脚本必须导入 %s（钩子签名里的 *rt.GoContext 就来自它），"+
		"引擎需要在脚本里插入中断检查点", scriptingPkgPath)
}

// blockingTimeCalls time 包里会阻塞或返回通道的函数
var blockingTimeCalls = map[string]bool{
	"Sleep":     true,
	"After":     true,
	"AfterFunc": true,
	"Tick":      true,
	"NewTimer":  true,
	"NewTicker": true,
}

// rejectBlocking 禁止一切可能让脚本卡住的阻塞原语
//
// 检查点只在代码继续执行时才有机会命中：Sleep、通道收发、select 会把协程
// 停在半路，超时后既不能回收协程，也不能保证压测进程干净退出
// 这些能力对「算签名」没有价值，编译期直接拒绝比运行期留下失控协程更好
func rejectBlocking(file *ast.File) error {
	timeAlias := importAlias(file, "time")

	var rejectErr error
	ast.Inspect(file, func(node ast.Node) bool {
		if rejectErr != nil {
			return false
		}
		switch n := node.(type) {
		case *ast.GoStmt:
			rejectErr = blockingError("go 语句")
		case *ast.SelectStmt:
			rejectErr = blockingError("select 语句")
		case *ast.ChanType:
			rejectErr = blockingError("通道类型")
		case *ast.SendStmt:
			rejectErr = blockingError("通道发送")
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				rejectErr = blockingError("通道接收")
			}
		case *ast.CallExpr:
			selector, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := selector.X.(*ast.Ident)
			if !ok {
				return true
			}
			if timeAlias != "" && ident.Name == timeAlias && blockingTimeCalls[selector.Sel.Name] {
				rejectErr = blockingError("time." + selector.Sel.Name)
			}
		}
		return true
	})
	return rejectErr
}

// importAlias 返回某个包在脚本里的引用名，未导入时返回空串
func importAlias(file *ast.File, pkgPath string) string {
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || importPath != pkgPath {
			continue
		}
		if imp.Name == nil {
			return path.Base(pkgPath)
		}
		return imp.Name.Name
	}
	return ""
}

// blockingError 构造统一的约束错误
func blockingError(what string) error {
	return fmt.Errorf("不允许 %s：脚本必须同步且可中断，阻塞等待请改用后置处理器或外部系统", what)
}
