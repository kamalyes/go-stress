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
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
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
	"gopkg.in/yaml.v3"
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

// autoSnapshot 写操作前自动留快照；失败只告警，不阻断本次写入
func (s *Store) autoSnapshot(note string) {
	if s.snapshots == nil || s.baseDir == "" {
		return
	}
	manifest, changed, err := s.snapshots.SaveIfChanged(s.baseDir, note, caseSnapshotKeep)
	if err != nil {
		s.logger.WarnKV("用例自动快照失败，本次操作继续", "error", err)
		return
	}
	if changed {
		s.logger.InfoKV("已自动保存用例快照", "snapshot", manifest.ID, "note", note)
	}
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

// Commit 提交用例：落库内容与元数据，并追加一个版本
func (s *Store) Commit(req *consolepb.CommitCaseRequest) (*consolepb.CommitCaseResponse, error) {
	c, revision, err := s.commit(req, 0)
	if err != nil {
		return nil, err
	}
	return &consolepb.CommitCaseResponse{Case: c.ToItem(nil), Revision: revision.ToPB()}, nil
}

func (s *Store) commit(req *consolepb.CommitCaseRequest, revertOf int) (*model.Case, *model.CaseRevision, error) {
	id := req.GetCaseId()
	c, ok := s.Get(id)
	if !ok {
		return nil, nil, fmt.Errorf("用例不存在: %s", id)
	}
	// 目录留空表示移出目录（未分组）：控制台把当前目录一起提交，
	// 只有回滚这类内部调用需要显式带上原目录，见 Revert
	folderID, err := s.normalizeFolderID(req.GetFolderId())
	if err != nil {
		return nil, nil, err
	}
	s.autoSnapshot("提交用例：" + c.Name)

	content := req.GetContent()
	if strings.TrimSpace(content) == "" {
		// 只提元数据时沿用当前正文，快照仍然是完整的
		current, readErr := s.Content(id)
		if readErr != nil {
			return nil, nil, fmt.Errorf("读取用例内容失败: %w", readErr)
		}
		content = current
	}
	c.Content = content
	c.FolderID = folderID

	if name := strings.TrimSpace(req.GetName()); name != "" {
		c.Name = name
	}
	// 目录留空表示「不改动」：只改内容时不该把用例挪回根目录
	if strings.TrimSpace(req.GetFolder()) != "" {
		c.Folder = normalizeCaseFolder(req.GetFolder())
	}
	if req.GetTags() != nil {
		c.Tags = normalizeCaseTags(req.GetTags())
	}
	if req.GetDescription() != "" {
		c.Description = strings.TrimSpace(req.GetDescription())
	}
	// 用例属性：留空表示不改，避免只改正文时把等级、评审状态清空
	if level := normalizeCaseLevel(req.GetLevel()); level != "" {
		c.Level = level
	}
	if status := strings.TrimSpace(req.GetReviewStatus()); status != "" {
		c.ReviewStatus = status
	}
	if editType := strings.TrimSpace(req.GetEditType()); editType != "" {
		c.EditType = editType
	}
	if req.GetPrerequisite() != "" {
		c.Prerequisite = strings.TrimSpace(req.GetPrerequisite())
	}
	if owner := strings.TrimSpace(req.GetOwner()); owner != "" {
		c.Owner = owner
	}
	c.Size = int64(len(content))
	c.UpdatedAt = time.Now()

	message := strings.TrimSpace(req.GetMessage())
	if message == "" {
		message = "更新用例"
	}
	revision, err := s.appendRevision(c, content, message, revertOf)
	if err != nil {
		return nil, nil, err
	}
	if err := s.save(c); err != nil {
		return nil, nil, err
	}
	return c, revision, nil
}

// Revisions 返回用例的版本列表（旧 → 新）
func (s *Store) Revisions(id string) ([]model.CaseRevision, error) {
	if _, ok := s.Get(id); !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	return s.loadRevisions(id), nil
}

// RevisionContent 读取某个版本的完整内容
func (s *Store) RevisionContent(id string, seq int) (string, error) {
	if _, ok := s.Get(id); !ok {
		return "", fmt.Errorf("用例不存在: %s", id)
	}
	if seq <= 0 {
		return "", fmt.Errorf("版本号非法: %d", seq)
	}
	content, err := s.repo.RevisionContent(id, seq)
	if err != nil {
		return "", fmt.Errorf("读取版本 v%d 失败: %w", seq, err)
	}
	return content, nil
}

// Revert 回滚到指定版本：把旧内容写成一次新提交，历史保持线性可追溯
func (s *Store) Revert(req *consolepb.RevertCaseRequest) (*consolepb.RevertCaseResponse, error) {
	id := req.GetCaseId()
	seq := int(req.GetSeq())
	c, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	s.autoSnapshot("回滚用例：" + id)
	content, err := s.RevisionContent(id, seq)
	if err != nil {
		return nil, err
	}
	message := strings.TrimSpace(req.GetMessage())
	if message == "" {
		message = fmt.Sprintf("回滚到 v%d", seq)
	}
	// 回滚只换正文，目录归属沿用当前值（提交入参里空串表示移出目录）
	updated, revision, err := s.commit(&consolepb.CommitCaseRequest{
		CaseId:   id,
		Message:  message,
		Folder:   c.Folder,
		FolderId: c.FolderID,
		Content:  content,
	}, seq)
	if err != nil {
		return nil, err
	}
	return &consolepb.RevertCaseResponse{Case: updated.ToItem(nil), Revision: revision.ToPB()}, nil
}

// Diff 生成统一 diff；to 为 0 表示与当前工作副本比较
func (s *Store) Diff(id string, from, to int) (string, error) {
	if _, ok := s.Get(id); !ok {
		return "", fmt.Errorf("用例不存在: %s", id)
	}
	before := ""
	if from > 0 {
		content, err := s.RevisionContent(id, from)
		if err != nil {
			return "", err
		}
		before = content
	}
	after := ""
	if to > 0 {
		content, err := s.RevisionContent(id, to)
		if err != nil {
			return "", err
		}
		after = content
	} else {
		content, err := s.Content(id)
		if err != nil {
			return "", err
		}
		after = content
	}

	beforeLabel, afterLabel := "空", "工作副本"
	if from > 0 {
		beforeLabel = fmt.Sprintf("v%d", from)
	}
	if to > 0 {
		afterLabel = fmt.Sprintf("v%d", to)
	}
	return UnifiedDiff(before, after, beforeLabel, afterLabel), nil
}

// Preview 解析用例并给出结构化预览
func (s *Store) Preview(id string) (*model.CasePreview, error) {
	validation, err := s.Validate(id)
	if err != nil {
		return nil, err
	}
	preview := &model.CasePreview{Validation: *validation}
	if c, ok := s.Get(id); ok {
		preview.Name = c.Name
		preview.LastTaskID = c.LastTaskID
		preview.LastRunAt = c.LastRunAt
	}
	preview.RevisionCount = len(s.loadRevisions(id))

	entry, err := s.EntryPath(id)
	if err != nil {
		return nil, err
	}
	cfg, loadErr := config.NewLoader().LoadFromFile(entry)
	if loadErr != nil {
		// 解析失败时 validation 里已经有原因，这里只返回空结构
		return preview, nil
	}

	for i := range cfg.APIs {
		api := cfg.APIs[i]
		item := model.CasePreviewAPI{
			Name:      api.Name,
			Method:    api.Method,
			URL:       api.URL,
			Headers:   api.Headers,
			Body:      api.Body,
			DependsOn: api.DependsOn,
			Weight:    api.Weight,
			Repeat:    api.Repeat,
		}
		// 场景编排字段：仅一次 / 条件 / 等待时间（毫秒）
		item.Once = api.Once
		item.Condition = api.Condition
		if api.ThinkTime != nil {
			item.ThinkTimeMS = api.ThinkTime.Delay.Milliseconds()
		}
		// 接口没写 verify 时按公共断言展示：任务执行也是这个优先级
		rules := api.Verify
		if len(rules) == 0 && cfg.Verify != nil {
			rules = []config.VerifyConfig{*cfg.Verify}
		}
		item.Verify = previewVerifyRules(rules)
		item.Extractors = previewExtractors(api.Extractors)
		item.Processors = previewProcessors(cfg, &cfg.APIs[i])
		item.Ref = api.Ref
		item.RefVersion = api.RefVersion
		preview.APIs = append(preview.APIs, item)
	}
	if cfg.Script != nil && cfg.Script.Enabled() {
		preview.HasScript = true
		preview.ScriptEngine = cfg.Script.EngineName()
		// 脚本源码回给调试页：用户要看得到「调试时到底会跑哪段脚本」
		preview.ScriptRequest = cfg.Script.Request
		preview.ScriptResponse = cfg.Script.Response
		preview.ScriptFile = cfg.Script.File
		preview.ScriptResponseFile = cfg.Script.ResponseFile
	}
	for _, name := range sortedKeys(cfg.Variables) {
		preview.Variables = append(preview.Variables, name)
	}
	if len(cfg.Thresholds) > 0 {
		preview.Thresholds = cfg.Thresholds
	}
	for _, name := range sortedKeys(cfg.Connections) {
		preview.Connections = append(preview.Connections, name)
	}
	// 环境名给调试页做下拉：同一份用例换环境只换一个名字
	for _, name := range cfg.EnvironmentNames() {
		preview.Environments = append(preview.Environments, name)
	}
	return preview, nil
}

// FormatAssertValue 把期望值渲染成一行文本：对象/数组按 JSON 展开
//
// 预览与调试页都要展示断言期望值，这里的渲染规则是唯一的：
// 数字去掉多余小数位，对象/数组按 JSON 输出
//
// [EN] Renders an expected value as one line: numbers lose trailing zeros and
// [EN] objects/arrays fall back to JSON. Both the preview and the debug page use it.
func FormatAssertValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return fmt.Sprintf("%d", int64(v))
		}
		return fmt.Sprintf("%v", v)
	case int, int64, bool:
		return fmt.Sprintf("%v", v)
	default:
		if data, err := json.Marshal(v); err == nil {
			return string(data)
		}
		return fmt.Sprintf("%v", v)
	}
}

