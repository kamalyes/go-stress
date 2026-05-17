/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 16:56:28
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:15:22
 * @FilePath: \go-stress\config\csvdata.go
 * @Description: CSV 数据驱动参数源
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/csv"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// CSVSharing CSV 游标的共享方式，对应 JMeter CSVDataSet 的 shareMode
type CSVSharing string

const (
	// CSVSharingAll 全部并发共享一个游标，每条请求序列取走一行且互不重复
	// 对应 JMeter 的 "All threads"，也是默认行为
	CSVSharingAll CSVSharing = "all"
	// CSVSharingWorker 每个并发各持独立游标，都从第一行开始
	// 对应 JMeter 的 "Current thread"
	CSVSharingWorker CSVSharing = "worker"
)

// CSVDataConfig CSV 数据驱动参数源
//
// 没有它，一万次请求只能打同一组参数，服务端的缓存、唯一索引、限流都会把压测
// 结果带偏，而真实流量是每个请求各带不同参数的
type CSVDataConfig struct {
	// Path CSV 文件路径
	Path string `json:"path" yaml:"path"`
	// Variables 变量名列表，按列顺序对应；留空则取文件首行作为表头
	Variables []string `json:"variables,omitempty" yaml:"variables,omitempty"`
	// Delimiter 分隔符，留空为逗号；只取首个字符
	Delimiter string `json:"delimiter,omitempty" yaml:"delimiter,omitempty"`
	// Recycle 数据用尽后是否回到首行；用指针以区分"未配置"与"显式 false"，默认 true
	Recycle *bool `json:"recycle,omitempty" yaml:"recycle,omitempty"`
	// IgnoreFirstLine 显式给出 Variables 时，是否仍跳过文件首行（表头）
	// 未给 Variables 时首行必然被当作表头，此项无意义
	IgnoreFirstLine bool `json:"ignore_first_line,omitempty" yaml:"ignore_first_line,omitempty"`
	// Sharing 游标共享方式，留空为 all
	Sharing CSVSharing `json:"sharing,omitempty" yaml:"sharing,omitempty"`
	// ShardIndex 本实例取第几片（从 0 开始）
	//
	// 分布式压测时每个 Slave 读同一份 CSV，若都从第一行取数，同一行参数会被重复使用，
	// 服务端的缓存、幂等与限流全被带偏；按片取数让各 Slave 的数据互不重叠
	ShardIndex int `json:"shard_index,omitempty" yaml:"shard_index,omitempty"`
	// ShardCount 把数据切成几片，0 与 1 都表示不切（单机默认）
	ShardCount int `json:"shard_count,omitempty" yaml:"shard_count,omitempty"`
	// BindRow 一条请求序列跑完后，把当前行绑定给该 Worker
	//
	// 一行数据代表一个虚拟用户的一次身份，它后续产生的状态（会话、配额、脏数据）
	// 都挂在这一行上；每轮换行等于让「同一用户」反复换身份，
	// 服务端缓存、限流与幂等判断全部失真
	BindRow bool `json:"bind_row,omitempty" yaml:"bind_row,omitempty"`
	// RotateRows 序列入口 API 失败时最多再换几行重试，0 表示不换行
	//
	// 入口 API 失败通常意味着这一行数据本身不可用（凭证失效、被占用、额度耗尽），
	// 后续 API 只会被连带跳过；换一行重跑整条序列比让整条链空转更有意义
	RotateRows int `json:"rotate_rows,omitempty" yaml:"rotate_rows,omitempty"`
}

// CSV 分片的环境变量名
//
// 同一份配置会分发给多个 Slave，逐个改 YAML 既不现实也容易漏；用环境变量注入
// 「我是第几片」，Slave 启动时带上即可，配置原件保持不变
const (
	EnvCSVShardIndex = "GO_STRESS_CSV_SHARD_INDEX"
	EnvCSVShardCount = "GO_STRESS_CSV_SHARD_COUNT"
)

// ShouldRecycle 返回是否循环取数，未配置时为 true
func (c *CSVDataConfig) ShouldRecycle() bool {
	return c.Recycle == nil || *c.Recycle
}

// CSVData 已载入内存的 CSV 数据
//
// 启动时整体读入而非流式逐行读：压测的热路径上不能有文件 IO 与解析，
// 取数必须退化为一次下标访问
type CSVData struct {
	// Variables 变量名，顺序与 Rows 的列一致
	Variables []string
	// Rows 数据行，长度不足的行在载入时已补齐为空串
	Rows [][]string
	// Recycle 用尽后是否回绕
	Recycle bool
	// Sharing 游标共享方式
	Sharing CSVSharing
	// ShardIndex 本实例取第几片
	ShardIndex int
	// ShardCount 分片数，保证 >= 1
	ShardCount int
	// BindRow 序列跑完后是否把当前行绑定给本 Worker
	BindRow bool
	// RotateRows 入口 API 失败时最多换几行重试
	RotateRows int
}

