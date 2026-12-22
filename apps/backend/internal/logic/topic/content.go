package topic

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
)

// ───────────────────────── Documents ─────────────────────────

// ListTopicDocuments 话题下文档。
func (s *Service) ListTopicDocuments(ctx context.Context, userID, topicID string) ([]mtopic.Doc, error) {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return nil, err
	}
	docs, err := s.svc.TopicDocRepo.ListByTopic(ctx, topicID)
	if err != nil {
		return nil, err
	}
	return filterVisibleDocs(docs, userID), nil
}

// ListRoomDocuments 频道下文档。
func (s *Service) ListRoomDocuments(ctx context.Context, userID, roomID string) ([]mtopic.Doc, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return nil, err
	}
	docs, err := s.svc.TopicDocRepo.ListByRoom(ctx, roomID)
	if err != nil {
		return nil, err
	}
	return filterVisibleDocs(docs, userID), nil
}

func filterVisibleDocs(docs []mtopic.Doc, userID string) []mtopic.Doc {
	out := docs[:0]
	for _, d := range docs {
		if d.Visibility == "private" && d.CreatedByUserID != userID {
			continue
		}
		out = append(out, d)
	}
	return out
}

// CreateDocInput 新建文档入参。
type CreateDocInput struct {
	Title           string `json:"title"`
	Content         string `json:"content"`
	Visibility      string `json:"visibility"`
	SourceMessageID string `json:"sourceMessageId"`
	DeliverableType string `json:"deliverableType"`
}

// CreateDocument 新建文档。
func (s *Service) CreateDocument(ctx context.Context, userID, topicID string, in CreateDocInput) (mtopic.Doc, error) {
	thread, _, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return mtopic.Doc{}, err
	}
	vis := in.Visibility
	if vis == "" {
		vis = "shared"
	}
	doc := mtopic.Doc{
		DocID: newID("doc"), TopicID: topicID, RoomID: thread.RoomID, Title: in.Title,
		Content: in.Content, Visibility: vis, CreatedByUserID: userID,
		SourceMessageID: in.SourceMessageID, DeliverableType: in.DeliverableType, Version: 1,
	}
	created, err := s.svc.TopicDocRepo.Create(ctx, doc)
	if err == nil {
		s.emit(topicID, map[string]any{"type": "document.changed", "topicId": topicID, "action": "created", "docId": created.DocID})
	}
	return created, err
}

// UpdateDocument 更新文档。
func (s *Service) UpdateDocument(ctx context.Context, userID, docID string, patch map[string]any) (mtopic.Doc, error) {
	doc, err := s.svc.TopicDocRepo.Get(ctx, docID)
	if err != nil {
		return doc, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, doc.TopicID); err != nil {
		return doc, err
	}
	patch["humanEdited"] = true
	set := filterFields(patch, map[string]bool{"title": true, "content": true, "visibility": true, "deliverableType": true, "humanEdited": true})
	updated, err := s.svc.TopicDocRepo.Update(ctx, docID, set)
	if err == nil {
		s.emit(doc.TopicID, map[string]any{"type": "document.changed", "topicId": doc.TopicID, "action": "updated", "docId": docID})
	}
	return updated, err
}

// DeleteDocument 删除文档。
func (s *Service) DeleteDocument(ctx context.Context, userID, docID string) error {
	doc, err := s.svc.TopicDocRepo.Get(ctx, docID)
	if err != nil {
		return err
	}
	if _, _, err := s.getThreadFor(ctx, userID, doc.TopicID); err != nil {
		return err
	}
	if err := s.svc.TopicDocRepo.Delete(ctx, docID); err != nil {
		return err
	}
	s.emit(doc.TopicID, map[string]any{"type": "document.changed", "topicId": doc.TopicID, "action": "deleted", "docId": docID})
	return nil
}

// ───────────────────────── Artifacts ─────────────────────────

// ListArtifactsByTopic 话题下产物。
func (s *Service) ListArtifactsByTopic(ctx context.Context, userID, topicID string) ([]mtopic.Artifact, error) {
	if _, _, err := s.getThreadFor(ctx, userID, topicID); err != nil {
		return nil, err
	}
	return s.svc.TopicArtifactRepo.ListByTopic(ctx, topicID)
}

// ListArtifactsByRoom 频道下产物。
func (s *Service) ListArtifactsByRoom(ctx context.Context, userID, roomID string) ([]mtopic.Artifact, error) {
	if _, err := s.getRoomFor(ctx, userID, roomID); err != nil {
		return nil, err
	}
	return s.svc.TopicArtifactRepo.ListByRoom(ctx, roomID)
}

// GetArtifact 取产物元信息。
func (s *Service) GetArtifact(ctx context.Context, userID, artifactID string) (mtopic.Artifact, error) {
	a, err := s.svc.TopicArtifactRepo.Get(ctx, artifactID)
	if err != nil {
		return a, err
	}
	if _, _, err := s.getThreadFor(ctx, userID, a.TopicID); err != nil {
		return a, err
	}
	return a, nil
}