// FirstNonEmpty 返回第一个非空白的字符串，用于「入参优先、配置兜底」的取值顺序
// [EN] Returns the first non-blank string, the usual "input first, config fallback" order
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// previewVerifyRules 把断言规则压成前端展示用的摘要
func previewVerifyRules(rules []config.VerifyConfig) []model.CasePreviewVerify {
	if len(rules) == 0 {
		return nil
	}
	out := make([]model.CasePreviewVerify, 0, len(rules))
	for _, rule := range rules {
		out = append(out, model.CasePreviewVerify{
			Type:              string(rule.Type),
			JSONPath:          rule.JSONPath,
			Operator:          string(rule.Operator),
			Expect:            FormatAssertValue(rule.Expect),
			Description:       rule.Description,
			ContinueOnFailure: rule.ContinueOnFailure,
		})
	}
	return out
}

// previewProcessors 汇总前置/后置处理器：顶层与接口级合并，与执行期顺序一致
func previewProcessors(cfg *config.Config, api *config.APIConfig) *model.CasePreviewProcessors {
	if cfg == nil || api == nil {
		return nil
	}
	pre := append(append([]config.ProcessorConfig{}, cfg.PreProcessors...), api.PreProcessors...)
	post := append(append([]config.ProcessorConfig{}, cfg.PostProcessors...), api.PostProcessors...)
	if len(pre) == 0 && len(post) == 0 {
		return nil
	}
	out := &model.CasePreviewProcessors{Pre: summarizeProcessors(pre), Post: summarizeProcessors(post)}
	return out
}

