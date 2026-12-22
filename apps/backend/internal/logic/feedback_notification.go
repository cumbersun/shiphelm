package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
	"sort"
	"strconv"
	"strings"
)

// Kept in the existing SQL outbox payload; not a new queue or business state.
type FeedbackNotification struct {
	CollaborationGroups []types.FeedbackCollaborationGroup `json:"collaborationGroups,omitempty"`
	CreationCard        *larknotify.FeedbackCreationCard   `json:"creationCard,omitempty"`
	SpaceID             string                             `json:"spaceId"`
	FeedbackNo          string                             `json:"feedbackNo"`
	Title               string                             `json:"title"`
	Action              string                             `json:"action"`
	Stage               string                             `json:"stage,omitempty"`
	BaseURL             string                             `json:"baseURL,omitempty"`
	HandlerIDs          []string                           `json:"handlerIds,omitempty"`
	RecipientIDs        []string                           `json:"recipientIds"`
}

func feedbackNotificationAction(action string) bool {
	switch action {
	case "auto_advance", "linked_status_changed", "progression_blocked", "create", "accept", "submit_suggestion_evaluation", "submit_issue_evaluation", "submit_processing", "confirm_pass", "return_processing", "return_confirmation", "resume", "close", "suspend":
		return true
	}
	return false
}

func feedbackNotificationForAction(row *repo.FeedbackTicketRecord, action, actor string, people []repo.FeedbackParticipantRecord) *FeedbackNotification {
	if row == nil || !feedbackNotificationAction(action) {
		return nil
	}
	role := feedbackNodeRole(row)
	targets := map[string]bool{}
	if row.CurrentStep == "acceptance" {
		targets[row.CreatedBy] = true
	}
	if action == "close" || action == "suspend" {
		role = "TS"
		targets[row.CreatedBy] = true
	}
	for _, person := range people {
		if strings.EqualFold(person.RoleCode, role) || ((action == "linked_status_changed" || action == "progression_blocked") && (strings.EqualFold(person.RoleCode, "WATCHER") || strings.EqualFold(person.RoleCode, "TS"))) {
			targets[person.UserID] = true
		}
	}
	// Node duties can belong to the operator too (including TS = TSCheck).
	// A successful transition must still reach that responsible person.
	delete(targets, "")
	ids := make([]string, 0, len(targets))
	for id := range targets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil
	}
	return &FeedbackNotification{SpaceID: row.SpaceID, FeedbackNo: row.FeedbackNo, Title: row.Title, Action: action, Stage: row.Stage, HandlerIDs: feedbackHandlerIDs(row, people), RecipientIDs: ids}
}

func feedbackNotificationLabel(notice *FeedbackNotification) string {
	labels := map[string]string{"auto_advance": "确认中", "linked_status_changed": "关联项状态已变化", "progression_blocked": "关联异常，请修复后重新提交", "create": "待受理", "accept": "受理中", "submit_suggestion_evaluation": "确认中", "submit_issue_evaluation": "确认中", "submit_processing": "确认中", "confirm_pass": "审核中", "return_processing": "退回受理中", "return_confirmation": "退回确认中", "close": "已关闭", "suspend": "已挂起"}
	if notice.Action == "resume" {
		stage := map[string]string{"processing": "受理中", "pending_confirmation": "确认中"}[notice.Stage]
		if stage == "" {
			return "已继续处理"
		} // Older queued intents have no stage snapshot.
		return "继续处理 · " + stage
	}
	return labels[notice.Action]
}

