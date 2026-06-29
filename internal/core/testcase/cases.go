/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\distributed\master\cases.go
 * @Description: 用例库：把压测配置从本地仓库搬到 Master 统一管理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/pkg/pbmo"
	"github.com/kamalyes/go-stress/pkg/snapshot"
)

// 用例库的目录约定
//
//	cases/<case_id>/meta.json          用例元数据（名称、目录、来源、入口文件…）
//	cases/_workspaces/<ws_id>/...      用例文件树（zip / git 导入时保留原始相对路径）
//
// 之所以把文件树单独放在 _workspaces 下：一次 zip 导入往往同时带进几十份配置
// 与一份公共脚本，每份配置各自复制一份脚本既浪费磁盘，也会让「同一份脚本」
// 在磁盘上出现多个版本共享一个工作区后，脚本仍然只有一份，入口文件各自独立
const (
	CaseMaxUploadBytes  = 64 << 20  // 上传 zip 上限
	caseMaxExtractBytes = 256 << 20 // 解压后总大小上限
	caseMaxFileCount    = 5000      // 解压后文件数上限
	caseMaxSkipReport   = 50        // 导入结果里最多回显多少条跳过原因
	caseDefaultEntry    = "config.yaml"
	caseDiffMaxLines    = 2000 // 超过这个行数不再做逐行 diff，避免占用过多内存
)

// envRefPattern 配置里的环境变量引用，用于预检时提示缺失的变量
var envRefPattern = regexp.MustCompile(`\{\{\s*env\s+"([A-Za-z0-9_]+)"\s*\}\}`)

// Repository 用例的持久化出口
//
// 业务侧（上传、提交、版本、预检）只依赖这个接口：控制台落在 PostgreSQL，
// 单机试跑与单测仍是本地文件；两种实现都在 internal/repository
//
// [EN] Case persistence port. Both implementations live in internal/repository.
type Repository interface {
	// Load 载入全部用例（含正文）
	Load() ([]*model.Case, error)
	// Save 覆盖写入一个用例的元数据与正文
	Save(c *model.Case) error
	// Remove 删除一个用例及其版本历史
	Remove(id string) error
	// Revisions 返回版本列表（不含正文）
	Revisions(caseID string) ([]model.CaseRevision, error)
	// AppendRevision 追加一个版本
	AppendRevision(caseID string, rev model.CaseRevision, content string) error
	// RevisionContent 读取某个版本的正文
	RevisionContent(caseID string, seq int) (string, error)
	// Location 存储位置，展示在控制台
	Location() string
	// FileBacked 是否以文件为准：文件存储可以整库快照，数据库模式由备份负责
	FileBacked() bool
}

// Store 用例存储
type Store struct {
	baseDir string
	repo    Repository
	logger  logger.ILogger
	// snapshots 自动快照仓库：每次写操作前留一份整库副本，改坏了可以整批回滚
	snapshots *snapshot.Store
	// folderExists 目录是否存在的校验钩子；未接数据库（没有目录树）时为 nil
	folderExists func(string) bool
	// folderEnsurer 自动创建或复用目录（Swagger 导入按文档/标签归类）；未接数据库时为 nil
	folderEnsurer func(parentID, name string) (string, error)

	mu    sync.RWMutex
	cases map[string]*model.Case
}

// caseSnapshotKeep 自动快照保留份数
//
// 用例库是长期资产，留最近 20 份足够覆盖「这几天改坏了」的回滚诉求，
// 又不至于让快照目录无限增长
const caseSnapshotKeep = 20

// NewStore 创建文件存储的用例库（单机试跑与单测用）
func NewStore(baseDir string, log logger.ILogger) *Store {
	return newStore(baseDir, repo.NewFileCaseRepository(baseDir, log), log)
}

// NewPGStore 创建 PostgreSQL 存储的用例库
//
// baseDir 仍指向本地用例目录：导入包里的脚本按相对路径引用，
// 文件树留在卷上，元数据与正文以数据库为准
//
// [EN] Creates the PostgreSQL-backed case store. baseDir still holds imported script trees.
func NewPGStore(db *repo.DB, baseDir string, log logger.ILogger) *Store {
	return newStore(baseDir, repo.NewPGCaseRepository(db), log)
}

