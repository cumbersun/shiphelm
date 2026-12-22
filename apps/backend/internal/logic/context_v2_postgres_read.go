package logic

import (
	"context"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

type contextV2PostgresEvidenceReader struct{ logic *ContextV2Logic }

func (reader *contextV2PostgresEvidenceReader) Read(ctx context.Context, locator contextV2EvidenceLocator, lineRange types.ContextV2LineRange) (string, error) {
	l := reader.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", ErrContextSourceUnavailable
	}
	if locator.RendererVersion != contextV2PostgresRendererVersion ||
		locator.PublicObjectType == "" || locator.PublicObjectID == "" ||
		locator.PublicObjectType != locator.SourceType || locator.PublicObjectID != locator.SourceID {
		return "", ErrContextV2EvidenceInvalid
	}
	if _, supported := contextV2PostgresObjectTypes[locator.PublicObjectType]; !supported {
		return "", ErrContextV2EvidenceInvalid
	}
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil {
		return "", err
	}
	request := &normalizedContextV2SearchRequest{
		Scope:       types.ContextV2Ref{ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID},
		ObjectTypes: []string{locator.PublicObjectType},
		Limit:       1,
	}
	requirementIDs, requirementSet, err := l.contextV2ScopeRequirements(ctx, request.Scope)
	if err != nil {
		if errors.Is(err, ErrContextObjectNotFoundOrForbidden) {
			return "", ErrContextObjectNotFoundOrForbidden
		}
		return "", err
	}
	plan := &contextV2SearchPlan{
		Request: request, UserID: userID, RequirementIDs: requirementIDs, RequirementSet: requirementSet,
	}
	rows, err := l.contextV2FindPostgresRows(ctx, plan, locator.PublicObjectType, "", locator.SourceID, 1)
	if err != nil {
		return "", err
	}
	if len(rows) != 1 {
		return "", ErrContextObjectNotFoundOrForbidden
	}
	row := rows[0]
	if row.ObjectType != locator.PublicObjectType || row.ObjectID != locator.PublicObjectID ||
		(locator.RequirementID != "" && row.RequirementID != locator.RequirementID) {
		return "", ErrContextStaleEvidence
	}
	content, ok := row.render()
	if !ok || strings.TrimSpace(content) == "" {
		return "", ErrContextContentUnsupported
	}
	if row.revision() != locator.Revision || contextV2SHA256(content) != locator.ContentHash {
		return "", ErrContextStaleEvidence
	}
	return contextV2SliceLines(content, lineRange)
}