// resolveShard 解析最终生效的分片参数，返回分片序号与分片数
//
// 环境变量优先于配置文件：这样一份 YAML 可以原样分发给全部 Slave，
// 各 Slave 只靠启动参数区分「我是第几片」
func (c *CSVDataConfig) resolveShard() (int, int, error) {
	index, count := c.ShardIndex, c.ShardCount
	if v := strings.TrimSpace(os.Getenv(EnvCSVShardIndex)); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return 0, 0, fmt.Errorf("环境变量 %s=%q 不是整数", EnvCSVShardIndex, v)
		}
		index = n
	}
	if v := strings.TrimSpace(os.Getenv(EnvCSVShardCount)); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return 0, 0, fmt.Errorf("环境变量 %s=%q 不是整数", EnvCSVShardCount, v)
		}
		count = n
	}

	if count < 0 {
		return 0, 0, fmt.Errorf("CSV 分片数不能为负: %d", count)
	}
	if count == 0 {
		count = 1
	}
	if index < 0 || index >= count {
		return 0, 0, fmt.Errorf("CSV 分片序号 %d 超出 [0,%d)：每片序号必须小于分片数", index, count)
	}
	return index, count, nil
}

// LoadCSVData 读入并校验 CSV 数据源
func LoadCSVData(cfg *CSVDataConfig) (*CSVData, error) {
	if cfg == nil || strings.TrimSpace(cfg.Path) == "" {
		return nil, fmt.Errorf("CSV 数据源未指定路径")
	}

	f, err := os.Open(cfg.Path)
	if err != nil {
		return nil, fmt.Errorf("打开 CSV 文件失败: %w", err)
	}
	defer f.Close()

	reader := csv.NewReader(f)
	// 允许各行列数不等：真实数据常有尾列缺失，由下面统一补齐，
	// 若交给 csv 包校验会直接整份文件读取失败
	reader.FieldsPerRecord = -1
	if d := []rune(cfg.Delimiter); len(d) > 0 {
		reader.Comma = d[0]
	}

	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("解析 CSV 文件失败: %w", err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("CSV 文件 %s 没有任何内容", cfg.Path)
	}

	variables := cfg.Variables
	body := records
	switch {
	case len(variables) == 0:
		// 未给变量名：首行即表头
		variables = trimAll(records[0])
		body = records[1:]
	case cfg.IgnoreFirstLine:
		body = records[1:]
	}

	if len(variables) == 0 {
		return nil, fmt.Errorf("CSV 文件 %s 未能确定变量名", cfg.Path)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("CSV 文件 %s 除表头外没有数据行", cfg.Path)
	}

	// 补齐/截断到变量个数，使取数时无需再判断长度
	rows := make([][]string, 0, len(body))
	for _, rec := range body {
		row := make([]string, len(variables))
		copy(row, rec)
		rows = append(rows, row)
	}

	sharing := cfg.Sharing
	if sharing == "" {
		sharing = CSVSharingAll
	}
	if sharing != CSVSharingAll && sharing != CSVSharingWorker {
		return nil, fmt.Errorf("CSV 数据源的 sharing 取值非法: %q（可选 all | worker）", sharing)
	}

	shardIndex, shardCount, err := cfg.resolveShard()
	if err != nil {
		return nil, err
	}
	// 分片数多于数据行时，必然有 Slave 一行都取不到，等于白白少了一片算力；
	// 与其跑到一半才发现某个节点没发压，不如启动即失败
	if shardCount > len(rows) {
		return nil, fmt.Errorf("CSV 文件 %s 只有 %d 行数据，不足 %d 片", cfg.Path, len(rows), shardCount)
	}
	if cfg.RotateRows < 0 {
		return nil, fmt.Errorf("CSV 数据源的 rotate_rows 不能为负: %d", cfg.RotateRows)
	}

	return &CSVData{
		Variables:  variables,
		Rows:       rows,
		Recycle:    cfg.ShouldRecycle(),
		Sharing:    sharing,
		ShardIndex: shardIndex,
		ShardCount: shardCount,
		BindRow:    cfg.BindRow,
		RotateRows: cfg.RotateRows,
	}, nil
}

// trimAll 去掉每个表头字段的首尾空白，避免 "a, b" 这类写法产出带空格的变量名
func trimAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.TrimSpace(s)
	}
	return out
}