// summarizeProcessors 单个处理器只留展示需要的几项
func summarizeProcessors(list []config.ProcessorConfig) []model.CasePreviewProcessor {
	if len(list) == 0 {
		return nil
	}
	out := make([]model.CasePreviewProcessor, 0, len(list))
	for _, item := range list {
		// 处理器类型不同，能代表「做什么」的字段也不同，取第一个非空即可
		statement := FirstNonEmpty(item.Query, item.Command, item.Topic)
		out = append(out, model.CasePreviewProcessor{
			Name:      item.Name,
			Type:      string(item.Type),
			OnError:   string(item.OnError),
			Output:    item.Output,
			Statement: statement,
		})
	}
	return out
}

// previewExtractors 把后置提取器压成前端回显用的摘要
func previewExtractors(list []config.ExtractorConfig) []model.CasePreviewExtractor {
	if len(list) == 0 {
		return nil
	}
	out := make([]model.CasePreviewExtractor, 0, len(list))
	for _, item := range list {
		out = append(out, model.CasePreviewExtractor{
			Name:     item.Name,
			Type:     string(item.Type),
			Source:   string(item.Source),
			JSONPath: item.JSONPath,
			Regex:    item.Regex,
			Header:   item.Header,
			Default:  item.Default,
		})
	}
	return out
}

