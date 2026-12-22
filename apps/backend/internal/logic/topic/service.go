// Package topic implements the 协作(Topic) business logic, migrated from Pilot's
// NestJS topic module. Storage is MongoDB (via svc repos); AI turns run on the
// user's local bridge (Mode A): this layer persists, plans, broadcasts (SSE hub),
// and ingests bridge events posted back by the client.
package topic

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// ErrTopicDisabled 协作模块未启用（Mongo 未配置）。
var ErrTopicDisabled = errors.New("topic module disabled")

// ErrForbidden 无访问权。
var ErrForbidden = errors.New("forbidden")

// ErrRoundActive 表示该 topic 已有正在运行或等待用户输入的回合。
var ErrRoundActive = errors.New("topic round active")

// Service 协作业务逻辑。
type Service struct {
	svc *svc.ServiceContext
}

// New 构造协作 Service。
func New(svcCtx *svc.ServiceContext) *Service {
	return &Service{svc: svcCtx}
}

// Enabled 协作模块是否就绪。
func (s *Service) Enabled() bool {
	return s.svc != nil && s.svc.RoomRepo != nil && s.svc.TopicHub != nil && s.svc.TopicRoundRepo != nil
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// emit 向某 topic 的所有 SSE 订阅者广播事件。
func (s *Service) emit(topicID string, evt map[string]any) {
	if s.svc.TopicHub != nil {
		s.svc.TopicHub.Publish(topicID, evt)
	}
}

func nowMs() int64 { return time.Now().UnixMilli() }

func (s *Service) displayNameForUser(ctx context.Context, userID string) string {
	if s.svc.UsersModel == nil || strings.TrimSpace(userID) == "" {
		return userID
	}
	u, err := s.svc.UsersModel.FindOne(ctx, userID)
	if err != nil || u == nil {
		return userID
	}
	if strings.TrimSpace(u.Username) != "" {
		return strings.TrimSpace(u.Username)
	}
	if strings.TrimSpace(u.UserKey) != "" {
		return strings.TrimSpace(u.UserKey)
	}
	return userID
}

func (s *Service) enrichRoomCollaborators(ctx context.Context, room *mtopic.Room) {
	if room == nil {
		return
	}
	seenOwner := false
	for i := range room.Collaborators {
		c := &room.Collaborators[i]
		if c.UserID == room.OwnerID {
			seenOwner = true
			c.ProjectRole = "owner"
		}
		if strings.TrimSpace(c.DisplayName) == "" || c.DisplayName == c.UserID {
			c.DisplayName = s.displayNameForUser(ctx, c.UserID)
		}
	}
	if !seenOwner && room.OwnerID != "" {
		room.Collaborators = append([]mtopic.Collaborator{{
			UserID:      room.OwnerID,
			DisplayName: s.displayNameForUser(ctx, room.OwnerID),
			ProjectRole: "owner",
		}}, room.Collaborators...)
	}
}

// ───────────────────────── 访问控制 ─────────────────────────

func canAccessRoom(room mtopic.Room, userID string) bool {
	if room.OwnerID == userID {
		return true
	}
	for _, c := range room.Collaborators {
		if c.UserID == userID {
			return true
		}
	}
	return false
}

func (s *Service) getRoomFor(ctx context.Context, userID, roomID string) (mtopic.Room, error) {
	room, err := s.svc.RoomRepo.Get(ctx, roomID)
	if err != nil {
		return room, err
	}
	if !canAccessRoom(room, userID) {
		return room, ErrForbidden
	}
	return room, nil
}

func (s *Service) getThreadFor(ctx context.Context, userID, topicID string) (mtopic.Thread, mtopic.Room, error) {
	thread, err := s.svc.ThreadRepo.Get(ctx, topicID)
	if err != nil {
		return thread, mtopic.Room{}, err
	}
	room, err := s.getRoomFor(ctx, userID, thread.RoomID)
	if err != nil {
		return thread, room, err
	}
	return thread, room, nil
}

// VerifyTopicAccess 仅校验访问权（SSE handler 用）。
func (s *Service) VerifyTopicAccess(ctx context.Context, userID, topicID string) error {
	_, _, err := s.getThreadFor(ctx, userID, topicID)
	return err
}

// ───────────────────────── @ 提及 ─────────────────────────

var mentionRe = regexp.MustCompile(`@([\p{L}\p{N}_\-]+)`)

// extractMentions 从正文解析 @AI 成员，返回 agentId 列表（按 displayName 匹配）。
// 用「去空格后的子串匹配 @<显示名>」而非 token 精确匹配——这是自由讨论反应循环能触发的关键：
// 中文里 @ 名字后通常紧跟文字、无空格（如 "@产品经理你怎么看"），token 切分会把整段当成一个词而匹配不到；
// 子串匹配则只要内容里出现 "@产品经理" 就命中，并兼容多词显示名（"@UX设计师" / "@UX 设计师"）与 @ 后标点。
func extractMentions(content string, members []mtopic.RoomMember, explicit []string) []string {
	if len(explicit) > 0 {
		return explicit
	}
	// 归一化：全角＠→半角@（中文输入法/模型常输出全角），去空格、转小写，便于子串匹配。
	norm := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(content, "＠", "@"), " ", ""))
	if !strings.Contains(norm, "@") {
		return nil
	}
	var out []string
	for _, m := range members {
		name := strings.ToLower(strings.ReplaceAll(m.DisplayName, " ", ""))
		if name == "" {
			continue
		}
		if strings.Contains(norm, "@"+name) {
			out = append(out, m.AgentID)
		}
	}
	return out
}

