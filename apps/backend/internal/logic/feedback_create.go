package logic

import (
	"context"
	"encoding/json"
	"html"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

type FeedbackCreateRequest struct {
	FeedbackSource *string                    `json:"feedbackSource,omitempty"`
	SpaceID        string                     `json:"spaceId"`
	FeedbackType   string                     `json:"feedbackType"`
	Title          string                     `json:"title"`
	Description    string                     `json:"description"`
	BusinessID     string                     `json:"businessId"`
	Attributes     types.FeedbackAttributes   `json:"attributes"`
	UserInfo       types.FeedbackUserInfo     `json:"userInfo"`
	Participants   []FeedbackParticipantInput `json:"participants,omitempty"`
	AttachmentIDs  []string                   `json:"attachmentIds,omitempty"`
}

var feedbackHTMLTag = regexp.MustCompile(`<[^>]*>`)

func feedbackDescriptionPresent(description string) bool {
	text := strings.TrimSpace(html.UnescapeString(feedbackHTMLTag.ReplaceAllString(description, "")))
	return text != "" || strings.Contains(strings.ToLower(description), "<img") || strings.Contains(strings.ToLower(description), "<video")
}

func (l *LifecycleAPILogic) validateFeedbackAttributes(spaceID, businessID string, attributes types.FeedbackAttributes) error {
	if uuid.Validate(businessID) != nil {
		return ErrFeedbackActionRequest
	}
	for index, id := range append([]string{businessID}, attributes.CollaborationBusinessIDs...) {
		if uuid.Validate(id) != nil {
			return ErrFeedbackActionRequest
		}
		var count int64
		err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("business AS b").Joins("JOIN space_business AS sb ON sb.business_id=b.id AND sb.deleted_at IS NULL").Where("b.id=? AND sb.space_id=? AND b.deleted_at IS NULL AND UPPER(b.status)='ACTIVE'", id, spaceID).Count(&count).Error
		if err != nil {
			return err
		}
		if count != 1 {
			field := "businessId"
			if index > 0 {
				field = "attributes.collaborationBusinessIds"
			}
			return feedbackFieldError(field, "请选择当前空间内的有效业务线")
		}
	}

	return nil
}

func CreateFeedback(ctx context.Context, service *svc.ServiceContext, key, fingerprint string, request FeedbackCreateRequest) (*FeedbackActionResponse, error) {
	spaces, err := feedbackAuthorizedSpaceIDs(ctx, service)
	if err != nil {
		return nil, err
	}
	if uuid.Validate(request.SpaceID) != nil || (request.FeedbackType != "suggestion" && request.FeedbackType != "issue") || strings.TrimSpace(request.Title) == "" || utf8.RuneCountInString(strings.TrimSpace(request.Title)) > 300 || !feedbackDescriptionPresent(request.Description) || len(request.AttachmentIDs) > maxEntityAttachmentCount {
		return nil, ErrFeedbackActionRequest
	}
	if err := validateFeedbackAttributeChoices(request.Attributes, nil); err != nil {
		return nil, err
	}
	if err := validateFeedbackSource(request.FeedbackType, request.FeedbackSource, true); err != nil {
		return nil, err
	}
	authorized := false
	for _, space := range spaces {
		authorized = authorized || space == request.SpaceID
	}
	if !authorized {
		return nil, ErrFeedbackReadDenied
	}
	actor, _ := GetUserIDFromCtx(ctx)
	people := request.Participants
	if len(people) == 0 {
		people = []FeedbackParticipantInput{{RoleCode: "TS", UserID: actor}}
	}
	if err := validateFeedbackParticipants(people); err != nil {
		return nil, err
	}
	l := NewLifecycleAPILogic(ctx, service)
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{Key: key, Fingerprint: fingerprint, Action: "create"},
		func(tx *LifecycleAPILogic, _ *repo.FeedbackTicketRecord) error {
			// Already committed historical creations still replay their original receipt.
			if err := validateNewFeedbackSiteGroup(request.Attributes.Site); err != nil {
				return err
			}
			var count int64
			if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("spaces").Where("id=? AND deleted_at IS NULL AND UPPER(status)='ACTIVE'", request.SpaceID).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return ErrFeedbackReadDenied
			}
			return tx.validateFeedbackAttributes(request.SpaceID, request.BusinessID, request.Attributes)
		},
		func(tx *LifecycleAPILogic, receipt repo.FeedbackMutationReceipt) error {
			_, err := readAuthorizedFeedback(tx.ctx, tx.svcCtx, receipt.FeedbackID)
			return err
		},
		func(tx *LifecycleAPILogic, _ *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			groups, err := resolveFeedbackChatGroups(request.Attributes.Site, tx.svcCtx.Conf().LarkNotify.FeedbackChatGroups)
			if err != nil {
				return feedbackMutationResult{}, err
			}
			attributesInput := request.Attributes
			if err := tx.normalizeFeedbackBusinessModule(request.SpaceID, request.BusinessID, &attributesInput); err != nil {
				return feedbackMutationResult{}, err
			}
			attributes, _ := json.Marshal(attributesInput)
			info, _ := json.Marshal(request.UserInfo)
			row := &repo.FeedbackTicketRecord{ID: uuid.NewString(), SpaceID: request.SpaceID, FeedbackType: request.FeedbackType, Title: strings.TrimSpace(request.Title), Description: request.Description, BusinessID: &request.BusinessID, Attributes: repo.JSONBytes(attributes), UserInfo: repo.JSONBytes(info), CreatedBy: actor, UpdatedBy: actor}
			row.FeedbackSource = request.FeedbackSource
			result := feedbackMutationResult{Ticket: row, CollaborationGroups: groups, Changes: []ActivityFieldChange{{Field: "title", Label: "名称", NewValue: row.Title}}}
			if err := tx.svcCtx.FeedbackRepo.Create(tx.ctx, row); err != nil {
				return result, err
			}
			people, err := feedbackInitialParticipants(tx.ctx, repo.NewFeedbackResourcePoolPeopleReader(tx.svcCtx.DefaultDB), request, actor)
			if err != nil {
				return result, err
			}
			if _, _, err := tx.replaceFeedbackParticipants(row, people); err != nil {
				return result, err
			}
			bindings := make([]repo.FeedbackChatBinding, 0, len(groups))
			for _, group := range groups {
				bindings = append(bindings, repo.FeedbackChatBinding{FeedbackID: row.ID, ChatID: group.ChatID, ChatName: group.Name})
			}
			if err := (repo.FeedbackChatBindingRepository{DB: tx.svcCtx.DefaultDB}).Create(tx.ctx, bindings); err != nil {
				return result, err
			}
			for _, id := range request.AttachmentIDs {
				if uuid.Validate(id) != nil {
					return result, ErrFeedbackActionRequest
				}
				var object struct {
					ObjectKey string
					Extra     repo.JSONBytes
				}
				if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("storage_objects").Select("object_key,extra").Where("id=?", id).Take(&object).Error; err != nil {
					return result, ErrFeedbackActionRequest
				}
				var metadata struct {
					FileName string `json:"fileName"`
				}
				_ = json.Unmarshal(object.Extra, &metadata)
				if metadata.FileName == "" {
					metadata.FileName = path.Base(object.ObjectKey)
				}
				if _, err := tx.bindFeedbackAttachment(row, id, "description", metadata.FileName); err != nil {
					return result, err
				}
			}
			return result, nil
		})
	if err != nil {
		return nil, err
	}
	detail, err := GetFeedbackDetail(ctx, service, receipt.FeedbackID)
	if err != nil {
		return nil, err
	}
	return &FeedbackActionResponse{OperationID: receipt.OperationID, Detail: detail}, nil
}