// filterAPIsByName 只保留指定接口及其依赖链
//
// 「用这个接口压测」不是简单地把 APIs 切成一条：被压的接口可能需要先拿到
// 登录态或上游 ID，依赖链一起留下才跑得通，其余接口才真正剔除
func FilterAPIsByName(cfg *config.Config, name string) error {
	if len(cfg.APIs) == 0 {
		return fmt.Errorf("用例没有 apis 段，无法按接口压测")
	}
	byName := make(map[string]config.APIConfig, len(cfg.APIs))
	for _, api := range cfg.APIs {
		byName[api.Name] = api
	}
	if _, ok := byName[name]; !ok {
		return fmt.Errorf("用例里没有名为 %s 的接口", name)
	}

	keep := make(map[string]struct{}, len(cfg.APIs))
	var walk func(current string)
	walk = func(current string) {
		if _, ok := keep[current]; ok {
			return
		}
		api, ok := byName[current]
		if !ok {
			return
		}
		keep[current] = struct{}{}
		for _, dep := range api.DependsOn {
			walk(dep)
		}
	}
	walk(name)

	filtered := make([]config.APIConfig, 0, len(keep))
	for _, api := range cfg.APIs {
		if _, ok := keep[api.Name]; ok {
			filtered = append(filtered, api)
		}
	}
	cfg.APIs = filtered
	return nil
}

// appendRevision 落库一个版本快照
func (s *Store) appendRevision(c *model.Case, content, message string, revertOf int) (*model.CaseRevision, error) {
	revisions := s.loadRevisions(c.ID)
	seq := 1
	if len(revisions) > 0 {
		seq = revisions[len(revisions)-1].Seq + 1
	}

	revision := model.CaseRevision{
		Seq:       seq,
		Message:   message,
		CreatedAt: time.Now(),
		Size:      int64(len(content)),
		RevertOf:  revertOf,
	}
	if err := s.repo.AppendRevision(c.ID, revision, content); err != nil {
		return nil, err
	}
	return &revision, nil
}

// loadRevisions 读取版本列表；不存在时返回空列表
func (s *Store) loadRevisions(id string) []model.CaseRevision {
	revisions, err := s.repo.Revisions(id)
	if err != nil {
		s.logger.WarnKV("载入用例版本失败", "case_id", id, "error", err)
		return nil
	}
	return revisions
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

// ImportZip 导入 zip 包（保留包内相对目录结构，脚本引用因此仍然有效）
func (s *Store) ImportZip(req *consolepb.ImportCasesZipRequest) (*consolepb.ImportCasesResult, error) {
	if s.baseDir == "" {
		return nil, fmt.Errorf("用例目录未配置，无法导入")
	}
	data := req.GetFile()
	if len(data) == 0 {
		return nil, fmt.Errorf("zip 文件为空")
	}
	if int64(len(data)) > CaseMaxUploadBytes {
		return nil, fmt.Errorf("zip 文件过大（上限 %d MB）", CaseMaxUploadBytes>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("解析 zip 失败: %w", err)
	}

	wsID := newCaseID("ws")
	wsDir := s.workspaceDir(wsID)
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建工作区失败: %w", err)
	}
	if err := extractZip(zr, wsDir); err != nil {
		_ = os.RemoveAll(wsDir)
		return nil, err
	}
	result, err := s.importWorkspace(wsID, wsDir, req.GetFolder(), req.GetFolderId(), req.GetTags(), "zip")
	if err != nil || len(result.Cases) == 0 {
		_ = os.RemoveAll(wsDir)
		return result, err
	}
	return result, nil
}

// ImportGit 从 Git 仓库导入（浅克隆后按 zip 导入的同一套规则识别配置）
func (s *Store) ImportGit(ctx context.Context, req *consolepb.ImportCasesGitRequest) (*consolepb.ImportCasesResult, error) {
	repoURL := strings.TrimSpace(req.GetUrl())
	if repoURL == "" {
		return nil, fmt.Errorf("仓库地址不能为空")
	}
	if !isSupportedGitURL(repoURL) {
		return nil, fmt.Errorf("仅支持 https:// / http:// / ssh:// / git@ 形式的仓库地址")
	}

	wsID := newCaseID("ws")
	wsDir := s.workspaceDir(wsID)
	if err := os.MkdirAll(filepath.Dir(wsDir), 0o755); err != nil {
		return nil, fmt.Errorf("创建工作区失败: %w", err)
	}

	args := []string{"clone", "--depth", "1"}
	if ref := strings.TrimSpace(req.GetRef()); ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, repoURL, wsDir)

	cmd := exec.CommandContext(ctx, "git", args...)
	// 禁止交互式输入口令：CI / 容器里没人能敲密码，卡住不如立刻失败
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(wsDir)
		return nil, fmt.Errorf("git clone 失败: %v: %s", err, truncateText(string(output), 400))
	}
	// 克隆下来的 .git 目录对用例没有意义，删掉避免被扫描与占磁盘
	_ = os.RemoveAll(filepath.Join(wsDir, ".git"))

	result, err := s.importWorkspace(wsID, wsDir, req.GetFolder(), req.GetFolderId(), req.GetTags(), "git")
	if err != nil || len(result.Cases) == 0 {
		_ = os.RemoveAll(wsDir)
		return result, err
	}
	return result, nil
}

