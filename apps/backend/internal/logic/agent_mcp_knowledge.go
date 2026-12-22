package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type agentMaterialSource struct {
	URL            string                     `json:"url,omitempty"`
	Title          string                     `json:"title,omitempty"`
	Slug           string                     `json:"slug,omitempty"`
	ArtifactID     string                     `json:"artifact_id,omitempty"`
	Target         *types.AgentArtifactTarget `json:"target,omitempty"`
	DocumentID     string                     `json:"document_id,omitempty"`
	ChecksumSHA256 string                     `json:"checksum_sha256,omitempty"`
	RetryAttempt   int                        `json:"retry_attempt,omitempty"`
}
type agentMaterialArguments struct {
	WikiID string                `json:"wiki_id"`
	Items  []agentMaterialSource `json:"items"`
}
type preparedAgentMaterial struct {
	source     agentMaterialSource
	hash       string
	body       []byte
	name, mime string
}

func canonicalAgentMaterialURL(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u.User != nil || u.Host == "" || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") {
		return "", ErrAgentValidation
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	return u.String(), nil
}
func agentMaterialOutcome(resp *nexus.UploadMaterialsResponse, wiki string) agentExternalOutcome {
	out := agentExternalOutcome{State: "unknown", Result: map[string]any{"wiki_id": wiki, "receipt_as_of": time.Now().UTC().Format(time.RFC3339Nano), "status_refresh_supported": false}}
	if resp == nil || len(resp.Items) != 1 || resp.Items[0].Index != 0 || resp.WikiID != "" && resp.WikiID != wiki {
		return out
	}
	item := resp.Items[0]
	switch strings.ToLower(item.Status) {
	case "succeeded", "completed", "ready":
		out.State = "succeeded"
	case "accepted", "pending", "queued", "processing", "running":
		out.State = "processing"
	case "failed", "rejected":
		out.State = "failed"
	}
	out.Result["upstream_status"] = item.Status
	receipt := map[string]any{}
	for _, k := range []string{"materialId", "jobId", "status", "parseStatus", "indexStatus"} {
		if v, ok := item.Result[k]; ok {
			if s, yes := v.(string); yes && len(s) <= 256 {
				receipt[k] = s
			}
		}
	}
	out.Result["receipt"] = receipt
	return out
}
func (l *AgentMCPLogic) prepareAgentMaterial(s agentMaterialSource, preview ...bool) (preparedAgentMaterial, error) {
	p := preparedAgentMaterial{source: s}
	sources := 0
	if s.URL != "" {
		sources++
	}
	if s.ArtifactID != "" {
		sources++
	}
	if s.DocumentID != "" {
		sources++
	}
	if s.Slug != "" {
		return p, fmt.Errorf("%w: scoped material imports do not support slug paths; omit slug", ErrAgentValidation)
	}
	if sources != 1 || s.RetryAttempt < 0 || utf8.RuneCountInString(s.Title) > 500 {
		return p, ErrAgentValidation
	}
	if s.URL != "" {
		if s.Target != nil || s.ChecksumSHA256 != "" {
			return p, ErrAgentValidation
		}
		u, e := canonicalAgentMaterialURL(s.URL)
		if e != nil {
			return p, e
		}
		p.source.URL = u
		h := sha256.Sum256([]byte("url:" + u))
		p.hash = hex.EncodeToString(h[:])
		return p, nil
	}
	var key string
	var size int64
	if s.ArtifactID != "" {
		if s.Target != nil {
			return p, ErrAgentValidation
		}
		id, e := l.resolveAgentArtifactRef(s.ArtifactID)
		if e != nil {
			return p, e
		}
		if l.svcCtx.TaskArtifactRepo == nil {
			return p, ErrAgentArtifactNotFound
		}
		r, e := l.svcCtx.TaskArtifactRepo.Find(l.ctx, id)
		if e != nil {
			return p, e
		}
		if e = l.ensureAgentArtifactReadable(r); e != nil {
			return p, e
		}
		if r.ArtifactKind == "LINK" || r.ObjectKey == "" {
			return p, ErrAgentValidation
		}
		key, size, p.name, p.mime = r.ObjectKey, r.SizeBytes, r.FileName, r.MimeType
	} else {
		if s.Target == nil {
			return p, ErrAgentValidation
		}
		if _, e := l.GetNativeAgentDocument(*s.Target, s.DocumentID, "metadata"); e != nil {
			return p, e
		}
		if s.Target.Type == "bug" {
			r, e := resolveBugDocumentStore(nil, l.svcCtx).Find(l.ctx, s.DocumentID)
			if e != nil {
				return p, e
			}
			key, size, p.name, p.mime = r.ObjectKey, r.SizeBytes, r.FileName, r.MimeType
		} else {
			r, e := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, s.DocumentID)
			if e != nil {
				return p, e
			}
			key, size, p.mime = r.ObjectKey, r.SizeBytes.Int64, r.ContentType.String
			var extra map[string]any
			_ = json.Unmarshal([]byte(r.Extra), &extra)
			p.name, _ = extra["fileName"].(string)
		}
	}
	if l.svcCtx.StorageClient == nil || key == "" {
		return p, ErrAgentArtifactStorageUnavailable
	}
	if size < 0 || size > maxArtifactBytes {
		return p, ErrAgentResponseTooLarge
	}
	body, e := l.svcCtx.StorageClient.Get(l.ctx, key)
	if e != nil {
		return p, ErrAgentArtifactStorageUnavailable
	}
	if len(body) > maxArtifactBytes {
		return p, ErrAgentResponseTooLarge
	}
	if len(body) == 0 {
		return p, fmt.Errorf("%w: material source file must not be empty", ErrAgentValidation)
	}
	h := sha256.Sum256(body)
	checksum := hex.EncodeToString(h[:])
	if !strings.EqualFold(checksum, s.ChecksumSHA256) && !(len(preview) > 0 && preview[0] && s.ChecksumSHA256 == "") {
		return p, fmt.Errorf("%w: file checksum required and must match confirmed source", ErrObjectVersionConflict)
	}
	p.source.ChecksumSHA256 = checksum
	p.body = body
	p.hash = "file:" + checksum
	p.name = filepath.Base(p.name)
	if p.name == "" || p.name == "." {
		p.name = "material"
	}
	return p, nil
}
func (l *AgentMCPLogic) SaveAgentKnowledgeMaterials(wiki string, req *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if e := validateAgentWriteRequest(req, "codrive.knowledge.material.save"); e != nil {
		return nil, e
	}
	var a agentMaterialArguments
	if e := decodeAgentArguments(req.Arguments, &a); e != nil {
		return nil, e
	}
	if wiki == "" || a.WikiID != wiki || len(a.Items) < 1 || len(a.Items) > 10 {
		return nil, ErrAgentValidation
	}
	if l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	native := NewNexusKnowledgeAPILogic(l.ctx, l.svcCtx)
	if e := native.requireWikiReadAccess(wiki); e != nil {
		return nil, e
	}
	prepared := make([]preparedAgentMaterial, 0, len(a.Items))
	var totalBytes int
	for _, item := range a.Items {
		p, e := l.prepareAgentMaterial(item)
		if e != nil {
			return nil, e
		}
		totalBytes += len(p.body)
		if totalBytes > maxArtifactBytes {
			return nil, ErrAgentResponseTooLarge
		}
		prepared = append(prepared, p)
	}
	meta := AgentAuditMeta{ActionID: req.MCPContext.ActionID, Tool: "codrive.knowledge.material.save", Intent: "knowledge.material.save", ResourceType: "KNOWLEDGE", ResourceID: wiki, ActionType: "AGENT_KNOWLEDGE_MATERIAL_SAVE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	// The root intent makes a batch whose connection is interrupted discoverable by action_id.
	initial := externalAgentResponse(meta, agentExternalRecord{}, agentExternalOutcome{State: "prepared", Result: map[string]any{"wiki_id": wiki}}, false)
	intentMeta := meta
	intentMeta.ActionType = "AGENT_EXTERNAL_WRITE_INTENT"
	intentMeta.Intent += ".batch.pending"
	if e := l.insertAgentActionAudit(intentMeta, initial); e != nil {
		return nil, e
	}
	items := []map[string]any{}
	submissions, replayed := 0, 0
	uniqueSources := map[string]bool{}
	counts := map[string]int{"succeeded": 0, "failed": 0, "processing": 0, "unknown": 0}
	for i, p := range prepared {
		uniqueSources[p.hash] = true
		submitted := false
		sub := meta
		sub.ActionID = fmt.Sprintf("act_%s_%s", strings.Split(meta.ActionID, "_")[1], uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s:%d", meta.ActionID, i))))
		sub.IdempotencyKey = p.hash
		result, e := l.agentExternalOperation(sub, "wiki-source", wiki, p.hash, p.hash, p.source.RetryAttempt, func(op string) (agentExternalOutcome, error) {
			var resp *nexus.UploadMaterialsResponse
			var e error
			submitted = true
			job := nexus.CreateMaterialImportJobRequest{
				Title: p.source.Title, SourceType: "url", SourceURL: p.source.URL,
				IdempotencyKey: fmt.Sprintf("agent-material-%s-%d", op, p.source.RetryAttempt+1),
				Tags:           []string{"aicp", "agent-material"},
				Provenance:     map[string]any{"source": "aicp-agent-mcp", "operationId": op, "sourceHash": p.hash},
				Confirmation:   map[string]any{"confirmed": true, "source": "aicp-agent-mcp"}, ScanStatus: "clean", CorrelationID: op,
			}
			if p.source.URL != "" {
				resp, e = l.svcCtx.NexusClient.ImportWikiMaterial(l.ctx, wiki, job)
			} else {
				resp, e = l.svcCtx.NexusClient.ImportWikiMaterialFile(l.ctx, wiki, job, p.name, p.mime, p.body)
			}
			if rejected, ok := agentMaterialRejection(e, wiki); ok {
				return rejected, nil
			}
			return agentMaterialOutcome(resp, wiki), e
		}, nil)
		row := map[string]any{"index": i, "source_hash": p.hash, "state": "unknown"}
		if e == nil {
			for k, v := range result.Result.(map[string]any) {
				row[k] = v
			}
			row["state"] = row["operation_state"]
		} else {
			row["action_id"] = sub.ActionID
			row["reconciliation_required"] = true
		}
		if submitted {
			submissions++
		}
		if row["idempotent_replay"] == true {
			replayed++
		}
		state, _ := row["state"].(string)
		counts[state]++
		items = append(items, row)
	}
	result := map[string]any{"wiki_id": wiki, "total": len(items), "unique_source_count": len(uniqueSources), "submission_count": submissions, "replayed_count": replayed, "items": items, "succeeded": counts["succeeded"], "failed": counts["failed"], "processing": counts["processing"], "unknown": counts["unknown"], "append_only": true, "all_ready": counts["succeeded"] == len(items), "retry_policy": "only_failed_items_with_matching_retry_attempt; never_retry_unknown_or_processing"}
	response := &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: []types.AgentChangeRecord{}}
	if e := l.insertAgentActionAudit(meta, response); e != nil {
		return nil, e
	}
	return response, nil
}

func (l *AgentMCPLogic) PreviewAgentKnowledgeMaterials(a *agentMaterialArguments) (map[string]any, error) {
	if a == nil || a.WikiID == "" || len(a.Items) < 1 || len(a.Items) > 10 {
		return nil, ErrAgentValidation
	}
	if e := NewNexusKnowledgeAPILogic(l.ctx, l.svcCtx).requireWikiReadAccess(a.WikiID); e != nil {
		return nil, e
	}
	items := []agentMaterialSource{}
	total := 0
	for _, s := range a.Items {
		p, e := l.prepareAgentMaterial(s, true)
		if e != nil {
			return nil, e
		}
		total += len(p.body)
		if total > maxArtifactBytes {
			return nil, ErrAgentResponseTooLarge
		}
		items = append(items, p.source)
	}
	return map[string]any{"wiki_id": a.WikiID, "items": items}, nil
}

// Export a request alias for the HTTP decoder without widening source capabilities.
type AgentMaterialPreviewRequest = agentMaterialArguments

// These statuses explicitly reject the request; never persist their raw body.
// A conflict may refer to an existing job, and transport/5xx remain unknown.
func agentMaterialRejection(err error, wiki string) (agentExternalOutcome, bool) {
	var upstream *nexus.Error
	if !errors.As(err, &upstream) {
		return agentExternalOutcome{}, false
	}
	code := ""
	switch upstream.StatusCode {
	case 400, 413, 415, 422:
		code = "VALIDATION_FAILED"
	case 401, 403, 404, 405:
		code = "BACKEND_UNAVAILABLE"
	default:
		return agentExternalOutcome{}, false
	}
	return agentExternalOutcome{State: "failed", Result: map[string]any{"wiki_id": wiki, "code": code, "upstream_http_status": upstream.StatusCode, "receipt_as_of": time.Now().UTC().Format(time.RFC3339Nano), "status_refresh_supported": false}}, true
}