// newStore 由具体存储实现构造用例库
func newStore(baseDir string, repository Repository, log logger.ILogger) *Store {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	store := &Store{
		baseDir: baseDir,
		repo:    repository,
		logger:  log,
		cases:   make(map[string]*model.Case),
	}
	if baseDir == "" {
		return store
	}
	// 快照与用例目录并列：既不会把快照自身扫进下一份快照，
	// 也能被同一个数据卷一起备份；数据库模式下快照由 pg_dump 负责
	if repository.FileBacked() {
		store.snapshots = snapshot.NewStore(filepath.Join(filepath.Dir(baseDir), "case-snapshots"))
	}
	if err := os.MkdirAll(filepath.Join(baseDir, repo.CaseWorkspacesDir), 0o755); err != nil {
		log.WarnKV("创建用例目录失败，用例库不可用", "dir", baseDir, "error", err)
	}
	store.load()
	// 存量用例统一升级为带 flow 段的积木结构，保证打开场景即可看到完整积木
	store.migrateLegacyFlows()
	return store
}

// BaseDir 用例根目录（工作区文件落盘位置）
func (s *Store) BaseDir() string { return s.baseDir }

// SetFolderChecker 注入目录存在性校验：挂了 PostgreSQL 才有目录树
func (s *Store) SetFolderChecker(fn func(string) bool) { s.folderExists = fn }

// SetFolderEnsurer 注入目录自动创建/复用能力：Swagger 导入按文档与标签自动归类
func (s *Store) SetFolderEnsurer(fn func(parentID, name string) (string, error)) {
	s.folderEnsurer = fn
}

// ensureImportFolder 按名称获取或创建目录；目录能力不可用或创建失败时退回空目录
func (s *Store) ensureImportFolder(parentID, name string) string {
	name = strings.TrimSpace(name)
	if name == "" || s.folderEnsurer == nil {
		return ""
	}
	id, err := s.folderEnsurer(strings.TrimSpace(parentID), name)
	if err != nil {
		if s.logger != nil {
			s.logger.WarnKV("自动创建导入目录失败", "parent_id", parentID, "name", name, "error", err)
		}
		return ""
	}
	return strings.TrimSpace(id)
}

// normalizeFolderID 校验用例归属的目录：空串表示未分组
//
// 目录树是数据库里的独立表，用例只存 folder_id；写入前校验一次，
// 避免目录被删除后留下指向不存在目录的用例
func (s *Store) normalizeFolderID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" || s.folderExists == nil {
		return id, nil
	}
	if !s.folderExists(id) {
		return "", fmt.Errorf("目录不存在，请刷新目录树后重试: %s", id)
	}
	return id, nil
}

// Location 用例数据的存储位置：数据库模式显示 PostgreSQL 地址
func (s *Store) Location() string { return s.repo.Location() }

// load 启动时载入用例元数据
//
// 用例是「上传一次、长期复用」的资产，Master 重启后必须还在；
// 单条损坏只跳过这一条并记日志，不影响其余用例
func (s *Store) load() {
	cases, err := s.repo.Load()
	if err != nil {
		s.logger.WarnKV("用例库载入失败", "location", s.repo.Location(), "error", err)
	}
	for _, c := range cases {
		if c == nil || c.ID == "" {
			continue
		}
		s.cases[c.ID] = c
	}
	s.logger.InfoKV("用例库已载入", "location", s.repo.Location(), "count", len(s.cases))
}

