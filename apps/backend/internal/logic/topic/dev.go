package topic

import (
	"context"
	"errors"
	"fmt"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"
)

// 开发(DevSession) 编排（Mode A）：云端只持久化会话/单元元数据 + SSE 广播；
// 所有 git/worktree/file 操作由本机 bridge 执行，前端把结果回灌到这里。

// GetDevSession 取某 topic 的开发会话；无则返回 (nil, nil)。
func (s *Service) GetDevSession(ctx context.Context, userID, topicID string) (*mtopic.DevSession, error) {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return nil, err
	}
	ds, err := s.svc.TopicDevRepo.GetByTopic(ctx, topicID)
	if errors.Is(err, repo.ErrTopicNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ds, nil
}

// EnsureDevSession 幂等创建开发会话 + 首个工作单元（worktree 物理创建由前端调 bridge 完成后再 upsert 回灌）。
func (s *Service) EnsureDevSession(ctx context.Context, userID, topicID, mode string) (*mtopic.DevSession, error) {
	thread, room, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return nil, err
	}
	if existing, err := s.svc.TopicDevRepo.GetByTopic(ctx, topicID); err == nil {
		return &existing, nil
	} else if !errors.Is(err, repo.ErrTopicNotFound) {
		return nil, err
	}
	if mode != "inline" {
		mode = "worktree"
	}
	unit := mtopic.DevWorkUnit{
		UnitID:   newID("unit"),
		RepoPath: room.Workdir,
		Mode:     mode,
		Status:   "provisioning",
	}
	if mode == "inline" {
		unit.WorktreePath = room.Workdir
		unit.Status = "idle"
	}
	provider := room.DefaultProvider
	if provider == "" {
		provider = thread.Provider
	}
	ds := mtopic.DevSession{
		DevSessionID: newID("dev"),
		TopicID:      topicID,
		RoomID:       room.RoomID,
		Provider:     provider,
		Status:       "idle",
		Units:        []mtopic.DevWorkUnit{unit},
	}
	created, err := s.svc.TopicDevRepo.Create(ctx, ds)
	if err != nil {
		return nil, err
	}
	s.emitDevStatus(topicID, created)
	return &created, nil
}

// AddDevUnit 追加一个工作单元（M3 多项目）。
func (s *Service) AddDevUnit(ctx context.Context, userID, topicID, repoPath, repoLabel, mode string) (*mtopic.DevSession, error) {
	ds, err := s.GetDevSession(ctx, userID, topicID)
	if err != nil {
		return nil, err
	}
	if ds == nil {
		return s.EnsureDevSession(ctx, userID, topicID, mode)
	}
	if mode != "inline" {
		mode = "worktree"
	}
	unit := mtopic.DevWorkUnit{UnitID: newID("unit"), RepoPath: repoPath, RepoLabel: repoLabel, Mode: mode, Status: "provisioning"}
	if mode == "inline" {
		unit.WorktreePath = repoPath
		unit.Status = "idle"
	}
	updated, err := s.svc.TopicDevRepo.UpsertUnit(ctx, ds.DevSessionID, unit)
	if err != nil {
		return nil, err
	}
	s.emitDevStatus(topicID, updated)
	return &updated, nil
}

// UpsertDevUnit 回灌单元元数据（worktree 路径/分支/commits/pr/merged/diffStat），并据状态变化发系统消息。
func (s *Service) UpsertDevUnit(ctx context.Context, userID, devSessionID string, unit mtopic.DevWorkUnit) (*mtopic.DevSession, error) {
	ds, err := s.svc.TopicDevRepo.Get(ctx, devSessionID)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, ds.TopicID); err != nil {
		return nil, err
	}
	var prev *mtopic.DevWorkUnit
	for i := range ds.Units {
		if ds.Units[i].UnitID == unit.UnitID {
			u := ds.Units[i]
			prev = &u
			break
		}
	}
	updated, err := s.svc.TopicDevRepo.UpsertUnit(ctx, devSessionID, unit)
	if err != nil {
		return nil, err
	}
	s.emitDevStatus(ds.TopicID, updated)
	s.maybeDevSystemMessage(ctx, ds.TopicID, ds.RoomID, prev, unit)
	return &updated, nil
}