func feedbackRecipientCanRead(ctx context.Context, service *svc.ServiceContext, userID, spaceID string) (bool, error) {
	if service.BusinessScopeRepo == nil || service.RoleAssignmentsModel == nil {
		return false, errors.New("feedback notification permission dependencies unavailable")
	}
	admin, err := service.RoleAssignmentsModel.IsSystemAdmin(ctx, userID)
	if err != nil {
		return false, err
	}
	var spaces []string
	// Match the existing Web middleware's configured bypass without changing
	// roles, memberships or the normal permission-revocation check.
	if admin || service.Conf().Auth.DisableMiddleware {
		spaces, err = service.BusinessScopeRepo.GetAllSpaceIDs(ctx)
	} else {
		managed, e := service.BusinessScopeRepo.GetManagedSpaceIDs(ctx, userID)
		if e != nil {
			return false, e
		}
		spaces = append(spaces, managed...)
		defaults, e := service.BusinessScopeRepo.GetDefaultSpaceIDs(ctx)
		if e != nil {
			return false, e
		}
		spaces = append(spaces, defaults...)
		businesses, e := service.BusinessScopeRepo.GetBusinessIDsByUserID(ctx, userID)
		if e != nil {
			return false, e
		}
		members, e := service.BusinessScopeRepo.GetSpaceIDsByBusinessIDs(ctx, businesses)
		if e != nil {
			return false, e
		}
		spaces = append(spaces, members...)
		if service.CrossSpaceCache != nil {
			// BusinessIsolationValidator includes businesses visible through
			// managed/default spaces when resolving cross-space collaboration.
			visibleSpaces := append(append([]string{}, managed...), defaults...)
			if len(visibleSpaces) > 0 {
				visibleBusinesses, e := service.BusinessScopeRepo.GetBusinessIDsBySpaceIDs(ctx, visibleSpaces)
				if e != nil {
					return false, e
				}
				businesses = append(businesses, visibleBusinesses...)
			}
			spaces = append(spaces, service.CrossSpaceCache.QuerySpaceIDs(ctx, businesses)...)
		}
	}
	if err != nil {
		return false, err
	}
	for _, id := range spaces {
		if strings.TrimSpace(id) == spaceID {
			return true, nil
		}
	}
	return false, nil
}

// Legacy observers and transactional producers can serialize the same instant
// with different timezone offsets. Canonicalize the dependency event at the
// delivery boundary, including old queued payloads; keep real transitions and
// processing generations distinct and retain existing receipt/retry behavior.
func feedbackNotificationDeliveryKey(command CreateActivityEventCommand) string {
	parts := strings.Split(command.DedupeKey, ":")
	if len(parts) != 6 || parts[0] != "feedback" || parts[1] != command.ObjectID || parts[3] != "codrive-state" || parts[5] != "linked_status_changed" || command.Detail == nil {
		return command.DedupeKey
	}
	if generation, err := strconv.ParseInt(parts[2], 10, 64); err != nil || generation < 0 {
		return command.DedupeKey
	}
	raw, err := json.Marshal(command.Detail.DetailTarget["dependencies"])
	if err != nil || string(raw) == "null" {
		return command.DedupeKey
	}
	var targets []repo.FeedbackDependency
	if err := json.Unmarshal(raw, &targets); err != nil {
		return command.DedupeKey
	}
	for i := range targets {
		targets[i].UpdatedAt = targets[i].UpdatedAt.UTC()
	}
	parts[4] = feedbackDependencyRevision(targets)
	return strings.Join(parts, ":")
}

func deliverFeedbackNotification(ctx context.Context, service *svc.ServiceContext, command CreateActivityEventCommand) error {
	return deliverFeedbackNotificationWithReceipts(ctx, service, command, nil, nil)
}