// extractHumanMentions 解析 @真人协作者，返回 userId 列表。
func extractHumanMentions(content string, people []mtopic.Collaborator, owner string, explicit []string) []string {
	if len(explicit) > 0 {
		return explicit
	}
	tokens := mentionTokens(content)
	if len(tokens) == 0 {
		return nil
	}
	var out []string
	for _, c := range people {
		name := strings.ToLower(strings.ReplaceAll(c.DisplayName, " ", ""))
		for _, t := range tokens {
			if strings.ToLower(t) == name && c.UserID != owner {
				out = append(out, c.UserID)
				break
			}
		}
	}
	return out
}

func mentionTokens(content string) []string {
	matches := mentionRe.FindAllStringSubmatch(content, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

// ───────────────────────── Rooms ─────────────────────────

// ListRooms 当前用户可见的频道。
func (s *Service) ListRooms(ctx context.Context, userID string) ([]mtopic.Room, error) {
	rooms, err := s.svc.RoomRepo.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range rooms {
		s.enrichRoomCollaborators(ctx, &rooms[i])
	}
	s.enrichRequirementProgress(ctx, rooms)
	return rooms, nil
}

// CreateRoomInput 新建频道入参。
type CreateRoomInput struct {
	Name            string              `json:"name"`
	Description     string              `json:"description"`
	Icon            string              `json:"icon"`
	Workdir         string              `json:"workdir"`
	DefaultMode     string              `json:"defaultMode"`
	DefaultProvider string              `json:"defaultProvider"`
	Members         []mtopic.RoomMember `json:"members"`
	Tags            []string            `json:"tags"`
}

// CreateRoom 新建频道（始终无 flow）。
func (s *Service) CreateRoom(ctx context.Context, userID string, in CreateRoomInput) (mtopic.Room, error) {
	mode := in.DefaultMode
	if mode == "" {
		mode = "sequential"
	}
	members := in.Members
	for i := range members {
		if members[i].AgentID == "" {
			members[i].AgentID = newID("ag")
		}
		if members[i].JoinedAt.IsZero() {
			members[i].JoinedAt = time.Now().UTC()
		}
	}
	room := mtopic.Room{
		RoomID:          newID("rm"),
		Name:            in.Name,
		Description:     in.Description,
		Icon:            in.Icon,
		OwnerID:         userID,
		Members:         members,
		Workdir:         in.Workdir,
		DefaultMode:     mode,
		DefaultProvider: in.DefaultProvider,
		Collaborators: []mtopic.Collaborator{{
			UserID:      userID,
			DisplayName: s.displayNameForUser(ctx, userID),
			ProjectRole: "owner",
			JoinedAt:    time.Now().UTC(),
		}},
		Status: "active",
		Tags:   in.Tags,
	}
	return s.svc.RoomRepo.Create(ctx, room)
}

// GetRoom 取频道详情。
func (s *Service) GetRoom(ctx context.Context, userID, roomID string) (mtopic.Room, error) {
	room, err := s.getRoomFor(ctx, userID, roomID)
	if err != nil {
		return room, err
	}
	s.enrichRoomCollaborators(ctx, &room)
	return room, nil
}

// PatchRoom 更新频道元信息（owner/collaborator 可改）。
func (s *Service) PatchRoom(ctx context.Context, userID, roomID string, patch map[string]any) (mtopic.Room, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return mtopic.Room{}, err
	}
	allowed := map[string]bool{
		"name": true, "description": true, "icon": true, "workdir": true,
		"defaultMode": true, "defaultProvider": true, "capabilityScope": true,
		"status": true, "tags": true, "archived": true,
	}
	set := filterFields(patch, allowed)
	return s.svc.RoomRepo.Update(ctx, roomID, set)
}

// DeleteRoom 删除频道并级联清理（仅 owner）。
func (s *Service) DeleteRoom(ctx context.Context, userID, roomID string) error {
	room, err := s.svc.RoomRepo.Get(ctx, roomID)
	if err != nil {
		return err
	}
	if room.OwnerID != userID {
		return ErrForbidden
	}
	_ = s.svc.TopicMessageRepo.DeleteByRoom(ctx, roomID)
	_ = s.svc.ThreadRepo.DeleteByRoom(ctx, roomID)
	_ = s.svc.TopicDocRepo.DeleteByRoom(ctx, roomID)
	_ = s.svc.TopicArtifactRepo.DeleteByRoom(ctx, roomID)
	_ = s.svc.TopicRoundRepo.DeleteByRoom(ctx, roomID)
	return s.svc.RoomRepo.Delete(ctx, roomID)
}

// SetPinned 个人置顶/取消。
func (s *Service) SetPinned(ctx context.Context, userID, roomID string, pinned bool) error {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return err
	}
	return s.svc.RoomRepo.SetPinned(ctx, roomID, userID, pinned)
}

