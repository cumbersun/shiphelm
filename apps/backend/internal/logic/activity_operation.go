package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"

	"github.com/google/uuid"
)

const activityOperationIDMaxLen = 128

func newActivityOperationID() string {
	return uuid.NewString()
}

func bindActivityOperation(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if activityOperationIDFromContext(ctx) != "" {
		return ctx
	}
	return withActivityOperationID(ctx, newActivityOperationID())
}

func withActivityOperationID(ctx context.Context, operationID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	operationID = normalizeActivityOperationID(operationID)
	if operationID == "" {
		operationID = newActivityOperationID()
	}
	return context.WithValue(ctx, ctxkey.ActivityOperationIDKey, operationID)
}

func activityOperationIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(ctxkey.ActivityOperationIDKey).(string)
	return normalizeActivityOperationID(id)
}

func activityOperationID(ctx context.Context) string {
	if id := activityOperationIDFromContext(ctx); id != "" {
		return id
	}
	return newActivityOperationID()
}

func normalizeActivityOperationID(operationID string) string {
	operationID = strings.TrimSpace(operationID)
	if operationID == "" || len(operationID) > activityOperationIDMaxLen {
		return ""
	}
	return operationID
}

// activityDedupeKey builds ${operationId}:${objectType}:${objectId}:${eventType}[:${discriminator}].
func activityDedupeKey(operationID, objectType, objectID, eventType, discriminator string) string {
	parts := []string{
		strings.TrimSpace(operationID),
		strings.TrimSpace(objectType),
		strings.TrimSpace(objectID),
		strings.TrimSpace(eventType),
	}
	if discriminator = strings.TrimSpace(discriminator); discriminator != "" {
		parts = append(parts, discriminator)
	}
	return strings.Join(parts, ":")
}