func deliverFeedbackNotificationWithReceipts(ctx context.Context, service *svc.ServiceContext, command CreateActivityEventCommand, receipts map[string]string, saveReceipt func(string, string) error) error {
	notice := command.FeedbackNotification
	if notice == nil || !feedbackNotificationAction(notice.Action) || command.ObjectType != "feedback" {
		return nil
	}
	if service == nil || service.LarkOpenAPIClient == nil || !service.LarkOpenAPIClient.Ready() {
		return errors.New("feedback notification bot unavailable; retain intent for retry")
	}
	if service.FeedbackRepo == nil {
		return errors.New("feedback notification dependencies unavailable")
	}
	ticket, err := service.FeedbackRepo.FindOne(ctx, command.ObjectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if ticket.DeletedAt != nil {
		return nil
	}
	// Older automatic producers have no stage/handler fields on the notice,
	// but their transition changes and handler snapshot remain authoritative.
	if notice.Stage == "" {
		copy := *notice
		notice = &copy
		if command.Detail != nil {
			for _, change := range command.Detail.Changes {
				if change.Field == "stage" {
					notice.Stage, _ = change.NewValue.(string)
				}
			}
			if raw, e := json.Marshal(command.Detail.DetailTarget["handlers"]); e == nil {
				_ = json.Unmarshal(raw, &notice.HandlerIDs)
			}
		}
		if notice.Stage == "" {
			if notice.Action == "auto_advance" {
				notice.Stage = "pending_confirmation"
			} else {
				notice.Stage = ticket.Stage
			}
		}
	}
	if ticket.SpaceID != notice.SpaceID {
		return errors.New("feedback notification space mismatch")
	}
	if err := deliverFeedbackCreationGroups(ctx, service.LarkOpenAPIClient, command.ObjectID, notice, receipts, saveReceipt); err != nil {
		return err
	}
	if len(notice.RecipientIDs) == 0 {
		return nil
	}
	if service.UsersModel == nil {
		return errors.New("feedback notification user repository unavailable")
	}
	people, err := service.FeedbackRepo.Participants(ctx, ticket.ID)
	if err != nil {
		return err
	}
	active := map[string]bool{ticket.CreatedBy: true}
	for _, person := range people {
		active[person.UserID] = true
	}
	lookupIDs := append([]string{}, notice.RecipientIDs...)
	lookupIDs = append(lookupIDs, ticket.CreatedBy)
	lookupIDs = append(lookupIDs, notice.HandlerIDs...)
	users, err := service.UsersModel.FindByIDs(ctx, lookupIDs)
	if err != nil {
		return err
	}
	link, err := feedbackNotificationURL(ctx, service, ticket.ID, notice)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, user := range users {
		if user != nil {
			names[user.Id] = user.Username
		}
	}
	handlers := []string{}
	for _, id := range notice.HandlerIDs {
		if name := names[id]; name != "" {
			handlers = append(handlers, name)
		}
	}
	state := map[string]string{"pending_acceptance": "待受理", "processing": "受理中", "pending_confirmation": "确认中", "pending_review": "审核中", "closed": "已关闭"}[notice.Stage]
	if state == "" {
		state = feedbackNotificationLabel(notice)
	}
	if notice.Action == "suspend" {
		state = "已挂起"
	}
	content, err := json.Marshal(larknotify.BuildFeedbackNotificationCard(larknotify.FeedbackNotificationCard{FeedbackNo: notice.FeedbackNo, Title: notice.Title, CreatorName: names[ticket.CreatedBy], AssigneeNames: strings.Join(handlers, "、"), StatusLabel: state, ActionLine: feedbackNotificationLabel(notice), DetailURL: link}))
	if err != nil {
		return err
	}
	recipients := map[string]bool{}
	for _, id := range notice.RecipientIDs {
		recipients[id] = true
	}
	for _, user := range users {
		if user == nil || !recipients[user.Id] || !active[user.Id] || !strings.EqualFold(user.Status, "ACTIVE") {
			continue
		}
		if receipts[user.Id] != "" {
			continue
		}
		allowed, err := feedbackRecipientCanRead(ctx, service, user.Id, notice.SpaceID)
		if err != nil {
			return err
		}
		if !allowed {
			logx.WithContext(ctx).Infof("[feedback-notification] skipped feedback_id=%s action=%s recipient_user_id=%s reason=space_access_revoked", ticket.ID, notice.Action, user.Id)
			continue
		}
		receiveID, receiveType := larknotify.ExtractUserLarkReceiveIdentity(user)
		if receiveID == "" {
			return fmt.Errorf("feedback notification recipient %s has no Lark identity", user.Id)
		}
		key := uuid.NewSHA1(uuid.NameSpaceOID, []byte(feedbackNotificationDeliveryKey(command)+":"+user.Id)).String()
		messageID, err := service.LarkOpenAPIClient.SendMessageWithUUID(ctx, receiveID, receiveType, "interactive", string(content), key)
		if err != nil {
			return err
		}
		if saveReceipt != nil {
			if err := saveReceipt(user.Id, messageID); err != nil {
				return err
			}
		}
		logx.WithContext(ctx).Infof("[feedback-notification] delivered feedback_id=%s action=%s recipient_user_id=%s message_id=%s intent_id=%s", ticket.ID, notice.Action, user.Id, messageID, key)
	}
	return nil
}