// GetArtifactSource 取产物 HTML 正文（供预览 iframe）。优先内联 Content，缺省则空。
func (s *Service) GetArtifactSource(ctx context.Context, userID, artifactID string) (string, error) {
	a, err := s.GetArtifact(ctx, userID, artifactID)
	if err != nil {
		return "", err
	}
	return a.Content, nil
}

// ListArtifactVersions 产物版本链。
func (s *Service) ListArtifactVersions(ctx context.Context, userID, artifactID string) ([]mtopic.Artifact, error) {
	a, err := s.GetArtifact(ctx, userID, artifactID)
	if err != nil {
		return nil, err
	}
	group := a.VersionGroupID
	if group == "" {
		group = a.ArtifactID
	}
	return s.svc.TopicArtifactRepo.ListVersions(ctx, group)
}

// CreateArtifactInput 新建产物入参（HTML 正文由本机 bridge 落盘，云端保存本地入口元信息）。
type CreateArtifactInput struct {
	ArtifactID            string `json:"artifactId"` // 可选：本机 bridge 预分配的槽位 id；空则云端生成。
	Title                 string `json:"title"`
	HTML                  string `json:"html"`
	StorageKey            string `json:"storageKey"`
	WorkdirPath           string `json:"workdirPath"`
	EntryFile             string `json:"entryFile"`
	SourceMessageID       string `json:"sourceMessageId"`
	SourceAgentID         string `json:"sourceAgentId"`
	DeliverableType       string `json:"deliverableType"`
	IterateFromArtifactID string `json:"iterateFromArtifactId"` // 可选：基于上一版迭代（版本血缘）。
}

// CreateArtifact 登记/更新一个 HTML 产物（对齐 Pilot registerFromWrite：同 id 已存在则更新+广播 updated；
// 否则新建，迭代时继承版本血缘 versionGroupId/versionNumber/previousArtifactId）。默认 7 天过期。
func (s *Service) CreateArtifact(ctx context.Context, userID, topicID string, in CreateArtifactInput) (mtopic.Artifact, error) {
	thread, _, err := s.getThreadFor(ctx, userID, topicID)
	if err != nil {
		return mtopic.Artifact{}, err
	}
	size := int64(len(in.HTML))

	// 同一 artifactId 已存在（同一回合内多次 Write/Edit）→ 更新正文/大小/状态，广播 artifact.updated。
	if in.ArtifactID != "" {
		if existing, e := s.svc.TopicArtifactRepo.Get(ctx, in.ArtifactID); e == nil {
			set := bson.M{"content": in.HTML, "size": size, "status": "ready"}
			if existing.Title == "" && in.Title != "" {
				set["title"] = in.Title
			}
			if in.WorkdirPath != "" {
				set["workdirPath"] = in.WorkdirPath
			}
			if in.EntryFile != "" {
				set["entryFile"] = in.EntryFile
			}
			updated, uerr := s.svc.TopicArtifactRepo.Update(ctx, in.ArtifactID, set)
			if uerr == nil {
				s.emit(topicID, map[string]any{"type": "artifact.updated", "topicId": topicID, "artifactId": in.ArtifactID})
			}
			return updated, uerr
		}
	}

	artifactID := in.ArtifactID
	if artifactID == "" {
		artifactID = newID("art")
	}
	// 版本血缘：迭代 turn 继承首版的 versionGroupId，版本号 +1，记录上一版 id。
	versionGroupID := artifactID
	versionNumber := 1
	previousArtifactID := ""
	if in.IterateFromArtifactID != "" {
		if prev, e := s.svc.TopicArtifactRepo.Get(ctx, in.IterateFromArtifactID); e == nil {
			versionGroupID = prev.VersionGroupID
			if versionGroupID == "" {
				versionGroupID = prev.ArtifactID
			}
			versionNumber = prev.VersionNumber + 1
			previousArtifactID = prev.ArtifactID
		}
	}
	expires := time.Now().UTC().Add(7 * 24 * time.Hour)
	a := mtopic.Artifact{
		ArtifactID: artifactID, TopicID: topicID, RoomID: thread.RoomID, OwnerUserID: userID,
		Kind: "html", Title: in.Title, StorageKey: in.StorageKey, Content: in.HTML, EntryFile: "index.html",
		SourceMessageID: in.SourceMessageID, SourceAgentID: in.SourceAgentID,
		DeliverableType: in.DeliverableType, Status: "ready", Visibility: "shared",
		Size: size, ExpiresAt: &expires,
		VersionGroupID: versionGroupID, VersionNumber: versionNumber, PreviousArtifactID: previousArtifactID,
	}
	if in.WorkdirPath != "" {
		a.WorkdirPath = in.WorkdirPath
	}
	if in.EntryFile != "" {
		a.EntryFile = in.EntryFile
	}
	created, err := s.svc.TopicArtifactRepo.Create(ctx, a)
	if err == nil {
		s.emit(topicID, map[string]any{"type": "artifact.created", "topicId": topicID, "artifactId": created.ArtifactID})
	}
	return created, err
}