// List 返回全部用例，按目录与名称排序
func (s *Store) List() []*model.Case {
	s.mu.RLock()
	out := make([]*model.Case, 0, len(s.cases))
	for _, c := range s.cases {
		cp := *c
		out = append(out, &cp)
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].Folder != out[j].Folder {
			return out[i].Folder < out[j].Folder
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Get 查询单个用例
func (s *Store) Get(id string) (*model.Case, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.cases[id]
	if !ok {
		return nil, false
	}
	cp := *c
	return &cp, true
}

// Content 读取用例入口文件内容
//
// 以库里的正文为准；老数据没有正文时退回读文件，改完再保存一次就补齐
func (s *Store) Content(id string) (string, error) {
	c, ok := s.Get(id)
	if !ok {
		return "", fmt.Errorf("用例不存在: %s", id)
	}
	if c.Content != "" {
		return c.Content, nil
	}
	entry, err := s.EntryPath(id)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(entry)
	if err != nil {
		return "", fmt.Errorf("读取用例内容失败: %w", err)
	}
	return string(data), nil
}

// EntryPath 返回用例入口文件的绝对路径
//
// 入口文件始终落在工作区内，这里再校验一次相对路径，避免元数据被改写后
// 读到工作区之外的文件；数据库模式磁盘只是加载器的缓存，缺文件时按库里正文补写
func (s *Store) EntryPath(id string) (string, error) {
	c, ok := s.Get(id)
	if !ok {
		return "", fmt.Errorf("用例不存在: %s", id)
	}
	wsDir := s.workspaceDir(c.Workspace)
	if wsDir == "" {
		return "", fmt.Errorf("用例工作区缺失: %s", id)
	}
	entry := filepath.FromSlash(c.Entry)
	if !filepath.IsLocal(entry) {
		return "", fmt.Errorf("用例入口路径非法: %s", c.Entry)
	}
	full := filepath.Join(wsDir, entry)
	rel, err := filepath.Rel(wsDir, full)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("用例入口路径越界: %s", c.Entry)
	}
	s.materialize(full, c.Content)
	return full, nil
}

// materialize 把库里的正文补写到工作区：配置加载器只认文件路径，
// 大小一致就认为缓存有效，避免每次预检都重写一遍
func (s *Store) materialize(path, content string) {
	if content == "" {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() == int64(len(content)) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.logger.WarnKV("创建用例工作区失败", "path", path, "error", err)
		return
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		s.logger.WarnKV("补写用例文件失败", "path", path, "error", err)
	}
}

// Create 新建用例
func (s *Store) Create(req *consolepb.CreateCaseRequest) (*consolepb.CreateCaseResponse, error) {
	c, err := s.createCase(req)
	if err != nil {
		return nil, err
	}
	return &consolepb.CreateCaseResponse{Case: c.ToItem(nil)}, nil
}

func (s *Store) createCase(req *consolepb.CreateCaseRequest) (*model.Case, error) {
	content := req.GetContent()
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("用例内容不能为空")
	}
	folderID, err := s.normalizeFolderID(req.GetFolderId())
	if err != nil {
		return nil, err
	}
	s.autoSnapshot("新建用例：" + req.GetName())
	format := caseFormat(req.GetFilename(), content)
	entry := defaultEntryName(format)

	wsID := newCaseID("ws")
	wsDir := s.workspaceDir(wsID)
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建工作区失败: %w", err)
	}

	now := time.Now()
	c := &model.Case{
		ID:          newCaseID("case"),
		Name:        strings.TrimSpace(req.GetName()),
		Folder:      normalizeCaseFolder(req.GetFolder()),
		FolderID:    folderID,
		Tags:        normalizeCaseTags(req.GetTags()),
		Description: strings.TrimSpace(req.GetDescription()),
		Source:      "manual",
		Format:      format,
		Workspace:   wsID,
		Entry:       entry,
		Size:        int64(len(content)),
		CreatedAt:   now,
		UpdatedAt:   now,
		Content:     content,

		Level:             normalizeCaseLevel(req.GetLevel()),
		ReviewStatus:      firstNonEmptyText(req.GetReviewStatus(), caseReviewNone),
		LastExecuteResult: caseExecNone,
		EditType:          firstNonEmptyText(req.GetEditType(), caseEditSteps),
		Prerequisite:      strings.TrimSpace(req.GetPrerequisite()),
		Owner:             strings.TrimSpace(req.GetOwner()),
	}
	if c.Name == "" {
		c.Name = nameFromFilename(req.GetFilename())
	}
	if err := s.save(c); err != nil {
		_ = os.RemoveAll(wsDir)
		return nil, err
	}
	// 初始版本：之后每次提交都能和它对比，历史从「第一版」开始而不是从空白开始
	if _, err := s.appendRevision(c, content, "初始版本", 0); err != nil {
		s.logger.WarnKV("写入初始版本失败", "case_id", c.ID, "error", err)
	}
	return c, nil
}

// Update 更新用例（内容为空时只改元数据），等价于一次「保存」提交
func (s *Store) Update(req *consolepb.UpdateCaseRequest) (*consolepb.UpdateCaseResponse, error) {
	c, _, err := s.commit(&consolepb.CommitCaseRequest{
		CaseId:       req.GetCaseId(),
		Message:      "保存",
		Name:         req.GetName(),
		Folder:       req.GetFolder(),
		FolderId:     req.GetFolderId(),
		Tags:         req.GetTags(),
		Description:  req.GetDescription(),
		Content:      req.GetContent(),
		Level:        req.GetLevel(),
		ReviewStatus: req.GetReviewStatus(),
		EditType:     req.GetEditType(),
		Prerequisite: req.GetPrerequisite(),
		Owner:        req.GetOwner(),
	}, 0)
	if err != nil {
		return nil, err
	}
	return &consolepb.UpdateCaseResponse{Case: c.ToItem(nil)}, nil
}

// Delete 删除用例；工作区不再被任何用例引用时一并清理
func (s *Store) Delete(id string) error {
	s.autoSnapshot("删除用例：" + id)
	c, ok := s.Get(id)
	if !ok {
		return fmt.Errorf("用例不存在: %s", id)
	}
	if err := s.repo.Remove(id); err != nil {
		return fmt.Errorf("删除用例失败: %w", err)
	}
	if s.baseDir != "" {
		_ = os.RemoveAll(filepath.Join(s.baseDir, id))
	}

	s.mu.Lock()
	delete(s.cases, id)
	s.mu.Unlock()

	s.gcWorkspace(c.Workspace)
	return nil
}

