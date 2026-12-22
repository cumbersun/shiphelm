package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

var errFeedbackGroupReconciliation = errors.New("feedback group delivery requires reconciliation: UUID deduplication window expired with missing receipts")

// Lark's send-message UUID is deduplicated for one hour, not indefinitely.
// https://larksuite.github.io/oapi-sdk-java/com/lark/oapi/service/im/v1/model/CreateMessageReqBody.Builder.html#uuid(java.lang.String)
func feedbackGroupsNeedReconciliation(notice *FeedbackNotification, delivery repo.FeedbackNotificationDelivery, now time.Time) bool {
	if notice == nil || notice.Action != "create" || delivery.Attempts < 2 || delivery.FirstAttemptAt == 0 || now.Before(time.Unix(delivery.FirstAttemptAt, 0).Add(time.Hour)) {
		return false
	}
	for _, group := range notice.CollaborationGroups {
		if delivery.Receipts["chat:"+group.ChatID] == "" {
			return true
		}
	}
	return false
}

func (l *LifecycleAPILogic) feedbackCreationCard(row *repo.FeedbackTicketRecord, people []repo.FeedbackParticipantRecord, notice *FeedbackNotification) (*larknotify.FeedbackCreationCard, error) {
	card := &larknotify.FeedbackCreationCard{Title: row.Title, FeedbackNo: row.FeedbackNo, StatusLabel: "待受理", TypeLabel: map[string]string{"suggestion": "建议", "issue": "问题"}[row.FeedbackType]}
	var attributes types.FeedbackAttributes
	if err := json.Unmarshal(row.Attributes, &attributes); err != nil {
		return nil, err
	}
	card.SiteLabel = strings.Join(attributes.Site, "、")
	card.ClientTypes, card.Tags = strings.Join(attributes.ClientTypes, "、"), strings.Join(attributes.TagIDs, "、")
	if row.BusinessID != nil {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("business").Select("name").Where("id=?", *row.BusinessID).Scan(&card.BusinessName).Error; err != nil {
			return nil, err
		}
	}
	ids := []string{}
	for _, person := range people {
		ids = append(ids, person.UserID)
	}
	var users []struct{ ID, Username, UserKey string }
	if len(ids) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("users").Select("id,username,user_key").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
	}
	usersByID := make(map[string]larknotify.FeedbackCardAssignee, len(users))
	for _, user := range users {
		// The collaboration group integration uses user_key as the tenant's Lark user_id.
		usersByID[user.ID] = larknotify.FeedbackCardAssignee{Name: user.Username, LarkUserID: user.UserKey}
	}
	reviewerRole := feedbackEvaluationRole(row.FeedbackType)
	byRole := map[string][]string{}
	card.Assignees = map[string][]larknotify.FeedbackCardAssignee{}
	for _, person := range people {
		assignee := usersByID[person.UserID]
		if assignee.Name == "" {
			continue
		}
		role := strings.ToUpper(person.RoleCode)
		byRole[role] = append(byRole[role], assignee.Name)
		switch role {
		case "TS", reviewerRole, "TSCHECK", "WATCHER":
			card.Assignees[role] = append(card.Assignees[role], assignee)
		}
	}
	card.TSNames, card.TSCheckNames, card.WatcherNames = strings.Join(byRole["TS"], "、"), strings.Join(byRole["TSCHECK"], "、"), strings.Join(byRole["WATCHER"], "、")
	card.ReviewerNames = strings.Join(byRole[reviewerRole], "、")
	link, err := feedbackNotificationURL(l.ctx, l.svcCtx, row.ID, notice)
	card.DetailURL = link
	return card, err
}

func deliverFeedbackCreationGroups(ctx context.Context, sender interface {
	SendMessageWithUUID(context.Context, string, string, string, string, string) (string, error)
}, feedbackID string, notice *FeedbackNotification, receipts map[string]string, saveReceipt func(string, string) error) error {
	if notice == nil || notice.Action != "create" || len(notice.CollaborationGroups) == 0 {
		return nil
	}
	if notice.CreationCard == nil {
		return errors.New("feedback creation card snapshot is missing")
	}
	content, err := json.Marshal(larknotify.BuildFeedbackCreationCard(*notice.CreationCard))
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, group := range notice.CollaborationGroups {
		key := "chat:" + group.ChatID
		if seen[key] || receipts[key] != "" {
			continue
		}
		seen[key] = true
		if group.ChatID == "" {
			return errors.New("feedback chat target is missing")
		}
		messageUUID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("feedback:create:"+feedbackID+":"+key)).String()
		messageID, err := sender.SendMessageWithUUID(ctx, group.ChatID, "chat_id", "interactive", string(content), messageUUID)
		if err != nil {
			return err
		}
		if messageID == "" {
			return errors.New("feedback chat message receipt is missing")
		}
		if saveReceipt != nil {
			if err := saveReceipt(key, messageID); err != nil {
				return err
			}
		}
	}
	return nil
}