// importWorkspace 在工作区里识别压测配置并逐一建成用例
func (s *Store) importWorkspace(wsID, wsDir, folder, folderID string, tags []string, source string) (*consolepb.ImportCasesResult, error) {
	// 一批导入只留一份快照：逐个用例快照会把同一批内容复制几十份
	s.autoSnapshot("导入用例：" + source)
	entries, skipped, scanned := discoverCaseEntries(wsDir)
	result := &consolepb.ImportCasesResult{Workspace: wsID, Skipped: skipped, Scanned: int32(scanned)}
	if len(entries) == 0 {
		return result, fmt.Errorf("压缩包内没有识别到压测配置（需包含 protocol / apis / host / url 等字段）")
	}

	prefix := commonDirPrefix(entries)
	if source == "" {
		source = "zip"
	}

	now := time.Now()
	for _, entry := range entries {
		full := filepath.Join(wsDir, filepath.FromSlash(entry))
		info, statErr := os.Stat(full)
		if statErr != nil || info.IsDir() {
			continue
		}
		sub := path.Dir(entry)
		if prefix != "" {
			sub = strings.TrimPrefix(strings.TrimPrefix(sub, prefix), "/")
		}
		if sub == "." {
			sub = ""
		}
		// 公共前缀被完全剥掉时（例如只有一份配置、或全部配置同目录），
		// 保留原目录的最后一节，否则树里所有用例都会掉到根目录
		if sub == "" {
			if dir := path.Dir(entry); dir != "." && dir != "/" {
				sub = path.Base(dir)
			}
		}
		// 正文同时进一份到用例记录：工作区磁盘保留完整文件树（脚本引用仍按相对路径），
		// 换机器恢复时不必再依赖旧磁盘上的入口文件
		content, _ := os.ReadFile(full)
		c := &model.Case{
			ID:        newCaseID("case"),
			Name:      nameFromFilename(entry),
			Folder:    normalizeCaseFolder(joinCaseFolder(folder, sub)),
			FolderID:  folderID,
			Tags:      normalizeCaseTags(append([]string{source}, tags...)),
			Source:    source,
			Format:    caseFormat(entry, ""),
			Workspace: wsID,
			Entry:     entry,
			Size:      info.Size(),
			CreatedAt: now,
			UpdatedAt: now,
			Content:   string(content),
		}
		if err := s.save(c); err != nil {
			s.logger.WarnKV("写入用例失败，已跳过", "entry", entry, "error", err)
			continue
		}
		result.Cases = append(result.Cases, c.ToItem(nil))
	}
	if len(result.Cases) == 0 {
		return result, fmt.Errorf("没有可导入的用例")
	}
	s.logger.InfoKV("用例导入完成", "workspace", wsID, "imported", len(result.Cases), "scanned", scanned)
	return result, nil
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

// workspaceDir 工作区绝对路径；baseDir 为空时返回空串
func (s *Store) workspaceDir(wsID string) string {
	if s.baseDir == "" || wsID == "" {
		return ""
	}
	if !filepath.IsLocal(wsID) {
		return ""
	}
	return filepath.Join(s.baseDir, repo.CaseWorkspacesDir, wsID)
}

// gcWorkspace 没有用例再引用该工作区时删除它
func (s *Store) gcWorkspace(wsID string) {
	if wsID == "" {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.cases {
		if c.Workspace == wsID {
			return
		}
	}
	if dir := s.workspaceDir(wsID); dir != "" {
		if err := os.RemoveAll(dir); err != nil {
			s.logger.WarnKV("清理用例工作区失败", "workspace", wsID, "error", err)
		}
	}
}

// ===== 自动快照 =====

// snapshotUnavailable 文件快照不可用时的提示：数据库模式下元数据在库里，
// 文件快照回滚不会带走数据库，宁可明确拒绝也不要给出「回滚成功」的假象
func (s *Store) snapshotUnavailable() error {
	if s.repo != nil && !s.repo.FileBacked() {
		return fmt.Errorf("用例已切换 PostgreSQL 存储，整库快照请使用数据库备份（pg_dump），文件快照仅文件模式可用")
	}
	return fmt.Errorf("用例库未启用快照")
}

// Snapshots 列出用例库的自动快照（按时间倒序）
func (s *Store) Snapshots() ([]*snapshot.Manifest, error) {
	if s.snapshots == nil {
		return nil, s.snapshotUnavailable()
	}
	return s.snapshots.List(s.baseDir)
}

// SnapshotDiff 对比某份快照与当前用例库
func (s *Store) SnapshotDiff(id string) ([]snapshot.Change, error) {
	if s.snapshots == nil {
		return nil, s.snapshotUnavailable()
	}
	return s.snapshots.Diff(id)
}

// RestoreSnapshot 整库回滚到某份快照
//
// prune=true：快照之后新导入的用例与工作区一并删除，整库回到快照那一刻；
// 回滚前 snapshot.Restore 会先把当前状态存成安全快照，误回滚还能退回来
func (s *Store) RestoreSnapshot(id string) (*snapshot.RestoreResult, error) {
	if s.snapshots == nil {
		return nil, s.snapshotUnavailable()
	}
	result, err := s.snapshots.Restore(id, true)
	if err != nil {
		return nil, err
	}
	// 文件已被整批覆盖，内存里的元数据必须重新扫描，否则列表还是回滚前的内容
	s.reload()
	return result, nil
}

// reload 清空并重新载入用例元数据
func (s *Store) reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cases = make(map[string]*model.Case)
	s.load()
}

// ===== 导入辅助 =====

// discoverCaseEntries 扫描工作区里的压测配置
//
// 只按「结构特征」判断而不是强行用 Loader 解析：很多配置的 host 来自环境变量，
// 在 Master 上直接解析会因为 URL 为空而失败，但文件本身完全有效；
// 是否真的能跑由用例预检回答
func discoverCaseEntries(root string) (entries []string, skipped []*consolepb.CaseImportSkip, scanned int) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "__pycache__" ||
				name == ".venv" || name == "venv" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		// 下划线开头的是公共基线（供 extends 引用），不作为用例导入：
		// 基线通常没有 apis，混进树里只会多出一条必然预检失败的条目
		if strings.HasPrefix(d.Name(), "_") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".yaml" && ext != ".yml" && ext != ".json" {
			return nil
		}
		scanned++
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if ok, reason := looksLikeStressConfig(p, ext); !ok {
			if len(skipped) < caseMaxSkipReport {
				skipped = append(skipped, &consolepb.CaseImportSkip{File: rel, Reason: reason})
			}
			return nil
		}
		entries = append(entries, rel)
		return nil
	})
	sort.Strings(entries)
	return entries, skipped, scanned
}

