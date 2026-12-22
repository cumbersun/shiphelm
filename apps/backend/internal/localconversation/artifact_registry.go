package localconversation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"gorm.io/gorm"
)

var ErrArtifactEvidence = errors.New("invalid artifact evidence")
var ErrArtifactNotFound = errors.New("local artifact not found")

type ArtifactAssociation struct {
	ID                      string          `json:"id"`
	UserID                  string          `json:"-"`
	WorkItemID              string          `json:"work_item_id"`
	RequirementID           string          `json:"requirement_id"`
	GatewayID               string          `json:"gateway_id"`
	FilePath                string          `json:"file_path"`
	PathHash                string          `json:"-"`
	Sources                 json.RawMessage `json:"sources"`
	Status                  string          `json:"status"`
	LastPublishedArtifactID *string         `json:"last_published_artifact_id"`
	PublishedAt             *time.Time      `json:"published_at"`
	CreatedAt               time.Time       `json:"created_at"`
	UpdatedAt               time.Time       `json:"updated_at"`
}

func (ArtifactAssociation) TableName() string { return "local_conversation_artifacts" }

type ArtifactEvidence struct {
	RunID    string `json:"run_id"`
	Source   string `json:"source"`
	RawPath  string `json:"raw_path"`
	Root     string `json:"root"`
	EventSeq int64  `json:"event_seq"`
}
type ArtifactSource struct {
	RunID      string    `json:"run_id"`
	Source     string    `json:"source"`
	MessageID  *string   `json:"message_id,omitempty"`
	EventSeq   int64     `json:"event_seq,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
}
type ArtifactRegistry struct {
	db     *gorm.DB
	events EventStore
}

func NewArtifactRegistry(db *gorm.DB, stores ...EventStore) *ArtifactRegistry {
	r := &ArtifactRegistry{db: db}
	if len(stores) > 0 {
		r.events = stores[0]
	}
	return r
}

func artifactReplyContains(body, href string) bool {
	if _, err := artifactAbsolutePath(href, "/", true); err != nil {
		return false
	}
	found := false
	tree := goldmark.DefaultParser().Parse(text.NewReader([]byte(body)))
	_ = ast.Walk(tree, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if link, ok := node.(*ast.Link); ok && string(link.Destination) == href {
				found = true
			}
		}
		return ast.WalkContinue, nil
	})
	return found
}

var artifactLineSuffix = regexp.MustCompile(`(?:#L[0-9]+(?:C[0-9]+)?(?:-L?[0-9]+)?|:[0-9]+(?::[0-9]+)?)$`)
var artifactScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

func artifactAbsolutePath(raw, root string, link bool) (string, error) {
	value := raw
	if link {
		if strings.HasPrefix(strings.ToLower(value), "file:") {
			u, err := url.Parse(value)
			if err != nil || (u.Host != "" && u.Host != "localhost") {
				return "", ErrArtifactEvidence
			}
			value = u.EscapedPath() + "#" + u.Fragment
			if u.Fragment == "" {
				value = u.EscapedPath()
			}
		} else if artifactScheme.MatchString(value) || strings.HasPrefix(value, "//") || strings.HasPrefix(value, "#") {
			return "", ErrArtifactEvidence
		}
		value = artifactLineSuffix.ReplaceAllString(value, "")
		var err error
		value, err = url.PathUnescape(value)
		if err != nil {
			return "", ErrArtifactEvidence
		}
	}
	if value == "" || len(value) > 4096 || strings.ContainsAny(value, "\\\x00\r\n\t") {
		return "", ErrArtifactEvidence
	}
	if !path.IsAbs(value) {
		if !path.IsAbs(root) {
			return "", ErrArtifactEvidence
		}
		value = path.Join(root, value)
	}
	value = path.Clean(value)
	if value == "/" {
		return "", ErrArtifactEvidence
	}
	return value, nil
}

// Absolute cwd is a local observation, never authorization. User/task/device and
// evidence identities are resolved from owned server records, not client IDs.
// SyncProjectedFile is an internal server entry point for an output already
// validated and persisted by the workflow runtime. Never accept this evidence
// type from the public Sync API. File bytes remain on the bound Gateway.
func (r *ArtifactRegistry) SyncProjectedFile(ctx context.Context, userID, workItemID, stepID string, evidence ArtifactEvidence) error {
	if stepID == "" {
		return ErrArtifactEvidence
	}
	evidence.Source = "workflow_output"
	return r.sync(ctx, userID, workItemID, []ArtifactEvidence{evidence}, stepID)
}

func (r *ArtifactRegistry) Sync(ctx context.Context, userID, workItemID string, evidence []ArtifactEvidence) error {
	return r.sync(ctx, userID, workItemID, evidence, "")
}

func (r *ArtifactRegistry) sync(ctx context.Context, userID, workItemID string, evidence []ArtifactEvidence, projectedStep string) error {
	if r == nil || r.db == nil {
		return ErrRepositoryNotConfigured
	}
	if len(evidence) > 100 {
		return ErrArtifactEvidence
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, input := range evidence {
			var run Run
			err := tx.Table("local_conversation_runs r").Select("r.*").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("r.id=? AND c.user_id=? AND c.work_item_id=?", input.RunID, userID, workItemID).Take(&run).Error
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrArtifactNotFound
				}
				return err
			}
			if (!run.Status.Terminal() && projectedStep == "") || run.GatewayID == nil {
				return ErrArtifactEvidence
			}
			var conv Conversation
			if err := tx.Where("id=? AND user_id=?", run.ConversationID, userID).Take(&conv).Error; err != nil {
				return err
			}
			if conv.RequirementID == nil {
				return ErrArtifactEvidence
			}
			switch input.Source {
			case "workflow_output":
				if projectedStep == "" || conv.WorkflowStepID == nil || *conv.WorkflowStepID != projectedStep {
					return ErrArtifactEvidence
				}
			case "reply_link":
				if run.Status != RunCompleted {
					return ErrArtifactEvidence
				}
				body := ""
				if run.FinalText != nil {
					body = *run.FinalText
				}
				if run.AssistantMessageID != nil {
					var message Message
					if err := tx.Where("id=? AND run_id=? AND role='assistant'", *run.AssistantMessageID, run.ID).Take(&message).Error; err != nil {
						return err
					}
					body = message.Content
				}
				if !artifactReplyContains(body, input.RawPath) {
					return ErrArtifactEvidence
				}
			case "file_change":
				var event StoredEvent
				if r.events != nil {
					if input.EventSeq <= 0 || input.EventSeq > run.PersistedThroughSeq {
						return ErrArtifactEvidence
					}
					rows, err := readCommittedEvents(ctx, tx, r.events, Run{ID: run.ID, PersistedThroughSeq: input.EventSeq}, input.EventSeq-1, 1)
					if err != nil {
						return err
					}
					if len(rows) != 1 || rows[0].Seq != input.EventSeq {
						return ErrArtifactEvidence
					}
					event = rows[0]
				} else if err := tx.Where("run_id=? AND seq=?", run.ID, input.EventSeq).Take(&event).Error; err != nil {
					return ErrArtifactEvidence
				}
				var data struct {
					ToolName  string `json:"tool_name"`
					Output    string `json:"output"`
					IsError   bool   `json:"is_error"`
					Truncated bool   `json:"truncated"`
				}
				if json.Unmarshal(event.Data, &data) != nil || event.EventName != "tool_result.completed" || (data.ToolName != "fileChange" && data.ToolName != "patch_apply") || data.IsError || data.Truncated {
					return ErrArtifactEvidence
				}
				var changes []struct {
					Path string          `json:"path"`
					Kind json.RawMessage `json:"kind"`
				}
				if json.Unmarshal([]byte(data.Output), &changes) != nil {
					return ErrArtifactEvidence
				}
				found := false
				for _, change := range changes {
					kind := ""
					_ = json.Unmarshal(change.Kind, &kind)
					if kind == "" {
						var nested struct {
							Type string `json:"type"`
						}
						_ = json.Unmarshal(change.Kind, &nested)
						kind = nested.Type
					}
					if change.Path == input.RawPath && kind != "delete" {
						found = true
					}
				}
				if !found {
					return ErrArtifactEvidence
				}
			default:
				return ErrArtifactEvidence
			}
			filePath, err := artifactAbsolutePath(input.RawPath, input.Root, input.Source == "reply_link")
			if err != nil {
				return err
			}
			observed := run.CreatedAt
			if run.FinishedAt != nil {
				observed = *run.FinishedAt
			}
			source, _ := json.Marshal(map[string]ArtifactSource{run.ConversationID: {RunID: run.ID, Source: input.Source, MessageID: run.AssistantMessageID, EventSeq: input.EventSeq, ObservedAt: observed}})
			hash := sha256.Sum256([]byte(filePath))
			// Unique file identity merges conversations and retains publication
			// facts. An old backfill must not replace a newer conversation source.
			if err := tx.Exec(`INSERT INTO local_conversation_artifacts
                (id,user_id,work_item_id,requirement_id,gateway_id,file_path,path_hash,sources,created_at,updated_at)
                VALUES (?,?,?,?,?,?,?,?::jsonb,?,?)
                ON CONFLICT (user_id,work_item_id,gateway_id,path_hash) DO UPDATE SET
                sources = CASE WHEN COALESCE((local_conversation_artifacts.sources -> ? ->> 'observed_at')::timestamptz,'-infinity') <= ?
                    THEN local_conversation_artifacts.sources || EXCLUDED.sources ELSE local_conversation_artifacts.sources END,
                updated_at = GREATEST(local_conversation_artifacts.updated_at,EXCLUDED.updated_at)
                WHERE local_conversation_artifacts.file_path=EXCLUDED.file_path`, uuid.NewString(), userID, workItemID, *conv.RequirementID, *run.GatewayID, filePath, hex.EncodeToString(hash[:]), string(source), observed, observed, run.ConversationID, observed).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *ArtifactRegistry) List(ctx context.Context, userID, workItemID, conversationID, status, directory string, offset, limit int) ([]ArtifactAssociation, error) {
	if r == nil || r.db == nil {
		return nil, ErrRepositoryNotConfigured
	}
	if status != "" && status != "published" && status != "unpublished" {
		return nil, ErrArtifactEvidence
	}
	if limit < 1 || limit > 100 {
		limit = 100
	}
	query := r.db.WithContext(ctx).Where("user_id=? AND work_item_id=? AND deleted_at IS NULL", userID, workItemID)
	if conversationID != "" {
		query = query.Where("jsonb_exists(sources, ?)", conversationID)
	}
	if status != "" {
		query = query.Where("status=?", status)
	}
	if directory != "" {
		if !path.IsAbs(directory) {
			return nil, ErrArtifactEvidence
		}
		prefix := strings.TrimSuffix(path.Clean(directory), "/") + "/"
		query = query.Where("left(file_path,length(?))=?", prefix, prefix)
	}
	rows := []ArtifactAssociation{}
	err := query.Order("updated_at DESC,id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *ArtifactRegistry) Runs(ctx context.Context, userID, workItemID string, offset, limit int) ([]Run, error) {
	if r == nil || r.db == nil {
		return nil, ErrRepositoryNotConfigured
	}
	if limit < 1 || limit > 100 {
		limit = 100
	}
	rows := []Run{}
	err := r.db.WithContext(ctx).Table("local_conversation_runs r").Select("r.*").Joins("JOIN local_conversations c ON c.id=r.conversation_id").Where("c.user_id=? AND c.work_item_id=? AND r.status IN ?", userID, workItemID, []string{"completed", "failed", "stopped", "interrupted", "cancelled", "canceled"}).Order("r.created_at DESC,r.id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *ArtifactRegistry) GetForPublish(ctx context.Context, userID, workItemID, requirementID, id string) (ArtifactAssociation, error) {
	if r == nil || r.db == nil {
		return ArtifactAssociation{}, ErrRepositoryNotConfigured
	}
	var row ArtifactAssociation
	err := r.db.WithContext(ctx).Where("id=? AND user_id=? AND work_item_id=? AND requirement_id=? AND deleted_at IS NULL", id, userID, workItemID, requirementID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, ErrArtifactNotFound
	}
	return row, err
}