// MoveFolder 只改用例归属目录，不产生新版本
//
// 批量整理目录时如果每份用例都追加一个「保存」版本，历史会被目录调整冲得全是噪音；
// 目录只是元数据，直接落盘即可
func (s *Store) MoveFolder(id, folderID string) (*model.Case, error) {
	c, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	normalized, err := s.normalizeFolderID(folderID)
	if err != nil {
		return nil, err
	}
	if c.FolderID == normalized {
		return c, nil
	}
	s.autoSnapshot("移动用例：" + c.Name)
	c.FolderID = normalized
	if err := s.save(c); err != nil {
		return nil, fmt.Errorf("保存用例失败: %w", err)
	}
	return c, nil
}

// MarkRun 记录用例最近一次试跑，用例列表据此展示「上次运行」
func (s *Store) MarkRun(id, taskID string) {
	c, ok := s.Get(id)
	if !ok {
		return
	}
	c.LastTaskID = taskID
	c.LastRunAt = time.Now()
	if err := s.save(c); err != nil {
		s.logger.WarnKV("记录用例运行失败", "case_id", id, "error", err)
	}
}

// Validate 预检用例：与真正下发共用 LoadFromFile
func (s *Store) Validate(id string) (*model.CaseValidation, error) {
	entry, err := s.EntryPath(id)
	if err != nil {
		return nil, err
	}
	content, _ := s.Content(id)

	result := &model.CaseValidation{}
	cfg, err := config.NewLoader().LoadFromFile(entry)
	if err != nil {
		result.Error = err.Error()
	} else {
		result.OK = true
		result.Protocol = string(cfg.Protocol)
		// 多 API 配置的完整地址在 apis[i].url 上，顶层 URL 为空时取第一个接口
		result.Target = cfg.URL
		if result.Target == "" && len(cfg.APIs) > 0 {
			result.Target = cfg.APIs[0].URL
		}
		result.Concurrency = cfg.Concurrency
		result.DurationSeconds = int64(cfg.Duration / time.Second)
		result.Requests = cfg.Requests
		result.APICount = len(cfg.APIs)
		result.VariableCount = len(cfg.Variables)
		if cfg.Script != nil && cfg.Script.Enabled() {
			result.HasScript = true
			result.ScriptEngine = cfg.Script.EngineName()
		}
		for i := range cfg.APIs {
			if cfg.APIs[i].Script.Enabled() {
				result.HasScript = true
			}
		}
	}
	if missing := missingEnvRefs(content); len(missing) > 0 {
		result.MissingEnv = missing
	}
	return result, nil
}

// CreateFromTask 把一次历史任务的配置转成用例
//
// 任务里保存的 ConfigData 就是下发到 Slave 的那份配置（连接信息已加密），
// 原样落成 JSON 用例即可，不需要再从本地仓库找原始文件
func (s *Store) CreateFromTask(task *proto.Task, name string) (*model.Case, error) {
	s.autoSnapshot("从运行记录转用例：" + name)
	if task == nil {
		return nil, fmt.Errorf("任务为空")
	}
	if len(task.ConfigData) == 0 {
		return nil, fmt.Errorf("任务没有可复用的配置")
	}
	// 直接落原始字节也能用，但格式化后才能在编辑器里读、改
	content := string(task.ConfigData)
	var decoded any
	if err := json.Unmarshal(task.ConfigData, &decoded); err == nil {
		if data, err := json.MarshalIndent(decoded, "", "  "); err == nil {
			content = string(data)
		}
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("运行 %s", shortTaskID(task.Id))
	}
	c, err := s.createCase(&consolepb.CreateCaseRequest{
		Name:     name,
		Folder:   "运行记录",
		Tags:     []string{"from-run"},
		Content:  content,
		Filename: "config.json",
	})
	if err != nil {
		return nil, err
	}
	c.Source = "run"
	c.Description = fmt.Sprintf("来自运行 %s（%s %s）", task.Id, task.Protocol, task.Target)
	c.LastTaskID = task.Id
	c.LastRunAt = pbmo.ProtoTimestampToTime(task.CreatedAt)
	if err := s.save(c); err != nil {
		return nil, err
	}
	return c, nil
}

// save 持久化用例元数据与正文，并同步内存副本
func (s *Store) save(c *model.Case) error {
	if err := s.repo.Save(c); err != nil {
		return err
	}
	s.mu.Lock()
	cp := *c
	s.cases[c.ID] = &cp
	s.mu.Unlock()
	return nil
}

// ===== 自动快照 =====

// ===== 导入辅助 =====

// ===== 小工具 =====

// ===== 版本 diff =====