// looksLikeStressConfig 判断文件是否像一份压测配置
func looksLikeStressConfig(p, ext string) (bool, string) {
	data, err := os.ReadFile(p)
	if err != nil {
		return false, "无法读取"
	}
	if len(data) == 0 {
		return false, "空文件"
	}

	var raw map[string]any
	switch ext {
	case ".json":
		if err := json.Unmarshal(data, &raw); err != nil {
			return false, "不是合法的 JSON 对象"
		}
	default:
		if err := yaml.Unmarshal(data, &raw); err != nil {
			return false, "不是合法的 YAML"
		}
	}
	if len(raw) == 0 {
		return false, "内容为空"
	}

	hits := 0
	for _, key := range []string{"protocol", "apis", "host", "url", "concurrency"} {
		if _, ok := raw[key]; ok {
			hits++
		}
	}
	if hits < 2 {
		return false, "缺少压测配置特征字段"
	}
	return true, ""
}

// extractZip 安全解压：拒绝越界路径、符号链接，并限制文件数与总大小
func extractZip(zr *zip.Reader, dest string) error {
	var total int64
	var count int
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if name == "" || strings.HasPrefix(name, "__MACOSX/") || strings.HasSuffix(name, "/.DS_Store") {
			continue
		}
		if hasBlockedSegment(name) {
			continue
		}
		rel := strings.TrimPrefix(path.Clean("/"+name), "/")
		if rel == "" || rel == "." {
			continue
		}
		// filepath.IsLocal 会拒绝 .. 与绝对路径，是防 zip slip 的第一道闸
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			continue
		}

		mode := f.FileInfo().Mode()
		if mode&os.ModeSymlink != 0 {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("创建目录失败: %w", err)
			}
			continue
		}

		count++
		if count > caseMaxFileCount {
			return fmt.Errorf("zip 文件数超过上限 %d", caseMaxFileCount)
		}
		total += int64(f.UncompressedSize64)
		if total > caseMaxExtractBytes {
			return fmt.Errorf("zip 解压后大小超过上限 %d MB", caseMaxExtractBytes>>20)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建目录失败: %w", err)
		}
		if err := writeZipFile(f, target); err != nil {
			return err
		}
	}
	return nil
}

