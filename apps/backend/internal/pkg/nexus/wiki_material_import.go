package nexus

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// Wiki imports have their own explicit scope. In particular a Wiki ID must
// never fall back to, or be interpreted as, a configured Workspace ID.
func normalizeWikiMaterialImport(wiki string, req *CreateMaterialImportJobRequest) error {
	wiki = strings.TrimSpace(wiki)
	if wiki == "" || req == nil || req.WorkspaceID != "" || req.SpaceID != "" || req.WikiID != "" && req.WikiID != wiki || req.ScopeID != "" && req.ScopeID != wiki || req.ScopeType != "" && req.ScopeType != "wiki" {
		return fmt.Errorf("explicit matching Wiki scope required for material import")
	}
	req.WikiID, req.ScopeType, req.ScopeID = wiki, "wiki", wiki
	req.Title = strings.TrimSpace(req.Title)
	req.SourceType = firstTrimmed(req.SourceType, "url")
	req.Sensitivity = firstTrimmed(req.Sensitivity, "normal")
	req.ScanStatus = firstTrimmed(req.ScanStatus, "clean")
	if len(req.Confirmation) == 0 {
		req.Confirmation = map[string]any{"confirmed": true, "source": "aicp"}
	}
	if req.PermissionBindings == nil {
		req.PermissionBindings = []string{}
	}
	if req.Tags == nil {
		req.Tags = []string{}
	}
	if req.Links == nil {
		req.Links = []MaterialImportLink{}
	}
	if req.Originals == nil {
		req.Originals = []MaterialImportOriginal{}
	}
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	if req.IdempotencyKey == "" || len(req.IdempotencyKey) > 128 {
		return fmt.Errorf("material import idempotency key must be 1..128 bytes")
	}
	return nil
}

func wikiScopeMatches(wiki, returnedWiki, scopeType, scopeID string) bool {
	if returnedWiki != "" && returnedWiki != wiki || scopeType != "" && scopeType != "wiki" || scopeID != "" && scopeID != wiki {
		return false
	}
	return returnedWiki == wiki || scopeType == "wiki" && scopeID == wiki
}

func (c *Client) ImportWikiMaterial(ctx context.Context, wiki string, req CreateMaterialImportJobRequest) (*UploadMaterialsResponse, error) {
	if c == nil || c.http == nil {
		return nil, fmt.Errorf("nexus client not configured")
	}
	if err := normalizeWikiMaterialImport(wiki, &req); err != nil {
		return nil, err
	}
	var response MaterialImportJobResponse
	if err := c.doJSON(ctx, http.MethodPost, c.integrationPath("/material-import-jobs"), req, &response); err != nil {
		return nil, err
	}
	job := response.Job
	if job.ID == "" || !wikiScopeMatches(req.WikiID, job.WikiID, job.ScopeType, job.ScopeID) {
		return nil, fmt.Errorf("material import receipt missing job or matching Wiki scope")
	}
	result := map[string]any{"jobId": job.ID, "materialId": firstTrimmed(response.MaterialID, job.MaterialID), "status": job.Status, "parseStatus": job.ParseStatus, "indexStatus": job.IndexStatus}
	out := &UploadMaterialsResponse{WikiID: req.WikiID, Total: 1, Items: []MaterialUploadResult{{Index: 0, Status: job.Status, Result: result}}}
	if job.Status == "succeeded" {
		out.Succeeded = 1
	}
	if job.Status == "failed" {
		out.Failed = 1
	}
	return out, nil
}

var wikiMaterialBlobRef = regexp.MustCompile(`^(upload:[A-Za-z0-9._:-]+|cas:[0-9a-f]{64})$`)

// The caller supplies the already authorized, checksum-confirmed source bytes.
// Upload and import remain bound to that same Wiki and authenticated actor.
func (c *Client) ImportWikiMaterialFile(ctx context.Context, wiki string, req CreateMaterialImportJobRequest, name, mime string, body []byte) (*UploadMaterialsResponse, error) {
	if c == nil || c.http == nil {
		return nil, fmt.Errorf("nexus client not configured")
	}
	if err := normalizeWikiMaterialImport(wiki, &req); err != nil {
		return nil, err
	}
	if len(body) == 0 || int64(len(body)) > 500*1024*1024 || strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("material file name and 1..500MiB source bytes required")
	}
	if req.SourceURL != "" || req.Content != "" || len(req.Originals) != 0 {
		return nil, fmt.Errorf("file import accepts exactly one confirmed source")
	}
	hash := sha256Hex(body)
	uploadKey := "wiki-file-" + sha256Hex([]byte(req.WikiID+"\x00"+req.IdempotencyKey+"\x00"+hash))
	init, err := c.initMaterialUpload(ctx, MaterialUploadInitRequest{WikiID: req.WikiID, ScopeType: "wiki", ScopeID: req.WikiID, Filename: name, ContentType: mime, Size: int64(len(body)), ContentHash: hash, IdempotencyKey: uploadKey})
	if err != nil {
		return nil, err
	}
	valid := func(s *MaterialUploadSessionResponse) bool {
		return s != nil && s.UploadSessionID != "" && wikiScopeMatches(req.WikiID, s.WikiID, s.ScopeType, s.ScopeID) && s.ContentHash == hash && s.Size == int64(len(body))
	}
	if !valid(init) || init.Status != "pending" && init.Status != "completed" {
		return nil, fmt.Errorf("upload session does not match confirmed file and Wiki")
	}
	complete := init
	if init.Status != "completed" {
		if init.PartSize <= 0 || init.PartSize > 500*1024*1024 {
			return nil, fmt.Errorf("invalid upload part size")
		}
		if err := c.putMaterialUploadParts(ctx, init.UploadSessionID, body, init.PartSize); err != nil {
			return nil, err
		}
		complete, err = c.completeMaterialUpload(ctx, init.UploadSessionID)
		if err != nil {
			return nil, err
		}
	}
	if !valid(complete) || complete.UploadSessionID != init.UploadSessionID || complete.Status != "completed" || !wikiMaterialBlobRef.MatchString(complete.BlobRef) {
		return nil, fmt.Errorf("completed upload receipt does not match confirmed source")
	}
	req.SourceType, req.ContentHash = "file", hash
	req.Originals = []MaterialImportOriginal{{Name: name, BlobRef: complete.BlobRef, MimeType: mime, Size: int64(len(body)), ContentHash: hash}}
	return c.ImportWikiMaterial(ctx, wiki, req)
}
