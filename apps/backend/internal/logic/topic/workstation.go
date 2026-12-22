package topic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"

	"go.mongodb.org/mongo-driver/bson"
)

// RequirementWorkstationInput 「进入工作站」携带的上下文。
//
// 设计取舍（MVP）：链接落在 Topic 侧(Mongo)，上下文由前端从卡片详情带入，
// 避免后端跨库(PostgreSQL↔Mongo)联表。详见 docs/topic/MVP-需求与设计.md §8。
type RequirementWorkstationInput struct {
	RequirementID         string `json:"requirementId"`
	RequirementNo         string `json:"requirementNo"`
	RequirementTitle      string `json:"requirementTitle"`
	RequirementDesc       string `json:"requirementDesc"`
	NodeID                string `json:"nodeId"`
	CardTitle             string `json:"cardTitle"`
	PhaseCode             string `json:"phaseCode"`
	CardStatus            string `json:"cardStatus"`
	PromptTemplate        string `json:"promptTemplate"`
	Acceptance            string `json:"acceptance"`
	ProjectID             string `json:"projectId"`
	ReuseExistingThreadID string `json:"reuseExistingThreadId"`
	Provider              string `json:"provider"`
}

// RequirementWorkstationResult 工作站话题链接。
type RequirementWorkstationResult struct {
	TopicThreadID string `json:"topicThreadId"`
	RoomID        string `json:"roomId"`
	Created       bool   `json:"created"`
}

// GetRequirementWorkstationLink 查卡片(node)是否已关联工作站话题（M3 回链）。
// 未关联时返回空 TopicThreadID（非错误）。
func (s *Service) GetRequirementWorkstationLink(ctx context.Context, _ /*userID*/, nodeID string) (RequirementWorkstationResult, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return RequirementWorkstationResult{}, nil
	}
	t, err := s.svc.ThreadRepo.FindByOriginNode(ctx, nodeID)
	if err != nil {
		if errors.Is(err, repo.ErrTopicNotFound) {
			return RequirementWorkstationResult{}, nil
		}
		return RequirementWorkstationResult{}, err
	}
	return RequirementWorkstationResult{TopicThreadID: t.TopicID, RoomID: t.RoomID, Created: false}, nil
}

// EnsureRequirementWorkstation 为某需求卡片创建/复用一个工作站话题（M1/M2/M3/M6）。
// 幂等：同一卡片重复进入只建一次话题。
func (s *Service) EnsureRequirementWorkstation(ctx context.Context, userID string, in RequirementWorkstationInput) (RequirementWorkstationResult, error) {
	in.NodeID = strings.TrimSpace(in.NodeID)
	if in.NodeID == "" || strings.TrimSpace(in.RequirementID) == "" {
		return RequirementWorkstationResult{}, fmt.Errorf("缺少需求或卡片标识")
	}

	origin := &mtopic.ThreadOrigin{
		Type:               "requirement",
		RequirementID:      in.RequirementID,
		RequirementNo:      in.RequirementNo,
		NodeID:             in.NodeID,
		CardTitle:          in.CardTitle,
		PhaseCode:          in.PhaseCode,
		CardStatusSnapshot: in.CardStatus,
		ProjectID:          in.ProjectID,
	}

	// 1) M6：显式关联已有话题。
	if id := strings.TrimSpace(in.ReuseExistingThreadID); id != "" {
		t, _, err := s.getThreadFor(ctx, userID, id)
		if err != nil {
			return RequirementWorkstationResult{}, err
		}
		if _, err := s.svc.ThreadRepo.Update(ctx, id, bson.M{"origin": origin}); err != nil {
			return RequirementWorkstationResult{}, err
		}
		return RequirementWorkstationResult{TopicThreadID: t.TopicID, RoomID: t.RoomID, Created: false}, nil
	}

	// 2) 幂等：卡片已关联则直接返回。
	if t, err := s.svc.ThreadRepo.FindByOriginNode(ctx, in.NodeID); err == nil {
		return RequirementWorkstationResult{TopicThreadID: t.TopicID, RoomID: t.RoomID, Created: false}, nil
	} else if !errors.Is(err, repo.ErrTopicNotFound) {
		return RequirementWorkstationResult{}, err
	}

	// 3) 懒创建/复用本需求的频道。
	room, err := s.svc.RoomRepo.FindByOriginRequirement(ctx, in.RequirementID)
	if errors.Is(err, repo.ErrTopicNotFound) {
		room, err = s.createRequirementRoom(ctx, userID, in)
	}
	if err != nil {
		return RequirementWorkstationResult{}, err
	}
	s.ensureCollaborator(ctx, &room, userID)

	// 4) 建话题（带 origin），标题=卡片名。
	title := strings.TrimSpace(in.CardTitle)
	if title == "" {
		title = "需求工作站"
	}
	provider := resolveProvider(in.Provider, room.DefaultProvider)
	resolved := time.Now().UTC()
	thread, err := s.svc.ThreadRepo.Create(ctx, mtopic.Thread{
		TopicID:            newID("top"),
		RoomID:             room.RoomID,
		Title:              title,
		Status:             "active",
		Provider:           provider,
		ProviderRequested:  in.Provider,
		ProviderResolvedAt: &resolved,
		Origin:             origin,
	})
	if err != nil {
		return RequirementWorkstationResult{}, err
	}
	_ = s.svc.RoomRepo.IncTopicCount(ctx, room.RoomID, 1)

	// 5) 注入首条 system 上下文消息。
	s.injectRequirementContext(ctx, thread.TopicID, room.RoomID, in)

	return RequirementWorkstationResult{TopicThreadID: thread.TopicID, RoomID: room.RoomID, Created: true}, nil
}

