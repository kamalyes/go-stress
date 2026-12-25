/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\cases\service.go
 * @Description: 用例领域服务：用例增删改查、版本、预检与预览的 RPC 实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/model"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/swagger"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// Settings 用例 RPC 服务构造参数
//
// [EN] Dependencies of the case RPC service.
type Settings struct {
	Store            *coretestcase.Store
	ApiDefs          *apidef.APIDefStore
	Secrets          coretestcase.SecretStore
	Runs             coretestcase.RunLookup
	Tasks            coretestcase.TaskLookup
	Runtime          coretestcase.TaskRuntime
	Logger           logger.ILogger
	CaseReferences   func(caseID string) []*consolepb.CaseReference
	SwaggerSchedules *swagger.SwaggerScheduleStore
}

// Service 用例 RPC 服务：只做请求校验与协议转换，领域规则在 internal/core/testcase
//
// [EN] Case RPC service: request checks and protocol conversion only; domain rules live in
// [EN] internal/core/testcase.
type Service struct {
	consolepb.UnimplementedCaseServiceServer

	store            *coretestcase.Store
	apiDefs          *apidef.APIDefStore
	secrets          coretestcase.SecretStore
	runs             coretestcase.RunLookup
	tasks            coretestcase.TaskLookup
	runtime          coretestcase.TaskRuntime
	logger           logger.ILogger
	caseReferences   func(caseID string) []*consolepb.CaseReference
	swaggerSchedules *swagger.SwaggerScheduleStore
	swaggerSyncs     sync.Map
}

// CaseStore 返回底层用例库：需求评审转正式用例与用例资产接口在服务层外直接读写
//
// [EN] Exposes the underlying case store for requirement conversion and asset APIs.
func (s *Service) CaseStore() *coretestcase.Store { return s.store }

// APIDefs 接口定义存储：供资产图等只读场景使用
//
// [EN] Exposes the API definition store for read-only consumers such as the asset graph.
func (s *Service) APIDefs() *apidef.APIDefStore { return s.apiDefs }

// New 创建用例 RPC 服务
//
// [EN] Creates the case RPC service.
func New(settings Settings) *Service {
	return &Service{
		store:            settings.Store,
		apiDefs:          settings.ApiDefs,
		secrets:          settings.Secrets,
		runs:             settings.Runs,
		tasks:            settings.Tasks,
		runtime:          settings.Runtime,
		logger:           settings.Logger,
		caseReferences:   settings.CaseReferences,
		swaggerSchedules: settings.SwaggerSchedules,
	}
}

// defs 接口定义存储
func (s *Service) defs() *apidef.APIDefStore {
	return s.apiDefs
}

// secretHas 凭证库是否提供该变量
func (s *Service) secretHas(key string) bool {
	if s.secrets == nil {
		return false
	}
	return s.secrets.Has(key)
}

// reportURL 任务对应报告地址
func (s *Service) reportURL(taskID string) (string, bool) {
	if s.runs == nil {
		return "", false
	}
	rec, ok := s.runs.Get(taskID)
	if !ok || rec == nil || rec.ReportUrl == "" {
		return "", false
	}
	return rec.ReportUrl, true
}

// invalid 把领域失败映射成参数错误
//
// [EN] Maps a domain failure onto an invalid-argument business error.
func invalid(err error) error {
	if err == nil {
		return nil
	}
	return bizerr.CaseInvalid.Err(bizerr.Args{"message": err.Error()})
}

// caseNotFound 用例不存在错误
//
// [EN] Returns the case-not-found business error.
func caseNotFound(id string) error {
	return bizerr.CaseNotFound.Err(bizerr.Args{"id": id})
}

// previewPB 用定义库、凭证库与运行记录补齐预览，再转换为协议
//
// [EN] Enriches a preview from definitions, secrets and runs, then converts it to the protocol.
func (s *Service) previewPB(p *model.CasePreview) *consolepb.CasePreview {
	if p == nil {
		return nil
	}
	s.annotateEnv(&p.Validation)
	if p.LastTaskID != "" && p.ReportURL == "" {
		if reportURL, ok := s.reportURL(p.LastTaskID); ok {
			p.ReportURL = reportURL
		}
	}
	if defs := s.defs(); defs != nil {
		for i := range p.APIs {
			api := &p.APIs[i]
			if api.Ref == "" {
				continue
			}
			def, ok := defs.Get(api.Ref)
			if !ok || def == nil {
				api.RefDeleted = true
				continue
			}
			api.RefName = def.Name
			api.RefStale = api.RefVersion < def.Version
		}
	}
	return p.ToPB()
}

