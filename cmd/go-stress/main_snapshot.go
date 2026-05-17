/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-01 00:00:00
 * @FilePath: \go-stress\main_snapshot.go
 * @Description: snapshot 子命令：配置目录的保存、对比与回滚
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/kamalyes/go-stress/pkg/snapshot"
)

// snapshotOptions snapshot 子命令的参数
type snapshotOptions struct {
	dir   string
	note  string
	store string
	prune bool
	yes   bool
	id    string
}

// runSnapshot 执行配置快照子命令
//
//	go-stress snapshot save    -dir configs -note "迁移前"
//	go-stress snapshot list    -dir configs
//	go-stress snapshot diff    20261215-201500-ab12
//	go-stress snapshot restore 20261215-201500-ab12 [-prune] -yes
func runSnapshot() {
	args := os.Args[1:]
	if len(args) == 0 {
		printSnapshotUsage()
		exitCode = 1
		return
	}

	action := args[0]
	opts, err := parseSnapshotOptions(args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "参数错误: %v\n", err)
		printSnapshotUsage()
		exitCode = 1
		return
	}

	store := snapshot.NewStore(opts.store)
	switch action {
	case "save":
		manifest, err := store.Save(opts.dir, opts.note)
		if err != nil {
			fmt.Fprintf(os.Stderr, "快照失败: %v\n", err)
			exitCode = 1
			return
		}
		fmt.Printf("已创建快照 %s（%d 个文件）\n", manifest.ID, len(manifest.Files))
		fmt.Printf("目录: %s\n仓库: %s\n", manifest.Root, store.Dir())
		if len(manifest.Skipped) > 0 {
			fmt.Printf("跳过 %d 个文件（如超过 4MB）：%s\n", len(manifest.Skipped), strings.Join(manifest.Skipped, "、"))
		}

	case "list":
		items, err := store.List(opts.dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "读取快照失败: %v\n", err)
			exitCode = 1
			return
		}
		if len(items) == 0 {
			fmt.Println("还没有快照；先执行 make snapshot 或 go-stress snapshot save -dir configs")
			return
		}
		fmt.Printf("%-24s %-20s %6s  %s\n", "ID", "时间", "文件", "说明")
		for _, item := range items {
			note := item.Note
			if note == "" {
				note = "-"
			}
			fmt.Printf("%-24s %-20s %6d  %s\n", item.ID, item.CreatedAt.Format("2006-01-02 15:04:05"), len(item.Files), note)
		}

	case "diff":
		if opts.id == "" {
			fmt.Fprintln(os.Stderr, "用法: go-stress snapshot diff <id>")
			exitCode = 1
			return
		}
		changes, err := store.Diff(opts.id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "对比失败: %v\n", err)
			exitCode = 1
			return
		}
		fmt.Print(snapshot.FormatChanges(changes))

	case "restore":
		if opts.id == "" {
			fmt.Fprintln(os.Stderr, "用法: go-stress snapshot restore <id> [-prune] -yes")
			exitCode = 1
			return
		}
		manifest, err := store.Load(opts.id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "读取快照失败: %v\n", err)
			exitCode = 1
			return
		}
		if !opts.yes {
			fmt.Printf("将把 %s 恢复到 %s\n", manifest.ID, manifest.Root)
			fmt.Printf("覆盖/新增 %d 个文件；回滚前会自动再打一份当前状态的快照\n", len(manifest.Files))
			fmt.Println("确认执行请追加 -yes")
			return
		}
		result, err := store.Restore(opts.id, opts.prune)
		if err != nil {
			fmt.Fprintf(os.Stderr, "恢复失败: %v\n", err)
			exitCode = 1
			return
		}
		fmt.Printf("已恢复 %d 个文件（快照 %s）\n", len(result.Restored), result.Snapshot.ID)
		if result.SafeBackup != "" {
			fmt.Printf("回滚前的状态已存为快照 %s，可再次回滚\n", result.SafeBackup)
		}
		if len(result.Extras) > 0 {
			fmt.Printf("以下 %d 个文件不在快照中，未删除（需要删除请加 -prune）：\n", len(result.Extras))
			for _, path := range result.Extras {
				fmt.Printf("  %s\n", path)
			}
		}

	default:
		printSnapshotUsage()
		exitCode = 1
	}
}

// parseSnapshotOptions 手动解析参数：snapshot 的位置参数（id）可能夹在 flag 之间，
// 标准 flag 包遇到位置参数就停止解析，这里按顺序扫描更直观
func parseSnapshotOptions(args []string) (snapshotOptions, error) {
	opts := snapshotOptions{dir: "."}
	positionals := make([]string, 0, 1)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s 缺少取值", arg)
			}
			i++
			return args[i], nil
		}
		switch {
		case arg == "-dir" || arg == "--dir":
			value, err := next()
			if err != nil {
				return opts, err
			}
			opts.dir = value
		case arg == "-note" || arg == "--note":
			value, err := next()
			if err != nil {
				return opts, err
			}
			opts.note = value
		case arg == "-store" || arg == "--store":
			value, err := next()
			if err != nil {
				return opts, err
			}
			opts.store = value
		case arg == "-prune" || arg == "--prune":
			opts.prune = true
		case arg == "-yes" || arg == "--yes":
			opts.yes = true
		case strings.HasPrefix(arg, "-"):
			return opts, fmt.Errorf("未知参数 %s", arg)
		default:
			positionals = append(positionals, arg)
		}
	}

	if len(positionals) > 0 {
		opts.id = positionals[0]
	}
	return opts, nil
}

// printSnapshotUsage 打印快照用法
func printSnapshotUsage() {
	fmt.Print(`配置快照：批量改配置之前先留一份，改坏了可以对比与回滚

用法：
  go-stress snapshot save    -dir configs [-note "说明"] [-store 仓库目录]
  go-stress snapshot list    [-dir configs] [-store 仓库目录]
  go-stress snapshot diff    <id> [-store 仓库目录]
  go-stress snapshot restore <id> [-prune] -yes [-store 仓库目录]

说明：
  - 默认仓库为 <GO_STRESS_ARTIFACT_DIR>/snapshots（未设置时 ./runs/snapshots）
  - restore 默认只覆盖快照里的文件；-prune 会额外删除快照中不存在的文件
  - restore 之前会自动为当前状态再打一份快照，回滚本身也可回滚

示例：
  go-stress snapshot save -dir configs -note "抽公共基线前"
  go-stress snapshot diff 20261215-201500-ab12
  go-stress snapshot restore 20261215-201500-ab12 -yes
`)
}