// writeZipFile 解出单个文件
func writeZipFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", f.Name, err)
	}
	defer rc.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("写入 %s 失败: %w", target, err)
	}
	defer out.Close()
	if _, err := io.Copy(out, io.LimitReader(rc, caseMaxExtractBytes)); err != nil {
		return fmt.Errorf("解压 %s 失败: %w", f.Name, err)
	}
	return nil
}

// hasBlockedSegment 版本库 / 依赖目录整段跳过
func hasBlockedSegment(name string) bool {
	for _, seg := range strings.Split(name, "/") {
		switch seg {
		case ".git", "node_modules", "__pycache__", ".venv", "venv":
			return true
		}
	}
	return false
}

// commonDirPrefix 求所有入口文件的公共目录前缀
//
// 上传整个仓库时包内通常还有一层仓库名，直接把它当目录会让树多出一级
// 「linmi-stress」；这里剥掉公共前缀，目录树从配置真正所在的分类开始
func commonDirPrefix(entries []string) string {
	prefix := ""
	for _, entry := range entries {
		dir := path.Dir(entry)
		if dir == "." {
			return ""
		}
		if prefix == "" {
			prefix = dir
			continue
		}
		prefixSegs := strings.Split(prefix, "/")
		segs := strings.Split(dir, "/")
		n := 0
		for n < len(prefixSegs) && n < len(segs) && prefixSegs[n] == segs[n] {
			n++
		}
		prefix = strings.Join(prefixSegs[:n], "/")
		if prefix == "" {
			return ""
		}
	}
	return prefix
}

// ===== 小工具 =====

// newCaseID 生成用例 / 工作区 ID
func newCaseID(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		// 随机源不可用时退化到纳秒时间戳：ID 只需唯一，不需要可预测性
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

// caseFormat 判断内容格式：优先看扩展名，其次看首字符
func caseFormat(filename, content string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	}
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "{") {
		return "json"
	}
	return "yaml"
}

// defaultEntryName 入口文件名，加载器按扩展名选择解析器
func defaultEntryName(format string) string {
	if format == "json" {
		return "config.json"
	}
	return caseDefaultEntry
}

// nameFromFilename 从文件名生成默认用例名
func nameFromFilename(filename string) string {
	base := path.Base(strings.TrimSpace(filename))
	if base == "" || base == "." || base == "/" {
		return "未命名用例"
	}
	name := strings.TrimSuffix(base, path.Ext(base))
	if strings.TrimSpace(name) == "" {
		return "未命名用例"
	}
	return name
}

// normalizeCaseFolder 统一目录写法：去掉首尾斜杠，空串表示根目录
func normalizeCaseFolder(folder string) string {
	folder = strings.TrimSpace(strings.ReplaceAll(folder, "\\", "/"))
	return strings.Trim(folder, "/")
}

// joinCaseFolder 拼接父目录与子目录
func joinCaseFolder(parent, child string) string {
	parts := make([]string, 0, 2)
	for _, part := range []string{parent, child} {
		if normalized := normalizeCaseFolder(part); normalized != "" {
			parts = append(parts, normalized)
		}
	}
	return strings.Join(parts, "/")
}