// AddMember 增加 AI 成员。
func (s *Service) AddMember(ctx context.Context, userID, roomID string, m mtopic.RoomMember) (mtopic.Room, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return mtopic.Room{}, err
	}
	if m.AgentID == "" {
		m.AgentID = newID("ag")
	}
	m.JoinedAt = time.Now().UTC()
	room, err := s.svc.RoomRepo.AddMember(ctx, roomID, m)
	if err == nil {
		s.enrichRoomCollaborators(ctx, &room)
	}
	return room, err
}

// UpdateMember 修改 AI 成员。
func (s *Service) UpdateMember(ctx context.Context, userID, roomID, agentID string, patch map[string]any) (mtopic.Room, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return mtopic.Room{}, err
	}
	allowed := map[string]bool{"displayName": true, "avatar": true, "toolPolicy": true, "isCustom": true, "customPromptOverride": true, "roleDefId": true}
	return s.svc.RoomRepo.UpdateMember(ctx, roomID, agentID, filterFields(patch, allowed))
}

// RemoveMember 移除 AI 成员。
func (s *Service) RemoveMember(ctx context.Context, userID, roomID, agentID string) (mtopic.Room, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return mtopic.Room{}, err
	}
	room, err := s.svc.RoomRepo.RemoveMember(ctx, roomID, agentID)
	if err == nil {
		s.enrichRoomCollaborators(ctx, &room)
	}
	return room, err
}

// AddCollaborator 邀请真人协作者（仅 owner/editor）。
func (s *Service) AddCollaborator(ctx context.Context, userID, roomID string, c mtopic.Collaborator) (mtopic.Room, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return mtopic.Room{}, err
	}
	if c.ProjectRole == "" {
		c.ProjectRole = "editor"
	}
	if strings.TrimSpace(c.DisplayName) == "" || c.DisplayName == c.UserID {
		c.DisplayName = s.displayNameForUser(ctx, c.UserID)
	}
	c.JoinedAt = time.Now().UTC()
	room, err := s.svc.RoomRepo.AddCollaborator(ctx, roomID, c)
	if err == nil {
		s.enrichRoomCollaborators(ctx, &room)
	}
	return room, err
}

// CollaboratorCandidate 可邀请的真人候选（站内用户）。
type CollaboratorCandidate struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	Department  string `json:"department,omitempty"`
}

// SearchCollaboratorCandidates 站内搜索可邀请协作者（按用户名模糊匹配，排除 owner 与已加入者）。
func (s *Service) SearchCollaboratorCandidates(ctx context.Context, userID, roomID, query string) ([]CollaboratorCandidate, error) {
	room, err := s.getRoomFor(ctx, userID, roomID)
	if err != nil {
		return nil, err
	}
	if s.svc.UsersModel == nil {
		return []CollaboratorCandidate{}, nil
	}
	exclude := map[string]bool{room.OwnerID: true}
	for _, c := range room.Collaborators {
		exclude[c.UserID] = true
	}
	rows, err := s.svc.UsersModel.FindDirectoryUsers(ctx, model.DirectoryUsersParams{Keyword: strings.TrimSpace(query), Limit: 30})
	if err != nil {
		return nil, err
	}
	out := make([]CollaboratorCandidate, 0, len(rows))
	for _, u := range rows {
		if exclude[u.Id] {
			continue
		}
		dept := ""
		if u.Department.Valid {
			dept = u.Department.String
		}
		name := strings.TrimSpace(u.Username)
		if name == "" {
			name = strings.TrimSpace(u.UserKey)
		}
		if name == "" {
			name = u.Id
		}
		out = append(out, CollaboratorCandidate{UserID: u.Id, DisplayName: name, Department: dept})
		if len(out) >= 12 {
			break
		}
	}
	return out, nil
}