// UpdateArtifact 更新产物（pin/title 等）。
func (s *Service) UpdateArtifact(ctx context.Context, userID, artifactID string, patch map[string]any) (mtopic.Artifact, error) {
	a, err := s.GetArtifact(ctx, userID, artifactID)
	if err != nil {
		return a, err
	}
	set := filterFields(patch, map[string]bool{"title": true, "pinned": true, "visibility": true, "status": true, "deliverableType": true})
	updated, err := s.svc.TopicArtifactRepo.Update(ctx, artifactID, set)
	if err == nil {
		s.emit(a.TopicID, map[string]any{"type": "artifact.updated", "topicId": a.TopicID, "artifactId": artifactID})
	}
	return updated, err
}

// DeleteArtifact 删除产物。
func (s *Service) DeleteArtifact(ctx context.Context, userID, artifactID string) error {
	a, err := s.GetArtifact(ctx, userID, artifactID)
	if err != nil {
		return err
	}
	if err := s.svc.TopicArtifactRepo.Delete(ctx, artifactID); err != nil {
		return err
	}
	s.emit(a.TopicID, map[string]any{"type": "artifact.deleted", "topicId": a.TopicID, "artifactId": artifactID})
	return nil
}

// ───────────────────────── Role defs ─────────────────────────

// ListRoles 当前用户可见的角色定义（内置 + 自有）。
func (s *Service) ListRoles(ctx context.Context, userID string) ([]mtopic.RoleDef, error) {
	return s.svc.RoleDefRepo.ListVisible(ctx, userID)
}

// GetRole 取角色定义。
func (s *Service) GetRole(ctx context.Context, userID, roleDefID string) (mtopic.RoleDef, error) {
	return s.svc.RoleDefRepo.Get(ctx, roleDefID)
}

// CreateRoleInput 新建/复刻角色入参。
type CreateRoleInput struct {
	Name              string            `json:"name"`
	Description       string            `json:"description"`
	Avatar            string            `json:"avatar"`
	SystemPrompt      string            `json:"systemPrompt"`
	Category          string            `json:"category"`
	DefaultToolPolicy mtopic.ToolPolicy `json:"defaultToolPolicy"`
}

// CreateRole 新建用户自定义角色。
func (s *Service) CreateRole(ctx context.Context, userID string, in CreateRoleInput) (mtopic.RoleDef, error) {
	rd := mtopic.RoleDef{
		RoleDefID: newID("role"), Name: in.Name, Description: in.Description, Avatar: in.Avatar,
		SystemPrompt: in.SystemPrompt, DefaultToolPolicy: in.DefaultToolPolicy,
		Source: "user", OwnerID: userID, Version: "v1", Category: orStr(in.Category, "general"),
	}
	return s.svc.RoleDefRepo.Create(ctx, rd)
}

// ForkRole 从内置/他人角色复刻为自有。
func (s *Service) ForkRole(ctx context.Context, userID, roleDefID string) (mtopic.RoleDef, error) {
	src, err := s.svc.RoleDefRepo.Get(ctx, roleDefID)
	if err != nil {
		return src, err
	}
	rd := mtopic.RoleDef{
		RoleDefID: newID("role"), Name: src.Name + "（副本）", Description: src.Description,
		Avatar: src.Avatar, SystemPrompt: src.SystemPrompt, DefaultToolPolicy: src.DefaultToolPolicy,
		Source: "user", OwnerID: userID, ForkedFrom: src.RoleDefID, Version: "v1", Category: src.Category,
	}
	return s.svc.RoleDefRepo.Create(ctx, rd)
}

// UpdateRole 更新自有角色（不可改内置）。
func (s *Service) UpdateRole(ctx context.Context, userID, roleDefID string, patch map[string]any) (mtopic.RoleDef, error) {
	src, err := s.svc.RoleDefRepo.Get(ctx, roleDefID)
	if err != nil {
		return src, err
	}
	if src.Source == "builtin" || src.OwnerID != userID {
		return src, ErrForbidden
	}
	set := filterFields(patch, map[string]bool{"name": true, "description": true, "avatar": true, "systemPrompt": true, "category": true, "defaultToolPolicy": true})
	return s.svc.RoleDefRepo.Update(ctx, roleDefID, set)
}

// DeleteRole 删除自有角色。
func (s *Service) DeleteRole(ctx context.Context, userID, roleDefID string) error {
	src, err := s.svc.RoleDefRepo.Get(ctx, roleDefID)
	if err != nil {
		return err
	}
	if src.Source == "builtin" || src.OwnerID != userID {
		return ErrForbidden
	}
	return s.svc.RoleDefRepo.Delete(ctx, roleDefID)
}

func orStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