func (s *Service) createRequirementRoom(ctx context.Context, userID string, in RequirementWorkstationInput) (mtopic.Room, error) {
	name := strings.TrimSpace(in.RequirementTitle)
	if name == "" {
		name = "需求工作站"
	}
	if strings.TrimSpace(in.RequirementNo) != "" {
		name = fmt.Sprintf("%s（%s）", name, in.RequirementNo)
	}
	room := mtopic.Room{
		RoomID:              newID("rm"),
		Name:                name,
		Description:         "需求工作站（由「进入工作站」自动创建）",
		Icon:                "📋",
		OwnerID:             userID,
		OriginRequirementID: in.RequirementID,
		Members:             []mtopic.RoomMember{},
		DefaultMode:         "sequential",
		Collaborators: []mtopic.Collaborator{{
			UserID:      userID,
			DisplayName: s.displayNameForUser(ctx, userID),
			ProjectRole: "owner",
			JoinedAt:    time.Now().UTC(),
		}},
		Status: "active",
		Tags:   []string{},
	}
	return s.svc.RoomRepo.Create(ctx, room)
}

// ensureCollaborator 让需求成员共享同一工作站频道：非 owner 且非已有协作者时加入为 editor。
func (s *Service) ensureCollaborator(ctx context.Context, room *mtopic.Room, userID string) {
	if room.OwnerID == userID {
		return
	}
	for _, c := range room.Collaborators {
		if c.UserID == userID {
			return
		}
	}
	updated, err := s.svc.RoomRepo.AddCollaborator(ctx, room.RoomID, mtopic.Collaborator{
		UserID:      userID,
		DisplayName: s.displayNameForUser(ctx, userID),
		ProjectRole: "editor",
		JoinedAt:    time.Now().UTC(),
	})
	if err == nil {
		*room = updated
	}
}

// injectRequirementContext 写入首条 system 消息，把需求/卡片/验收标准喂给 AI（M2）。
func (s *Service) injectRequirementContext(ctx context.Context, topicID, roomID string, in RequirementWorkstationInput) {
	var b strings.Builder
	b.WriteString("📋 本话题来自需求任务，请围绕以下卡片目标协作产出。\n\n")
	if strings.TrimSpace(in.RequirementNo) != "" || strings.TrimSpace(in.RequirementTitle) != "" {
		b.WriteString(fmt.Sprintf("【需求】%s %s\n", strings.TrimSpace(in.RequirementNo), strings.TrimSpace(in.RequirementTitle)))
	}
	if strings.TrimSpace(in.RequirementDesc) != "" {
		b.WriteString(fmt.Sprintf("【需求描述】%s\n", strings.TrimSpace(in.RequirementDesc)))
	}
	if strings.TrimSpace(in.CardTitle) != "" {
		b.WriteString(fmt.Sprintf("【卡片】%s", strings.TrimSpace(in.CardTitle)))
		if strings.TrimSpace(in.PhaseCode) != "" {
			b.WriteString(fmt.Sprintf("（%s 阶段）", strings.TrimSpace(in.PhaseCode)))
		}
		b.WriteString("\n")
	}
	if strings.TrimSpace(in.PromptTemplate) != "" {
		b.WriteString(fmt.Sprintf("【任务说明】%s\n", strings.TrimSpace(in.PromptTemplate)))
	}
	if strings.TrimSpace(in.Acceptance) != "" {
		b.WriteString(fmt.Sprintf("【验收标准】%s\n", strings.TrimSpace(in.Acceptance)))
	}
	text := strings.TrimRight(b.String(), "\n")

	saved, err := s.svc.TopicMessageRepo.Insert(ctx, mtopic.Message{
		MessageID: newID("msg"),
		TopicID:   topicID,
		RoomID:    roomID,
		Role:      mtopic.RoleSystem,
		Content:   text,
		Status:    mtopic.MsgCompleted,
	})
	if err != nil {
		return
	}
	_ = s.svc.ThreadRepo.IncrementStats(ctx, topicID, 1, 0, 0)
	s.emit(topicID, map[string]any{
		"type": "message.appended", "topicId": topicID, "messageId": saved.MessageID,
		"role": "system", "content": text, "status": "completed", "at": nowMs(),
	})
}
