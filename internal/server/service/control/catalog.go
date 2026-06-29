/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\catalog.go
 * @Description: 控制面资产 RPC：目录树、凭证库与通知机器人
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"context"
	"strings"
	"time"

	controlpb "github.com/kamalyes/go-stress/apis/control"
	corenotify "github.com/kamalyes/go-stress/internal/core/notify"
	infranotify "github.com/kamalyes/go-stress/internal/infra/notify"
	"github.com/kamalyes/go-stress/internal/model"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// 目录树、凭证与通知都只由控制面提供：master 负责存储与校验，
// 这里只做 RPC 入参校验、领域调用与传输层转换。
//
// [EN] Folders, secrets and notify are served by the control plane only: master owns storage and
// [EN] validation while this layer handles request checks, domain calls and transport conversion.

// ListFolders 目录树：平铺返回，前端按 parent_id 组树
// [EN] Folder tree, returned flat so the frontend can assemble it by parent_id
func (s *Service) ListFolders(ctx context.Context, _ *controlpb.ListFoldersRequest) (*controlpb.ListFoldersResponse, error) {
	store := s.folders
	if store == nil {
		// 未接 PostgreSQL 时没有目录表，前端据此隐藏目录树
		return &controlpb.ListFoldersResponse{}, nil
	}

	folders, err := store.List(ctx)
	if err != nil {
		return nil, bizerr.CatalogInternal.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	counts, err := store.PlanCounts(ctx)
	if err != nil {
		return nil, bizerr.CatalogInternal.Wrap(err, bizerr.Args{"message": err.Error()})
	}

	childCount := make(map[string]int32, len(folders))
	for _, folder := range folders {
		if folder.ParentID != nil {
			childCount[*folder.ParentID]++
		}
	}

	resp := &controlpb.ListFoldersResponse{
		Database: true,
		Total:    int32(len(folders)),
		Folders:  make([]*controlpb.Folder, 0, len(folders)),
	}
	for _, folder := range folders {
		item := &controlpb.Folder{
			Id:         folder.ID,
			ParentId:   folder.ParentID,
			Name:       folder.Name,
			Path:       folder.Path,
			Level:      int32(folder.Level),
			Sort:       int32(folder.Sort),
			System:     folder.System,
			PlanCount:  int32(counts[folder.ID]),
			ChildCount: childCount[folder.ID],
			TotalCount: totalPlanCount(folder, folders, counts),
			CreatedAt:  toPBTimestamp(folder.CreatedAt),
			UpdatedAt:  toPBTimestamp(folder.UpdatedAt),
		}
		resp.Folders = append(resp.Folders, item)
	}
	return resp, nil
}

// totalPlanCount 含子目录的计划总数：按物化路径前缀累加
func totalPlanCount(folder model.FolderModel, folders []model.FolderModel, counts map[string]int) int32 {
	total := counts[folder.ID]
	prefix := folder.Path + "/"
	for _, other := range folders {
		if strings.HasPrefix(other.Path, prefix) {
			total += counts[other.ID]
		}
	}
	return int32(total)
}

// CreateFolder 新建目录：parent_id 为空表示挂在根上
// [EN] Creates a folder; an empty parent_id puts it at the root
func (s *Service) CreateFolder(ctx context.Context, req *controlpb.CreateFolderRequest) (*controlpb.CreateFolderResponse, error) {
	store := s.folders
	if store == nil {
		return nil, bizerr.CatalogUnavailable.Err()
	}

	folder, err := store.Create(ctx, req.GetParentId(), req.GetName())
	if err != nil {
		return nil, bizerr.CatalogInvalid.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.CreateFolderResponse{Folder: toPBFolder(folder)}, nil
}

// UpdateFolder 改名或移动目录
// [EN] Renames or moves a folder
func (s *Service) UpdateFolder(ctx context.Context, req *controlpb.UpdateFolderRequest) (*controlpb.UpdateFolderResponse, error) {
	store := s.folders
	if store == nil {
		return nil, bizerr.CatalogUnavailable.Err()
	}

	// parent_id 不传表示不移动，传空串表示移到根
	var parentID *string
	if req.ParentId != nil {
		value := req.GetParentId()
		parentID = &value
	}

	folder, err := store.Update(ctx, req.GetFolderId(), req.GetName(), parentID)
	if err != nil {
		return nil, bizerr.CatalogInvalid.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.UpdateFolderResponse{Folder: toPBFolder(folder)}, nil
}

// DeleteFolder 删除目录：只允许删空目录
// [EN] Deletes a folder; only empty folders qualify
func (s *Service) DeleteFolder(ctx context.Context, req *controlpb.DeleteFolderRequest) (*controlpb.DeleteFolderResponse, error) {
	store := s.folders
	if store == nil {
		return nil, bizerr.CatalogUnavailable.Err()
	}

	if err := store.Delete(ctx, req.GetFolderId()); err != nil {
		return nil, bizerr.CatalogInvalid.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.DeleteFolderResponse{Message: "目录已删除"}, nil
}

// ListSecrets 凭证清单：只回元数据，不回传明文
// [EN] Secret list: metadata only, never the plaintext
func (s *Service) ListSecrets(ctx context.Context, _ *controlpb.ListSecretsRequest) (*controlpb.ListSecretsResponse, error) {
	if s.secrets == nil {
		return &controlpb.ListSecretsResponse{}, nil
	}
	items := s.secrets.List()

	resp := &controlpb.ListSecretsResponse{
		Total:   int32(len(items)),
		Secrets: make([]*controlpb.SecretMeta, 0, len(items)),
	}
	for _, item := range items {
		resp.Secrets = append(resp.Secrets, &controlpb.SecretMeta{
			Key:         item.Key,
			Description: item.Description,
			UpdatedAt:   toPBTimestamp(item.UpdatedAt),
			HasValue:    item.HasValue,
		})
	}
	return resp, nil
}

// SetSecret 写入或覆盖凭证
// [EN] Writes or overwrites a secret
func (s *Service) SetSecret(ctx context.Context, req *controlpb.SetSecretRequest) (*controlpb.SetSecretResponse, error) {
	if s.secrets == nil {
		return nil, bizerr.SecretStoreUnavailable.Err()
	}
	meta, err := s.secrets.Set(req.GetKey(), req.GetValue(), req.GetDescription())
	if err != nil {
		return nil, bizerr.SecretInvalid.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.SetSecretResponse{Secret: &controlpb.SecretMeta{
		Key:         meta.Key,
		Description: meta.Description,
		UpdatedAt:   toPBTimestamp(meta.UpdatedAt),
		HasValue:    meta.HasValue,
	}}, nil
}

// DeleteSecret 删除凭证
// [EN] Deletes a secret
func (s *Service) DeleteSecret(ctx context.Context, req *controlpb.DeleteSecretRequest) (*controlpb.DeleteSecretResponse, error) {
	if s.secrets == nil {
		return nil, bizerr.SecretStoreUnavailable.Err()
	}
	if err := s.secrets.Delete(req.GetKey()); err != nil {
		return nil, bizerr.SecretNotFound.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.DeleteSecretResponse{Message: "凭证已删除"}, nil
}

// GetNotify 通知配置：渠道（webhook 掩码）、最近投递与消息预览
// [EN] Notification settings: channels with masked webhooks, recent deliveries and a message preview
func (s *Service) GetNotify(ctx context.Context, _ *controlpb.GetNotifyRequest) (*controlpb.GetNotifyResponse, error) {
	store := s.notify
	if store == nil {
		return &controlpb.GetNotifyResponse{}, nil
	}

	settings := store.Settings()
	title, markdown := store.PreviewSample()

	resp := &controlpb.GetNotifyResponse{
		Settings:    toPBNotifySettings(settings),
		Preview:     &controlpb.NotifyPreview{Title: title, Markdown: markdown},
		ConfigPath:  store.Path(),
		MaxChannels: int32(corenotify.NotifyMaxChannels),
	}
	for _, delivery := range store.Deliveries() {
		resp.Deliveries = append(resp.Deliveries, toPBNotifyDelivery(delivery))
	}
	return resp, nil
}

// SaveNotify 保存通知配置：webhook 带回掩码表示沿用原值
// [EN] Saves notification settings; a masked webhook keeps the stored value
func (s *Service) SaveNotify(ctx context.Context, req *controlpb.SaveNotifyRequest) (*controlpb.SaveNotifyResponse, error) {
	in := corenotify.NotifySettings{Enabled: req.GetEnabled()}
	for _, channel := range req.GetChannels() {
		in.Channels = append(in.Channels, fromPBNotifyChannel(channel))
	}

	if s.notify == nil {
		return nil, bizerr.NotifyStoreUnavailable.Err()
	}
	settings, err := s.notify.Save(in)
	if err != nil {
		return nil, bizerr.NotifyInvalid.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.SaveNotifyResponse{Settings: toPBNotifySettings(settings)}, nil
}

// TestNotify 测试发送：只传 id 表示用已保存的渠道
// [EN] Test delivery: an id targets a saved channel
func (s *Service) TestNotify(ctx context.Context, req *controlpb.TestNotifyRequest) (*controlpb.TestNotifyResponse, error) {
	store := s.notify
	if store == nil {
		return nil, bizerr.NotifyStoreUnavailable.Err()
	}

	channel := fromPBNotifyChannel(req.GetChannel())
	if req.GetId() != "" {
		saved, ok := findNotifyChannel(store.Settings().Channels, req.GetId())
		if !ok {
			return nil, bizerr.NotifyChannelNotFound.Err(bizerr.Args{"id": req.GetId()})
		}
		channel = saved
	}
	if channel.ID == "" && channel.URL == "" {
		return nil, bizerr.NotifyChannelRequired.Err()
	}

	delivery, err := store.SendTest(ctx, channel)
	if err != nil {
		// 发送失败同样是一条投递记录，先回给前端看原因
		return nil, bizerr.NotifyInvalid.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.TestNotifyResponse{Delivery: toPBNotifyDelivery(delivery)}, nil
}

// findNotifyChannel 在已保存渠道里按 ID 查找
func findNotifyChannel(channels []corenotify.NotifyChannel, id string) (corenotify.NotifyChannel, bool) {
	for _, channel := range channels {
		if channel.ID == id {
			// 掩码值不能直接发：取回原文用于实际投递
			return channel, true
		}
	}
	return corenotify.NotifyChannel{}, false
}

// ---- 传输层转换 ----

// toPBFolder 目录模型（存储层）转传输消息
func toPBFolder(folder *model.FolderModel) *controlpb.Folder {
	if folder == nil {
		return nil
	}
	return &controlpb.Folder{
		Id:        folder.ID,
		ParentId:  folder.ParentID,
		Name:      folder.Name,
		Path:      folder.Path,
		Level:     int32(folder.Level),
		Sort:      int32(folder.Sort),
		System:    folder.System,
		CreatedAt: toPBTimestamp(folder.CreatedAt),
		UpdatedAt: toPBTimestamp(folder.UpdatedAt),
	}
}

// toPBNotifySettings 通知配置转传输消息（webhook 已是掩码）
func toPBNotifySettings(in corenotify.NotifySettings) *controlpb.NotifySettings {
	out := &controlpb.NotifySettings{
		Enabled:   in.Enabled,
		UpdatedAt: toPBTimestamp(in.UpdatedAt),
	}
	for _, channel := range in.Channels {
		out.Channels = append(out.Channels, toPBNotifyChannel(channel))
	}
	return out
}

// toPBNotifyChannel 渠道转传输消息
func toPBNotifyChannel(in corenotify.NotifyChannel) *controlpb.NotifyChannel {
	return &controlpb.NotifyChannel{
		Id:      in.ID,
		Name:    in.Name,
		Kind:    notifyKindToPB(in.Kind),
		Url:     in.URL,
		On:      notifyTriggerToPB(in.On),
		Enabled: in.Enabled,
	}
}

// fromPBNotifyChannel 传输消息还原成渠道模型
func fromPBNotifyChannel(in *controlpb.NotifyChannel) corenotify.NotifyChannel {
	if in == nil {
		return corenotify.NotifyChannel{}
	}
	return corenotify.NotifyChannel{
		ID:      in.GetId(),
		Name:    in.GetName(),
		Kind:    notifyKindFromPB(in.GetKind()),
		URL:     in.GetUrl(),
		On:      notifyTriggerFromPB(in.GetOn()),
		Enabled: in.GetEnabled(),
	}
}

// toPBNotifyDelivery 投递记录转传输消息
func toPBNotifyDelivery(in corenotify.NotifyDelivery) *controlpb.NotifyDelivery {
	return &controlpb.NotifyDelivery{
		Id:        in.ID,
		At:        toPBTimestamp(in.At),
		Channel:   in.Channel,
		Kind:      notifyKindToPB(in.Kind),
		Event:     notifyEventToPB(in.Event),
		TaskId:    in.TaskID,
		Ok:        in.OK,
		Error:     in.Error,
		LatencyMs: in.LatencyMS,
		Title:     in.Title,
	}
}

// notifyKindToPB 平台字符串 → 枚举
func notifyKindToPB(kind string) controlpb.NotifyKind {
	switch kind {
	case infranotify.KindDingTalk:
		return controlpb.NotifyKind_NOTIFY_KIND_DINGTALK
	case infranotify.KindWeCom:
		return controlpb.NotifyKind_NOTIFY_KIND_WECOM
	default:
		return controlpb.NotifyKind_NOTIFY_KIND_UNSPECIFIED
	}
}

// notifyKindFromPB 枚举 → 平台字符串
func notifyKindFromPB(kind controlpb.NotifyKind) string {
	switch kind {
	case controlpb.NotifyKind_NOTIFY_KIND_DINGTALK:
		return infranotify.KindDingTalk
	case controlpb.NotifyKind_NOTIFY_KIND_WECOM:
		return infranotify.KindWeCom
	default:
		return ""
	}
}

// notifyTriggerToPB 推送时机字符串 → 枚举
func notifyTriggerToPB(on string) controlpb.NotifyTrigger {
	switch on {
	case infranotify.OnAlways:
		return controlpb.NotifyTrigger_NOTIFY_TRIGGER_ALWAYS
	case infranotify.OnFailure:
		return controlpb.NotifyTrigger_NOTIFY_TRIGGER_FAILURE
	default:
		return controlpb.NotifyTrigger_NOTIFY_TRIGGER_UNSPECIFIED
	}
}

// notifyTriggerFromPB 枚举 → 推送时机字符串
func notifyTriggerFromPB(on controlpb.NotifyTrigger) string {
	switch on {
	case controlpb.NotifyTrigger_NOTIFY_TRIGGER_ALWAYS:
		return infranotify.OnAlways
	case controlpb.NotifyTrigger_NOTIFY_TRIGGER_FAILURE:
		return infranotify.OnFailure
	default:
		return ""
	}
}

// notifyEventToPB 投递事件字符串 → 枚举
func notifyEventToPB(event string) controlpb.NotifyEvent {
	switch event {
	case corenotify.NotifyEventTaskCompleted:
		return controlpb.NotifyEvent_NOTIFY_EVENT_TASK_COMPLETED
	case corenotify.NotifyEventTaskFailed:
		return controlpb.NotifyEvent_NOTIFY_EVENT_TASK_FAILED
	case corenotify.NotifyEventTaskStopped:
		return controlpb.NotifyEvent_NOTIFY_EVENT_TASK_STOPPED
	case corenotify.NotifyEventTest:
		return controlpb.NotifyEvent_NOTIFY_EVENT_TEST
	default:
		return controlpb.NotifyEvent_NOTIFY_EVENT_UNSPECIFIED
	}
}

// toPBTimestamp 零值时间转成不存在的字段
// [EN] Zero time becomes an absent field
func toPBTimestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