// RemoveCollaborator 移除协作者。
func (s *Service) RemoveCollaborator(ctx context.Context, userID, roomID, targetUserID string) (mtopic.Room, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return mtopic.Room{}, err
	}
	room, err := s.svc.RoomRepo.RemoveCollaborator(ctx, roomID, targetUserID)
	if err == nil {
		s.enrichRoomCollaborators(ctx, &room)
	}
	return room, err
}

// ───────────────────────── Threads ─────────────────────────

// ListThreads 频道内话题。
func (s *Service) ListThreads(ctx context.Context, userID, roomID string) ([]mtopic.Thread, error) {
	room, err := s.getRoomFor(ctx, userID, roomID)
	if err != nil {
		return nil, err
	}
	threads, err := s.svc.ThreadRepo.ListByRoom(ctx, roomID)
	if err != nil {
		return nil, err
	}
	s.enrichThreadLiveStatus(ctx, room.OriginRequirementID, threads)
	return threads, nil
}

// CreateThread 新建话题（锁定 provider）。
func (s *Service) CreateThread(ctx context.Context, userID, roomID, title, providerReq string) (mtopic.Thread, error) {
	room, err := s.getRoomFor(ctx, userID, roomID)
	if err != nil {
		return mtopic.Thread{}, err
	}
	provider := resolveProvider(providerReq, room.DefaultProvider)
	resolved := time.Now().UTC()
	thread := mtopic.Thread{
		TopicID:            newID("top"),
		RoomID:             roomID,
		Title:              title,
		Status:             "active",
		Provider:           provider,
		ProviderRequested:  providerReq,
		ProviderResolvedAt: &resolved,
	}
	created, err := s.svc.ThreadRepo.Create(ctx, thread)
	if err != nil {
		return created, err
	}
	_ = s.svc.RoomRepo.IncTopicCount(ctx, roomID, 1)
	return created, nil
}

// GetThread 取话题。
func (s *Service) GetThread(ctx context.Context, userID, topicID string) (mtopic.Thread, error) {
	t, _, err := s.getThreadFor(ctx, userID, topicID)
	return t, err
}

// PatchThread 更新话题（标题/状态/摘要）。摘要变化时广播 summary.updated，让摘要 tab 与其他观察者实时刷新。
func (s *Service) PatchThread(ctx context.Context, userID, topicID string, patch map[string]any) (mtopic.Thread, error) {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return mtopic.Thread{}, err
	}
	set := filterFields(patch, map[string]bool{"title": true, "status": true, "summary": true, "capabilityScope": true})
	updated, err := s.svc.ThreadRepo.Update(ctx, topicID, set)
	if err != nil {
		return updated, err
	}
	if sm, ok := set["summary"].(string); ok && strings.TrimSpace(sm) != "" {
		s.emit(topicID, map[string]any{
			"type": "summary.updated", "topicId": topicID, "summary": sm, "at": nowMs(),
		})
	}
	return updated, nil
}

// DeleteThread 删除话题及其消息。
func (s *Service) DeleteThread(ctx context.Context, userID, topicID string) error {
	thread, _, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return err
	}
	_ = s.svc.TopicMessageRepo.DeleteByTopic(ctx, topicID)
	_ = s.svc.TopicRoundRepo.DeleteByTopic(ctx, topicID)
	if err := s.svc.ThreadRepo.Delete(ctx, topicID); err != nil {
		return err
	}
	_ = s.svc.RoomRepo.IncTopicCount(ctx, thread.RoomID, -1)
	return nil
}

func resolveProvider(req, roomDefault string) string {
	pick := req
	if pick == "" || pick == "auto" {
		pick = roomDefault
	}
	switch pick {
	case "claude", "codex", "cursor":
		return pick
	default:
		return "claude"
	}
}

func filterFields(patch map[string]any, allowed map[string]bool) map[string]any {
	set := make(map[string]any, len(patch))
	for k, v := range patch {
		if allowed[k] {
			set[k] = v
		}
	}
	return set
}

var _ = repo.ErrTopicNotFound