// annotateEnv 预检缺失的环境变量若已在凭证库提供，则移到 provided_env
//
// [EN] Moves missing env names to provided_env when the secret store has them.
func (s *Service) annotateEnv(validation *model.CaseValidation) {
	if validation == nil || len(validation.MissingEnv) == 0 || s.secrets == nil {
		return
	}
	missing := make([]string, 0, len(validation.MissingEnv))
	for _, name := range validation.MissingEnv {
		if s.secretHas(name) {
			validation.ProvidedEnv = append(validation.ProvidedEnv, name)
			continue
		}
		missing = append(missing, name)
	}
	validation.MissingEnv = missing
}

// ListCases 用例列表
//
// [EN] Lists cases with lightweight parsed fields.
func (s *Service) ListCases(_ context.Context, _ *consolepb.ListCasesRequest) (*consolepb.ListCasesResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	items := s.store.ListItems(s.defs())
	return model.ListCasesToPB(items, s.store.BaseDir(), s.store.Location()), nil
}

// CreateCase 新建用例
//
// [EN] Creates a case.
func (s *Service) CreateCase(_ context.Context, req *consolepb.CreateCaseRequest) (*consolepb.CreateCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	out, err := s.store.Create(req)
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// GetCase 用例详情
//
// [EN] Gets a case with its content.
func (s *Service) GetCase(_ context.Context, req *consolepb.GetCaseRequest) (*consolepb.GetCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	c, ok := s.store.Get(id)
	if !ok {
		return nil, caseNotFound(id)
	}
	content, err := s.store.Content(id)
	if err != nil {
		return nil, invalid(err)
	}
	return &consolepb.GetCaseResponse{Case: c.ToItem(nil), Content: content}, nil
}

// UpdateCase 更新用例
//
// [EN] Updates a case.
func (s *Service) UpdateCase(_ context.Context, req *consolepb.UpdateCaseRequest) (*consolepb.UpdateCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	if !s.store.HasCase(id) {
		return nil, caseNotFound(id)
	}
	out, err := s.store.Update(req)
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// DeleteCase 删除用例
//
// [EN] Deletes a case.
func (s *Service) DeleteCase(_ context.Context, req *consolepb.DeleteCaseRequest) (*consolepb.DeleteCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	if !s.store.HasCase(id) {
		return nil, caseNotFound(id)
	}
	if err := s.store.Delete(id); err != nil {
		return nil, invalid(err)
	}
	return &consolepb.DeleteCaseResponse{Message: "用例已删除"}, nil
}

// ValidateCase 预检用例
//
// [EN] Validates a case and annotates environment variables from the secret store.
func (s *Service) ValidateCase(_ context.Context, req *consolepb.ValidateCaseRequest) (*consolepb.CaseValidation, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	result, err := s.store.Validate(id)
	if err != nil {
		if !s.store.HasCase(id) {
			return nil, caseNotFound(id)
		}
		return nil, invalid(err)
	}
	s.annotateEnv(result)
	return result.ToPB(), nil
}

// CommitCase 提交用例并生成版本
//
// [EN] Commits a case and creates a revision.
func (s *Service) CommitCase(_ context.Context, req *consolepb.CommitCaseRequest) (*consolepb.CommitCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	if !s.store.HasCase(id) {
		return nil, caseNotFound(id)
	}
	out, err := s.store.Commit(req)
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// ListCaseRevisions 用例版本列表
//
// [EN] Lists case revisions.
func (s *Service) ListCaseRevisions(_ context.Context, req *consolepb.ListCaseRevisionsRequest) (*consolepb.ListCaseRevisionsResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	if !s.store.HasCase(id) {
		return nil, caseNotFound(id)
	}
	revisions, err := s.store.Revisions(id)
	if err != nil {
		return nil, invalid(err)
	}
	return &consolepb.ListCaseRevisionsResponse{Revisions: model.CaseRevisionsToPB(revisions)}, nil
}

// DiffCase 版本对比
//
// [EN] Diffs two revisions of a case.
func (s *Service) DiffCase(_ context.Context, req *consolepb.DiffCaseRequest) (*consolepb.DiffCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	from, to := int(req.GetFrom()), int(req.GetTo())
	diff, err := s.store.Diff(req.GetCaseId(), from, to)
	if err != nil {
		return nil, invalid(err)
	}
	return &consolepb.DiffCaseResponse{Diff: diff, From: int32(from), To: int32(to)}, nil
}

// RevertCase 回滚到指定版本
//
// [EN] Reverts a case to a revision.
func (s *Service) RevertCase(_ context.Context, req *consolepb.RevertCaseRequest) (*consolepb.RevertCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	if !s.store.HasCase(id) {
		return nil, caseNotFound(id)
	}
	out, err := s.store.Revert(req)
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// PreviewCase 用例预览
//
// [EN] Previews a parsed case.
func (s *Service) PreviewCase(_ context.Context, req *consolepb.PreviewCaseRequest) (*consolepb.CasePreview, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	preview, err := s.store.Preview(id)
	if err != nil {
		if !s.store.HasCase(id) {
			return nil, caseNotFound(id)
		}
		return nil, invalid(err)
	}
	return s.previewPB(preview), nil
}

// BatchDeleteCases 批量删除用例
//
// [EN] Deletes multiple cases, collecting per-id failures.
func (s *Service) BatchDeleteCases(_ context.Context, req *consolepb.BatchDeleteCasesRequest) (*consolepb.CaseBatchResult, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if len(req.GetIds()) == 0 {
		return nil, invalid(errors.New("请选择要删除的用例"))
	}
	result := &consolepb.CaseBatchResult{Failed: make(map[string]string)}
	for _, raw := range req.GetIds() {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if err := s.store.Delete(id); err != nil {
			result.Failed[id] = err.Error()
			continue
		}
		result.Deleted = append(result.Deleted, id)
	}
	return result, nil
}

// BatchMoveCases 批量移动用例目录
//
// [EN] Moves multiple cases into a folder, collecting per-id failures.
func (s *Service) BatchMoveCases(_ context.Context, req *consolepb.BatchMoveCasesRequest) (*consolepb.CaseBatchResult, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if len(req.GetIds()) == 0 {
		return nil, invalid(errors.New("请选择要移动的用例"))
	}
	result := &consolepb.CaseBatchResult{Failed: make(map[string]string)}
	for _, raw := range req.GetIds() {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, err := s.store.MoveFolder(id, req.GetFolderId()); err != nil {
			result.Failed[id] = err.Error()
			continue
		}
		result.Moved = append(result.Moved, id)
	}
	return result, nil
}

// SaveCaseScenario 保存场景编排
//
// [EN] Saves scenario ordering and controller fields.
func (s *Service) SaveCaseScenario(_ context.Context, req *consolepb.ScenarioSaveRequest) (*consolepb.ScenarioSaveResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	if !s.store.HasCase(id) {
		return nil, caseNotFound(id)
	}
	out, err := s.store.SaveScenario(req)
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// AddCaseSteps 往用例追加步骤
//
// [EN] Appends steps to a case.
func (s *Service) AddCaseSteps(_ context.Context, req *consolepb.AddCaseStepsRequest) (*consolepb.AddCaseStepsResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if !s.store.HasCase(req.GetCaseId()) {
		return nil, caseNotFound(req.GetCaseId())
	}
	out, err := s.store.AddSteps(req, s.defs())
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// CreateCaseFromDefs 用多个接口定义生成一份用例
//
// [EN] Creates a case from multiple API definitions.
func (s *Service) CreateCaseFromDefs(_ context.Context, req *consolepb.CreateCaseFromDefsRequest) (*consolepb.CreateCaseFromDefsResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	out, err := s.store.CreateFromDefs(s.defs(), req)
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// ImportCasesGit 从 Git 仓库导入用例
//
// [EN] Imports cases from a Git repository with a bounded clone timeout.
func (s *Service) ImportCasesGit(ctx context.Context, req *consolepb.ImportCasesGitRequest) (*consolepb.ImportCasesResult, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	importCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	result, err := s.store.ImportGit(importCtx, req)
	if err != nil {
		return nil, invalid(err)
	}
	return result, nil
}

// ListCaseSnapshots 用例库快照列表
//
// [EN] Lists case library snapshots.
func (s *Service) ListCaseSnapshots(_ context.Context, _ *consolepb.ListCasesRequest) (*consolepb.ListCaseSnapshotsResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	items, err := s.store.Snapshots()
	if err != nil {
		return nil, bizerr.Unavailable.Wrap(err)
	}
	return model.ListCaseSnapshotsToPB(items), nil
}

// DiffCaseSnapshot 快照与当前用例库对比
//
// [EN] Diffs a snapshot against the current case library.
func (s *Service) DiffCaseSnapshot(_ context.Context, req *consolepb.DiffCaseSnapshotRequest) (*consolepb.DiffCaseSnapshotResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	changes, err := s.store.SnapshotDiff(req.GetSnapshotId())
	if err != nil {
		return nil, bizerr.NotFound.Wrap(err)
	}
	return model.DiffCaseSnapshotToPB(changes), nil
}

// RestoreCaseSnapshot 回滚到指定快照
//
// [EN] Restores the case library from a snapshot.
func (s *Service) RestoreCaseSnapshot(_ context.Context, req *consolepb.RestoreCaseSnapshotRequest) (*consolepb.RestoreCaseSnapshotResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetSnapshotId()
	if _, err := s.store.RestoreSnapshot(id); err != nil {
		return nil, invalid(err)
	}
	return &consolepb.RestoreCaseSnapshotResponse{Message: "已回滚到快照 " + id}, nil
}

// CreateCaseFromRun 从运行记录创建用例
//
// [EN] Creates a case from a task run record.
func (s *Service) CreateCaseFromRun(_ context.Context, req *consolepb.CreateCaseFromRunRequest) (*consolepb.CreateCaseFromRunResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if s.tasks == nil {
		return nil, bizerr.Unavailable.Err()
	}
	taskID := strings.TrimSpace(req.GetTaskId())
	task, ok := s.tasks.Get(taskID)
	if !ok || task == nil {
		return nil, bizerr.CaseRunNotFound.Err()
	}
	c, err := s.store.CreateFromTask(task, req.GetName())
	if err != nil {
		return nil, invalid(err)
	}
	return &consolepb.CreateCaseFromRunResponse{Case: c.ToItem(nil)}, nil
}

// ListCaseReferences 用例被计划引用的关系
//
// [EN] Lists the plan stages referencing a case.
func (s *Service) ListCaseReferences(_ context.Context, req *consolepb.GetCaseRequest) (*consolepb.ListCaseReferencesResponse, error) {
	out := make([]*consolepb.CaseReference, 0)
	if s.caseReferences != nil {
		out = s.caseReferences(req.GetCaseId())
	}
	return &consolepb.ListCaseReferencesResponse{References: out}, nil
}

// ListCaseRuns 用例执行历史
//
// [EN] Lists the execution history of a case.
func (s *Service) ListCaseRuns(_ context.Context, req *consolepb.GetCaseRequest) (*consolepb.ListCaseRunsResponse, error) {
	runs := make([]*consolepb.CaseRunRecord, 0)
	if s.runs == nil {
		return &consolepb.ListCaseRunsResponse{Runs: runs}, nil
	}
	caseID := req.GetCaseId()
	records := make([]*proto.RunRecord, 0)
	for _, rec := range s.runs.List() {
		if rec == nil || rec.CaseId != caseID {
			continue
		}
		records = append(records, rec)
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].GetCreatedAt().AsTime().After(records[j].GetCreatedAt().AsTime())
	})
	if len(records) > 50 {
		records = records[:50]
	}
	out := model.CaseRunRecordsToPB(records)
	regressions := caseRunRegressions(records)
	for i, run := range out {
		run.Regressions = regressions[i]
	}
	return &consolepb.ListCaseRunsResponse{Runs: out}, nil
}

// caseRunRegressions 每条运行与同配置之前几次运行比，退化的指标（下标与 records 对齐）
//
// 用例改过配置后指纹不同，新旧配置的运行互不比较
func caseRunRegressions(records []*proto.RunRecord) [][]string {
	out := make([][]string, len(records))
	bySpec := map[string][]int{}
	for i, rec := range records {
		if rec.SpecHash != "" && model.TrendComparable(rec) {
			bySpec[rec.SpecHash] = append(bySpec[rec.SpecHash], i)
		}
	}
	for _, idx := range bySpec {
		// records 是新的在前，趋势要按时间先后
		points := make([]statistics.RunTrendPoint, len(idx))
		for k, i := range idx {
			points[len(idx)-1-k] = model.RunTrendPointOf(records[i], nil)
		}
		for k, metrics := range statistics.RunRegressions(points) {
			out[idx[len(idx)-1-k]] = metrics
		}
	}
	return out
}

// RunCase 用例发起试跑
//
// [EN] Creates a task from a case and optionally starts it.
func (s *Service) RunCase(_ context.Context, req *consolepb.RunCaseRequest) (*consolepb.RunCaseResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetCaseId()
	if !s.store.HasCase(id) {
		return nil, caseNotFound(id)
	}
	out, err := s.store.Run(req, s.runtime)
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}