// 用例属性的默认值与取值，对齐 MeterSphere 功能用例的固定选项
const (
	caseReviewNone = "未评审"   // 新建用例的初始评审状态
	caseExecNone   = "未执行"   // 从未运行过的用例
	caseEditSteps  = "steps" // 步骤模式：按步骤描述用例
	caseEditText   = "text"  // 文本模式：一段自由文本描述
)

// normalizeCaseLevel 用例等级只接受 P0~P3，其余视为未设置
func normalizeCaseLevel(raw string) string {
	level := strings.ToUpper(strings.TrimSpace(raw))
	switch level {
	case "P0", "P1", "P2", "P3":
		return level
	}
	return ""
}

// firstNonEmptyText 取第一个非空值，用于补齐默认属性
func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// normalizeCaseTags 去重并去掉首尾空白
func normalizeCaseTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

// missingEnvRefs 配置里引用但当前进程没有的环境变量
func missingEnvRefs(content string) []string {
	matches := envRefPattern.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	var missing []string
	for _, m := range matches {
		name := m[1]
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if _, ok := os.LookupEnv(name); !ok {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return missing
}

// isSupportedGitURL 限制仓库协议，避免被当作本地路径或任意命令参数
func isSupportedGitURL(raw string) bool {
	if strings.HasPrefix(raw, "-") {
		return false
	}
	for _, prefix := range []string{"https://", "http://", "ssh://", "git@"} {
		if strings.HasPrefix(raw, prefix) {
			return true
		}
	}
	return false
}

// shortTaskID 任务 ID 的短展示形式
func shortTaskID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

// ===== 版本 diff =====

// diffOp 一行 diff 结果：' ' 相同、'-' 删除、'+' 新增
type diffOp struct {
	kind byte
	text string
}

// unifiedDiff 生成统一 diff（带 3 行上下文）
//
// 不引入第三方 diff 库：用例配置通常只有几百行，LCS 足够，
// 也避免为一个展示功能扩大依赖面
func UnifiedDiff(before, after, beforeLabel, afterLabel string) string {
	a := splitDiffLines(before)
	b := splitDiffLines(after)
	if len(a) > caseDiffMaxLines || len(b) > caseDiffMaxLines {
		return fmt.Sprintf("变更行数过多（%d → %d 行），已跳过逐行 diff", len(a), len(b))
	}
	ops := lcsDiff(a, b)

	changed := make([]int, 0, len(ops))
	for index, op := range ops {
		if op.kind != ' ' {
			changed = append(changed, index)
		}
	}
	if len(changed) == 0 {
		return fmt.Sprintf("--- %s\n+++ %s\n（内容一致）\n", beforeLabel, afterLabel)
	}

	const context = 3
	type span struct{ start, end int }
	spans := make([]span, 0, len(changed))
	for _, index := range changed {
		start, end := index-context, index+context
		if start < 0 {
			start = 0
		}
		if end >= len(ops) {
			end = len(ops) - 1
		}
		if len(spans) > 0 && start <= spans[len(spans)-1].end+1 {
			if end > spans[len(spans)-1].end {
				spans[len(spans)-1].end = end
			}
			continue
		}
		spans = append(spans, span{start: start, end: end})
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", beforeLabel, afterLabel)
	for _, sp := range spans {
		aStart, bStart := 1, 1
		for i := 0; i < sp.start; i++ {
			if ops[i].kind != '+' {
				aStart++
			}
			if ops[i].kind != '-' {
				bStart++
			}
		}
		aCount, bCount := 0, 0
		for i := sp.start; i <= sp.end; i++ {
			if ops[i].kind != '+' {
				aCount++
			}
			if ops[i].kind != '-' {
				bCount++
			}
		}
		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", aStart, aCount, bStart, bCount)
		for i := sp.start; i <= sp.end; i++ {
			sb.WriteByte(ops[i].kind)
			sb.WriteString(ops[i].text)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// lcsDiff 用最长公共子序列逐行比较
func lcsDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				dp[i][j] = dp[i+1][j+1] + 1
			case dp[i+1][j] >= dp[i][j+1]:
				dp[i][j] = dp[i+1][j]
			default:
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{'+', b[j]})
	}
	return ops
}

// splitDiffLines 按行切分并去掉末尾的空行
func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// sortedKeys 返回有序的 map 键
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// truncateText 截断过长的错误输出
func truncateText(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}
