package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/google/uuid"
)

type AgentArtifactMutation struct {
	ArtifactID     string
	DraftObjectID  string
	Title          *string
	ArtifactType   *string
	Format         string
	MimeType       string
	FileName       string
	SizeBytes      int64
	Checksum       string
	ActorID        string
	WebhookContext ArtifactWebhookContext
}

// These operations are called only with the outer Agent business/audit transaction.
// They deliberately do not nest go-zero transactions or dispatch before commit.
type AgentArtifactMutationRepository interface {
	MutateAgentArtifact(context.Context, AgentArtifactMutation) (ArtifactRecord, error)
	CreateAgentArtifactLink(context.Context, CreateLinkArtifactInput) (ArtifactRecord, error)
}

func (r *ModelTaskArtifactRepository) MutateAgentArtifact(ctx context.Context, in AgentArtifactMutation) (ArtifactRecord, error) {
	artifacts := model.NewTaskArtifactsModel(r.conn)
	current, err := artifacts.FindOne(ctx, in.ArtifactID)
	if err != nil {
		return ArtifactRecord{}, err
	}
	if in.Title != nil {
		current.Title = sql.NullString{String: *in.Title, Valid: true}
	}
	if in.ArtifactType != nil {
		current.ArtifactType = *in.ArtifactType
	}
	if in.DraftObjectID != "" {
		objects := model.NewStorageObjectsModel(r.conn)
		object, err := objects.FindOne(ctx, in.DraftObjectID)
		if err != nil {
			return ArtifactRecord{}, err
		}
		if object.DeletedAt.Valid || !strings.EqualFold(object.Status, "DRAFT") {
			return ArtifactRecord{}, ErrArtifactDraftObjectNotFound
		}
		if err := objects.UpdateStatus(ctx, in.DraftObjectID, "ACTIVE"); err != nil {
			return ArtifactRecord{}, err
		}
		current.StorageObjectId = in.DraftObjectID
		current.Format = in.Format
		current.MimeType = in.MimeType
		current.FileName = sql.NullString{String: in.FileName, Valid: in.FileName != ""}
		current.SizeBytes = sql.NullInt64{Int64: in.SizeBytes, Valid: true}
		current.ChecksumSha256 = sql.NullString{String: in.Checksum, Valid: true}
		current.ArtifactKind = "FILE"
	}
	current.UpdatedBy = sql.NullString{String: in.ActorID, Valid: in.ActorID != ""}
	if err := artifacts.UpdateContent(ctx, current); err != nil {
		return ArtifactRecord{}, err
	}
	out, err := r.Find(ctx, in.ArtifactID)
	if err != nil {
		return ArtifactRecord{}, err
	}
	// Native links are metadata only: no background consumer may fetch their source URL.
	if !strings.EqualFold(out.ArtifactKind, "LINK") {
		if err := insertArtifactWebhookEvent(ctx, r.conn, out, in.WebhookContext, "artifact.updated"); err != nil {
			return ArtifactRecord{}, err
		}
	}
	return out, nil
}
func (r *ModelTaskArtifactRepository) CreateAgentArtifactLink(ctx context.Context, in CreateLinkArtifactInput) (ArtifactRecord, error) {
	if r == nil || r.conn == nil {
		return ArtifactRecord{}, fmt.Errorf("artifact repository unavailable")
	}
	row := &model.TaskArtifact{Id: uuid.NewString(), TaskId: sql.NullString{String: in.TaskID, Valid: in.TaskID != ""}, RequirementId: in.RequirementID, RequirementNodeId: in.RequirementNodeID, Format: "link", MimeType: "text/uri-list", Title: sql.NullString{String: in.Title, Valid: true}, Status: "ACTIVE", CreatedBy: sql.NullString{String: in.CreatedBy, Valid: in.CreatedBy != ""}, UpdatedBy: sql.NullString{String: in.CreatedBy, Valid: in.CreatedBy != ""}, Extra: "{}", WorkItemId: sql.NullString{String: in.WorkItemID, Valid: in.WorkItemID != ""}, ArtifactType: firstNonEmptyArtifactType(in.ArtifactType), ArtifactKind: "LINK", SourceUrl: sql.NullString{String: in.SourceURL, Valid: true}}
	if err := model.NewTaskArtifactsModel(r.conn).Insert(ctx, row); err != nil {
		return ArtifactRecord{}, err
	}
	return r.Find(ctx, row.Id)
}

type agentMissionArtifactOwnerKey struct{}

// WithAgentMissionArtifactOwner delegates MIS artifact events to the scoped
// request-events producer. The legacy outbox has no Mission ownership adapter.
func WithAgentMissionArtifactOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, agentMissionArtifactOwnerKey{}, strings.TrimSpace(owner))
}
func agentMissionArtifactUsesRequestEvents(ctx context.Context) bool {
	owner, _ := ctx.Value(agentMissionArtifactOwnerKey{}).(string)
	return owner != ""
}