// SwitchDevUnitMode 切换单元 worktree/inline 模式（仅更新元数据；物理 worktree 由前端经 bridge 处理）。
func (s *Service) SwitchDevUnitMode(ctx context.Context, userID, devSessionID, unitID, mode string) (*mtopic.DevSession, error) {
	ds, err := s.svc.TopicDevRepo.Get(ctx, devSessionID)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, ds.TopicID); err != nil {
		return nil, err
	}
	for i := range ds.Units {
		if ds.Units[i].UnitID == unitID {
			ds.Units[i].Mode = mode
			updated, err := s.svc.TopicDevRepo.UpsertUnit(ctx, devSessionID, ds.Units[i])
			if err != nil {
				return nil, err
			}
			s.emitDevStatus(ds.TopicID, updated)
			return &updated, nil
		}
	}
	return nil, repo.ErrTopicNotFound
}

// SetDevUnitStatus 更新单元状态（idle/coding/...）。
func (s *Service) SetDevUnitStatus(ctx context.Context, userID, devSessionID, unitID, status string) (*mtopic.DevSession, error) {
	ds, err := s.svc.TopicDevRepo.Get(ctx, devSessionID)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, ds.TopicID); err != nil {
		return nil, err
	}
	for i := range ds.Units {
		if ds.Units[i].UnitID == unitID {
			ds.Units[i].Status = status
			updated, err := s.svc.TopicDevRepo.UpsertUnit(ctx, devSessionID, ds.Units[i])
			if err != nil {
				return nil, err
			}
			s.emitDevStatus(ds.TopicID, updated)
			return &updated, nil
		}
	}
	return nil, repo.ErrTopicNotFound
}

// RemoveDevUnit 移除一个工作单元。
func (s *Service) RemoveDevUnit(ctx context.Context, userID, devSessionID, unitID string) (*mtopic.DevSession, error) {
	ds, err := s.svc.TopicDevRepo.Get(ctx, devSessionID)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, ds.TopicID); err != nil {
		return nil, err
	}
	updated, err := s.svc.TopicDevRepo.RemoveUnit(ctx, devSessionID, unitID)
	if err != nil {
		return nil, err
	}
	s.emitDevStatus(ds.TopicID, updated)
	return &updated, nil
}

func (s *Service) emitDevStatus(topicID string, ds mtopic.DevSession) {
	s.emit(topicID, map[string]any{
		"type": "dev.session.status", "topicId": topicID, "devSessionId": ds.DevSessionID,
		"status": ds.Status, "units": ds.Units, "at": nowMs(),
	})
}

// maybeDevSystemMessage 据单元状态跃迁（新提交 / 新 PR / 新合并）向会话流插入系统消息。
func (s *Service) maybeDevSystemMessage(ctx context.Context, topicID, roomID string, prev *mtopic.DevWorkUnit, next mtopic.DevWorkUnit) {
	prevCommits := 0
	var prevPR *mtopic.DevPullRequest
	var prevMerged *mtopic.DevMergeRecord
	if prev != nil {
		prevCommits = len(prev.Commits)
		prevPR = prev.PR
		prevMerged = prev.Merged
	}
	var text string
	switch {
	case len(next.Commits) > prevCommits && len(next.Commits) > 0:
		c := next.Commits[len(next.Commits)-1]
		short := c.SHA
		if len(short) > 7 {
			short = short[:7]
		}
		text = fmt.Sprintf("📦 已提交 `%s` %s", short, c.Message)
	case next.PR != nil && prevPR == nil:
		text = fmt.Sprintf("🔀 已开 PR #%d %s", next.PR.Number, next.PR.URL)
	case next.Merged != nil && prevMerged == nil:
		text = fmt.Sprintf("✅ 已合并到 %s", next.Merged.Target)
	default:
		return
	}
	msg := mtopic.Message{
		MessageID: newID("msg"),
		TopicID:   topicID,
		RoomID:    roomID,
		Role:      mtopic.RoleSystem,
		Content:   text,
		Status:    mtopic.MsgCompleted,
	}
	saved, err := s.svc.TopicMessageRepo.Insert(ctx, msg)
	if err != nil {
		return
	}
	_ = s.svc.ThreadRepo.IncrementStats(ctx, topicID, 1, 0, 0)
	s.emit(topicID, map[string]any{
		"type": "message.appended", "topicId": topicID, "messageId": saved.MessageID,
		"role": "system", "content": text, "status": "completed", "at": nowMs(),
	})
}
