package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (l *ActivityLogic) ListAdminAuditLogs(query *types.AdminAuditLogsQuery) (*types.AdminAuditLogsResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	if !IsAdminFromCtx(l.ctx) {
		return nil, ErrPermAuditLogAdmin
	}
	page, pageSize := normalizeAdminAuditPage(query)
	filter := bson.M{}
	if query != nil {
		if resourceType := strings.TrimSpace(query.ResourceType); resourceType != "" {
			filter["resource_type"] = resourceType
		}
		if resourceID := strings.TrimSpace(query.ResourceID); resourceID != "" {
			filter["resource_id"] = resourceID
		}
		if actionType := strings.TrimSpace(query.ActionType); actionType != "" {
			filter["action_type"] = actionType
		}
	}
	collection := l.svcCtx.MongoDB.Collection(activityAuditLogsCollection)
	total, err := collection.CountDocuments(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "occurred_at", Value: -1}, {Key: "audit_id", Value: -1}}).
		SetSkip(int64((page - 1) * pageSize)).
		SetLimit(int64(pageSize))
	cur, err := collection.Find(l.ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(l.ctx)
	var docs []activityAuditLogDocument
	if err := cur.All(l.ctx, &docs); err != nil {
		return nil, err
	}
	items := make([]types.AdminAuditLogItem, 0, len(docs))
	for _, doc := range docs {
		items = append(items, activityAuditDocumentToAdminItem(doc))
	}
	return &types.AdminAuditLogsResponse{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (l *ActivityLogic) GetAdminAuditLog(auditID string) (*types.AdminAuditLogItem, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	if !IsAdminFromCtx(l.ctx) {
		return nil, ErrPermAuditLogAdmin
	}
	auditID = strings.TrimSpace(auditID)
	if auditID == "" {
		return nil, fmtActivityInvalid("audit id is required")
	}
	var doc activityAuditLogDocument
	err := l.svcCtx.MongoDB.Collection(activityAuditLogsCollection).FindOne(l.ctx, bson.M{"audit_id": auditID}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrActivityNotFound
		}
		return nil, err
	}
	item := activityAuditDocumentToAdminItem(doc)
	return &item, nil
}

func CreateInternalActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CreateInternalActivityEventRequest) error {
	if req == nil {
		return fmtActivityInvalid("request is required")
	}
	command := CreateActivityEventCommand{
		ObjectType:  req.ObjectType,
		ObjectID:    req.ObjectID,
		EventType:   req.EventType,
		ActionType:  req.ActionType,
		Actor:       internalActivityActor(req.ActorType, req.ActorUserID, req.SystemKey),
		Source:      req.Source,
		Summary:     req.Summary,
		Reason:      req.Reason,
		DedupeKey:   req.DedupeKey,
		OperationID: strings.TrimSpace(req.OperationID),
		Detail:      activityDetailFromMap(req.Detail),
	}
	if req.OccurredAt > 0 {
		command.OccurredAt = time.UnixMilli(req.OccurredAt).UTC()
	}
	if command.OperationID == "" {
		command.OperationID = activityOperationIDFromContext(ctx)
	}
	if err := CreateActivityEvent(ctx, svcCtx, command); err != nil && !errors.Is(err, ErrActivityEventHidden) {
		return err
	}
	return CreateActivityAuditLog(ctx, svcCtx, activityAuditCommandFromEvent(command))
}

func CreateInternalAuditLog(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CreateInternalAuditLogRequest) error {
	if req == nil {
		return fmtActivityInvalid("request is required")
	}
	command := CreateActivityAuditLogCommand{
		ResourceType:   req.ResourceType,
		ResourceID:     req.ResourceID,
		ActionType:     req.ActionType,
		Actor:          internalActivityActor(req.ActorType, req.ActorUserID, req.SystemKey),
		Source:         req.Source,
		RequestID:      req.RequestID,
		OperationID:    req.OperationID,
		DedupeKey:      req.DedupeKey,
		BeforeSnapshot: req.BeforeSnapshot,
		AfterSnapshot:  req.AfterSnapshot,
	}
	if req.OccurredAt > 0 {
		command.OccurredAt = time.UnixMilli(req.OccurredAt).UTC()
	}
	return CreateActivityAuditLog(ctx, svcCtx, command)
}

func internalActivityActor(actorType, userID, systemKey string) ActivityEventActorInput {
	switch strings.TrimSpace(actorType) {
	case activityActorUser:
		return ActivityEventActorInput{Type: activityActorUser, UserID: userID}
	default:
		return ActivityEventActorInput{Type: activityActorSystem, SystemKey: systemKey}
	}
}

func activityDetailFromMap(raw map[string]any) *ActivityEventDetailInput {
	if len(raw) == 0 {
		return nil
	}
	payload, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var detail ActivityEventDetailInput
	if err := json.Unmarshal(payload, &detail); err != nil {
		return nil
	}
	return &detail
}

func activityAuditDocumentToAdminItem(doc activityAuditLogDocument) types.AdminAuditLogItem {
	changes := make([]any, 0, len(doc.Changes))
	for _, change := range doc.Changes {
		changes = append(changes, change)
	}
	return types.AdminAuditLogItem{
		AuditID:        doc.AuditID,
		ResourceType:   doc.ResourceType,
		ResourceID:     doc.ResourceID,
		ActionType:     doc.ActionType,
		Actor:          activityActorToResponse(doc.Actor),
		Source:         doc.Source,
		RequestID:      doc.RequestID,
		OperationID:    doc.OperationID,
		DedupeKey:      doc.DedupeKey,
		OccurredAt:     doc.OccurredAt.UnixMilli(),
		CreatedAt:      doc.CreatedAt.UnixMilli(),
		BeforeSnapshot: doc.BeforeSnapshot,
		AfterSnapshot:  doc.AfterSnapshot,
		Changes:        changes,
	}
}

func normalizeAdminAuditPage(query *types.AdminAuditLogsQuery) (int, int) {
	page, pageSize := 1, types.ActivityDefaultPageSize
	if query != nil {
		if query.Page > 0 {
			page = query.Page
		}
		if query.PageSize > 0 {
			pageSize = query.PageSize
		}
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func fmtActivityInvalid(message string) error {
	return errors.Join(ErrActivityInvalidRequest, errors.New(message))
}
