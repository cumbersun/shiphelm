package nexus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

const defaultTimeoutSeconds = 10

type Client struct {
	baseURL     string
	apiKey      string
	apiToken    string
	apiPrefix   string
	workspaceID string
	http        *http.Client
}

func NewClient(cfg Config) *Client {
	timeoutSeconds := cfg.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = defaultTimeoutSeconds
	}
	return &Client{
		baseURL:     strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		apiKey:      strings.TrimSpace(cfg.APIKey),
		apiToken:    strings.TrimSpace(cfg.APIToken),
		apiPrefix:   normalizeAPIPrefix(cfg.APIPrefix),
		workspaceID: strings.TrimSpace(cfg.WorkspaceID),
		http:        &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second},
	}
}

func (c *Client) WorkspaceID() string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.workspaceID)
}

func (c *Client) ListWikis(ctx context.Context, wikiType string) (*ListWikisResponse, error) {
	path := c.apiPath("/wikis")
	query := url.Values{}
	if strings.TrimSpace(wikiType) != "" {
		query.Set("type", strings.TrimSpace(wikiType))
	}
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ListWikisResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListDocuments(ctx context.Context, wikiID string, prefix string, limit int) (*ListDocumentsResponse, error) {
	query := url.Values{}
	if strings.TrimSpace(prefix) != "" {
		query.Set("prefix", strings.Trim(strings.TrimSpace(prefix), "/"))
	}
	if limit > 0 {
		query.Set("limit", fmt.Sprintf("%d", limit))
	}
	path := c.apiPath(fmt.Sprintf("/wikis/%s/documents", pathSegment(wikiID)))
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ListDocumentsResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReadDocument(ctx context.Context, wikiID string, docPath string) (*Document, error) {
	path := c.apiPath(fmt.Sprintf("/wikis/%s/documents/%s", pathSegment(wikiID), documentPath(docPath)))
	var out Document
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	if out.Path == "" {
		out.Path = strings.Trim(strings.TrimSpace(docPath), "/")
	}
	return &out, nil
}

func (c *Client) ReadContextDocument(ctx context.Context, wikiID string) (*ContextDocument, error) {
	path := c.apiPath(fmt.Sprintf("/wikis/%s/context-document", pathSegment(wikiID)))
	var out ContextDocument
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	if out.WikiID == "" {
		out.WikiID = strings.TrimSpace(wikiID)
	}
	return &out, nil
}

func (c *Client) CreateWiki(ctx context.Context, req CreateWikiRequest) (*CreateWikiResponse, error) {
	var out CreateWikiResponse
	if err := c.doJSON(ctx, http.MethodPost, c.apiPath("/wikis"), req, &out); err != nil {
		return nil, err
	}
	if out.ID == "" {
		out.ID = out.WikiID
	}
	return &out, nil
}

func (c *Client) ListProjectWikiBindings(ctx context.Context, wikiID, workspaceID, objectID string) (*ProjectWikiBindingListResponse, error) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil, fmt.Errorf("nexus project wiki binding list: wikiId is required")
	}
	path := c.apiPath(fmt.Sprintf("/wikis/%s/context-bindings", pathSegment(wikiID)))
	query := url.Values{}
	if strings.TrimSpace(workspaceID) != "" {
		query.Set("workspaceId", strings.TrimSpace(workspaceID))
	}
	query.Set("objectType", "Project")
	if strings.TrimSpace(objectID) != "" {
		query.Set("objectId", strings.TrimSpace(objectID))
	}
	query.Set("relation", "primary")
	query.Set("status", "active")
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ProjectWikiBindingListResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteWiki(ctx context.Context, wikiID string) error {
	if c == nil || c.http == nil {
		return fmt.Errorf("nexus client not configured")
	}
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil
	}
	req, err := c.newRequest(ctx, http.MethodDelete, c.apiPath(fmt.Sprintf("/wikis/%s", pathSegment(wikiID))), nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("nexus request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return httpError(resp)
	}
	return nil
}

func (c *Client) DisableProjectWikiBinding(ctx context.Context, wikiID, bindingID string, req DisableProjectWikiBindingRequest) (*DisableProjectWikiBindingResponse, error) {
	wikiID = strings.TrimSpace(wikiID)
	bindingID = strings.TrimSpace(bindingID)
	if wikiID == "" {
		return nil, fmt.Errorf("nexus project wiki binding disable: wikiId is required")
	}
	if bindingID == "" {
		return nil, fmt.Errorf("nexus project wiki binding disable: bindingId is required")
	}
	if strings.TrimSpace(req.WorkspaceID) == "" || strings.TrimSpace(req.ExpectedBindingRevision) == "" || strings.TrimSpace(req.Reason) == "" {
		return nil, fmt.Errorf("nexus project wiki binding disable: workspaceId, expectedBindingRevision and reason are required")
	}
	var out DisableProjectWikiBindingResponse
	path := c.apiPath(fmt.Sprintf("/wikis/%s/context-bindings/%s", pathSegment(wikiID), pathSegment(bindingID)))
	if err := c.doJSON(ctx, http.MethodDelete, path, req, &out); err != nil {
		return nil, err
	}
	if out.Binding.Status != "disabled" {
		return nil, fmt.Errorf("nexus project wiki binding disable not confirmed: bindingId=%s status=%s", bindingID, out.Binding.Status)
	}
	return &out, nil
}

func (c *Client) UploadMaterials(ctx context.Context, wikiID string, req UploadMaterialsRequest) (*UploadMaterialsResponse, error) {
	path := c.apiPath(fmt.Sprintf("/wikis/%s/materials", pathSegment(wikiID)))
	var out UploadMaterialsResponse
	if err := c.doJSON(ctx, http.MethodPost, path, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UploadMaterialFiles(ctx context.Context, wikiID string, files []FilePart, itemsJSON string) (*UploadMaterialsResponse, error) {
	if c == nil || c.http == nil {
		return nil, fmt.Errorf("nexus client not configured")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, file := range files {
		name := strings.TrimSpace(file.FileName)
		if name == "" {
			name = "file"
		}
		part, err := writer.CreateFormFile("files", name)
		if err != nil {
			return nil, fmt.Errorf("nexus create multipart file: %w", err)
		}
		if _, err := io.Copy(part, file.Reader); err != nil {
			return nil, fmt.Errorf("nexus copy multipart file: %w", err)
		}
	}
	if strings.TrimSpace(itemsJSON) != "" {
		if err := writer.WriteField("items", itemsJSON); err != nil {
			return nil, fmt.Errorf("nexus write multipart items: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("nexus close multipart: %w", err)
	}
	path := c.apiPath(fmt.Sprintf("/wikis/%s/materials", pathSegment(wikiID)))
	httpReq, err := c.newRequest(ctx, http.MethodPost, path, &body)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	var out UploadMaterialsResponse
	if err := c.do(httpReq, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ImportMaterial(ctx context.Context, jobReq CreateMaterialImportJobRequest) (*UploadMaterialsResponse, error) {
	if c == nil || c.http == nil {
		return nil, fmt.Errorf("nexus client not configured")
	}
	spaceID := strings.TrimSpace(jobReq.SpaceID)
	providerEndpoint := spaceID != ""
	workspaceID := strings.TrimSpace(jobReq.WorkspaceID)
	if !providerEndpoint && workspaceID == "" {
		workspaceID = c.WorkspaceID()
	}
	if !providerEndpoint && workspaceID == "" {
		return nil, fmt.Errorf("nexus workspace id is required")
	}
	if providerEndpoint {
		jobReq.WorkspaceID = ""
	} else {
		jobReq.WorkspaceID = workspaceID
	}
	jobReq.SpaceID = spaceID
	if strings.TrimSpace(jobReq.SourceType) == "" {
		if strings.TrimSpace(jobReq.SourceURL) != "" {
			jobReq.SourceType = "url"
		} else {
			jobReq.SourceType = "article"
		}
	}
	jobReq.Sensitivity = firstTrimmed(jobReq.Sensitivity, "normal")
	jobReq.ScanStatus = firstTrimmed(jobReq.ScanStatus, "clean")
	if len(jobReq.Confirmation) == 0 {
		jobReq.Confirmation = map[string]any{"source": "aicp", "confirmed": true}
	}
	path := c.integrationPath("/material-import-jobs")
	if providerEndpoint {
		path = c.integrationPath("/providers/Codrive/material-import-jobs")
	}
	var jobResp MaterialImportJobResponse
	if err := c.doJSON(ctx, http.MethodPost, path, jobReq, &jobResp); err != nil {
		return nil, err
	}
	return materialImportJobResponseToUploadMaterialsResponse(jobResp, workspaceID), nil
}

func (c *Client) ImportMaterialFiles(ctx context.Context, jobReq CreateMaterialImportJobRequest, files []FilePart) (*UploadMaterialsResponse, error) {
	if c == nil || c.http == nil {
		return nil, fmt.Errorf("nexus client not configured")
	}
	spaceID := strings.TrimSpace(jobReq.SpaceID)
	providerEndpoint := spaceID != ""
	workspaceID := strings.TrimSpace(jobReq.WorkspaceID)
	if !providerEndpoint && workspaceID == "" {
		workspaceID = c.WorkspaceID()
	}
	if !providerEndpoint && workspaceID == "" {
		return nil, fmt.Errorf("nexus workspace id is required")
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("nexus material files are required")
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if providerEndpoint {
		jobReq.WorkspaceID = ""
	} else {
		jobReq.WorkspaceID = workspaceID
	}
	jobReq.SpaceID = spaceID
	jobReq.SourceType = firstTrimmed(jobReq.SourceType, "file")
	jobReq.Sensitivity = firstTrimmed(jobReq.Sensitivity, "normal")
	jobReq.ScanStatus = firstTrimmed(jobReq.ScanStatus, "clean")
	if len(jobReq.Confirmation) == 0 {
		jobReq.Confirmation = map[string]any{"source": "aicp", "confirmed": true}
	}
	if err := writeImportJobMultipartFields(writer, jobReq); err != nil {
		return nil, err
	}
	for _, file := range files {
		name := strings.TrimSpace(file.FileName)
		if name == "" {
			name = "file"
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files"; filename="%s"`, escapeMultipartQuote(name)))
		if contentType := strings.TrimSpace(file.ContentType); contentType != "" {
			header.Set("Content-Type", contentType)
		} else {
			header.Set("Content-Type", "application/octet-stream")
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			return nil, fmt.Errorf("nexus create multipart file: %w", err)
		}
		if _, err := io.Copy(part, file.Reader); err != nil {
			return nil, fmt.Errorf("nexus copy multipart file: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("nexus close multipart: %w", err)
	}
	path := c.integrationPath("/material-import-jobs")
	if providerEndpoint {
		path = c.integrationPath("/providers/Codrive/material-import-jobs")
	}
	httpReq, err := c.newRequest(ctx, http.MethodPost, path, &body)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	var jobResp MaterialImportJobResponse
	if err := c.do(httpReq, &jobResp); err != nil {
		return nil, err
	}
	return materialImportJobResponseToUploadMaterialsResponse(jobResp, workspaceID), nil
}

func materialImportJobResponseToUploadMaterialsResponse(jobResp MaterialImportJobResponse, workspaceID string) *UploadMaterialsResponse {
	materialID := firstTrimmed(jobResp.MaterialID, jobResp.Job.MaterialID)
	result := map[string]any{
		"jobId":      strings.TrimSpace(jobResp.Job.ID),
		"materialId": materialID,
		"status":     strings.TrimSpace(jobResp.Job.Status),
	}
	if workspaceID != "" {
		result["workspaceId"] = workspaceID
	}
	return &UploadMaterialsResponse{
		WikiID:    firstTrimmed(workspaceID, strings.TrimSpace(jobResp.Job.WorkspaceID)),
		Total:     1,
		Succeeded: 1,
		Failed:    0,
		Items: []MaterialUploadResult{{
			Index:  0,
			Status: firstTrimmed(jobResp.Job.Status, "accepted"),
			Result: result,
		}},
	}
}

func writeImportJobMultipartFields(writer *multipart.Writer, req CreateMaterialImportJobRequest) error {
	fields := map[string]string{
		"workspaceId":    strings.TrimSpace(req.WorkspaceID),
		"spaceId":        strings.TrimSpace(req.SpaceID),
		"title":          strings.TrimSpace(req.Title),
		"sourceType":     strings.TrimSpace(req.SourceType),
		"idempotencyKey": strings.TrimSpace(req.IdempotencyKey),
		"scanStatus":     strings.TrimSpace(req.ScanStatus),
	}
	if strings.TrimSpace(req.Content) != "" {
		fields["content"] = strings.TrimSpace(req.Content)
	}
	if strings.TrimSpace(req.SourceURL) != "" {
		fields["sourceUrl"] = strings.TrimSpace(req.SourceURL)
	}
	if strings.TrimSpace(req.Sensitivity) != "" {
		fields["sensitivity"] = strings.TrimSpace(req.Sensitivity)
	}
	if strings.TrimSpace(req.Visibility) != "" {
		fields["visibility"] = strings.TrimSpace(req.Visibility)
	}
	if strings.TrimSpace(req.ContentHash) != "" {
		fields["contentHash"] = strings.TrimSpace(req.ContentHash)
	}
	if strings.TrimSpace(req.CorrelationID) != "" {
		fields["correlationId"] = strings.TrimSpace(req.CorrelationID)
	}
	for key, value := range fields {
		if value == "" {
			continue
		}
		if err := writer.WriteField(key, value); err != nil {
			return fmt.Errorf("nexus write multipart %s: %w", key, err)
		}
	}
	jsonFields := map[string]any{
		"originals": req.Originals,
		"links":     req.Links,
	}
	for key, value := range jsonFields {
		if isZeroJSONField(value) {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("nexus encode multipart %s: %w", key, err)
		}
		if err := writer.WriteField(key, string(raw)); err != nil {
			return fmt.Errorf("nexus write multipart %s: %w", key, err)
		}
	}
	for _, value := range req.PermissionBindings {
		if err := writeMultipartFieldIfNotEmpty(writer, "permissionBindings[]", value); err != nil {
			return err
		}
	}
	for _, value := range req.Tags {
		if err := writeMultipartFieldIfNotEmpty(writer, "tags[]", value); err != nil {
			return err
		}
	}
	if err := writeMaterialImportContextFields(writer, req.Context); err != nil {
		return err
	}
	for key, value := range req.Provenance {
		if err := writeMultipartFieldIfNotEmpty(writer, "provenance["+key+"]", fmt.Sprint(value)); err != nil {
			return err
		}
	}
	for key, value := range req.Confirmation {
		if err := writeMultipartFieldIfNotEmpty(writer, "confirmation["+key+"]", fmt.Sprint(value)); err != nil {
			return err
		}
	}
	return nil
}

func writeMultipartFieldIfNotEmpty(writer *multipart.Writer, key, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if err := writer.WriteField(key, value); err != nil {
		return fmt.Errorf("nexus write multipart %s: %w", key, err)
	}
	return nil
}

func writeMaterialImportContextFields(writer *multipart.Writer, ctx MaterialImportContext) error {
	fields := map[string]string{
		"intent":  strings.TrimSpace(ctx.Intent),
		"role":    strings.TrimSpace(ctx.Role),
		"slotKey": strings.TrimSpace(ctx.SlotKey),
		"reason":  strings.TrimSpace(ctx.Reason),
	}
	for key, value := range fields {
		if err := writeMultipartFieldIfNotEmpty(writer, "context["+key+"]", value); err != nil {
			return err
		}
	}
	if ctx.ReplaceExisting {
		return writeMultipartFieldIfNotEmpty(writer, "context[replaceExisting]", "true")
	}
	return nil
}

func isZeroJSONField(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case []string:
		return len(v) == 0
	case []MaterialImportLink:
		return len(v) == 0
	case []MaterialImportOriginal:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	case MaterialImportContext:
		return strings.TrimSpace(v.Intent) == "" &&
			strings.TrimSpace(v.Role) == "" &&
			strings.TrimSpace(v.SlotKey) == "" &&
			strings.TrimSpace(v.Reason) == "" &&
			!v.ReplaceExisting
	default:
		return false
	}
}

func (c *Client) initMaterialUpload(ctx context.Context, req MaterialUploadInitRequest) (*MaterialUploadSessionResponse, error) {
	var out MaterialUploadSessionResponse
	if err := c.doJSON(ctx, http.MethodPost, c.integrationPath("/uploads/init"), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) putMaterialUploadParts(ctx context.Context, sessionID string, raw []byte, partSize int64) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("nexus upload session id is required")
	}
	if partSize <= 0 {
		partSize = int64(len(raw))
	}
	for offset, partNumber := 0, 1; offset < len(raw); partNumber++ {
		end := offset + int(partSize)
		if end > len(raw) {
			end = len(raw)
		}
		part := raw[offset:end]
		body := map[string]string{"contentBase64": base64.StdEncoding.EncodeToString(part)}
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("nexus encode upload part: %w", err)
		}
		path := c.integrationPath(fmt.Sprintf("/uploads/%s/parts/%d", pathSegment(sessionID), partNumber))
		req, err := c.newRequest(ctx, http.MethodPut, path, bytes.NewReader(encoded))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-part-hash", sha256Hex(part))
		if err := c.do(req, nil); err != nil {
			return err
		}
		offset = end
	}
	return nil
}

func (c *Client) completeMaterialUpload(ctx context.Context, sessionID string) (*MaterialUploadSessionResponse, error) {
	var out MaterialUploadSessionResponse
	if err := c.doJSON(ctx, http.MethodPost, c.integrationPath(fmt.Sprintf("/uploads/%s/complete", pathSegment(sessionID))), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SearchUsers(ctx context.Context, q string, limit int) (*SearchUsersResponse, error) {
	query := url.Values{}
	if strings.TrimSpace(q) != "" {
		query.Set("q", strings.TrimSpace(q))
	}
	if limit > 0 {
		query.Set("limit", fmt.Sprintf("%d", limit))
	}
	path := c.apiPath("/users")
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out SearchUsersResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListWikiUsers(ctx context.Context, wikiID string) (*ListWikiUsersResponse, error) {
	path := c.apiPath(fmt.Sprintf("/wikis/%s/users", pathSegment(wikiID)))
	var out ListWikiUsersResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GrantWikiUserPermission(ctx context.Context, wikiID string, req GrantWikiUserPermissionRequest) error {
	path := c.apiPath(fmt.Sprintf("/wikis/%s/permissions/users", pathSegment(wikiID)))
	return c.doJSON(ctx, http.MethodPost, path, req, nil)
}

func (c *Client) GrantWikiUserPermissions(ctx context.Context, wikiID string, req GrantWikiUserPermissionsRequest) error {
	path := c.apiPath(fmt.Sprintf("/wikis/%s/permissions/users", pathSegment(wikiID)))
	req.Users = dedupeWikiPermissionUsers(req.Users)
	return c.doJSON(ctx, http.MethodPost, path, req, nil)
}

func dedupeWikiPermissionUsers(users []GrantWikiUserPermissionRequest) []GrantWikiUserPermissionRequest {
	seen := make(map[string]struct{}, len(users))
	result := make([]GrantWikiUserPermissionRequest, 0, len(users))
	for _, user := range users {
		identity := strings.TrimSpace(user.Identity)
		key := strings.ToLower(identity)
		if identity == "" {
			result = append(result, user)
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		user.Identity = identity
		result = append(result, user)
	}
	return result
}

// RevokeWikiUserPermission 调用 Nexus 远端移除单个用户的 wiki 权限。
// 远端端点未确认支持时（404/405），仅记录 info 日志，不返回 error，
// 让主流程不被远端 API 演进阻塞。
func (c *Client) RevokeWikiUserPermission(ctx context.Context, wikiID, identity string) error {
	if c == nil || c.http == nil {
		return fmt.Errorf("nexus client not configured")
	}
	wikiID = strings.TrimSpace(wikiID)
	identity = strings.TrimSpace(identity)
	if wikiID == "" || identity == "" {
		return nil
	}
	path := c.apiPath(fmt.Sprintf("/wikis/%s/permissions/users/%s", pathSegment(wikiID), pathSegment(identity)))
	req, err := c.newRequest(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		logx.WithContext(ctx).Infof("[nexus] revoke wiki user permission not supported, wikiID=%s identity=%s status=%d", wikiID, identity, resp.StatusCode)
		return nil
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("nexus revoke wiki user permission failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, input any, output any) error {
	if c == nil || c.http == nil {
		return fmt.Errorf("nexus client not configured")
	}
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return fmt.Errorf("nexus encode request: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := c.newRequest(ctx, method, path, body)
	if err != nil {
		return err
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return c.do(req, output)
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	reqURL := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, reqURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Authorization", "Bearer "+c.apiToken)
	req.Header.Set("Accept", "application/json")
	return req, nil
}

func (c *Client) do(req *http.Request, output any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("nexus request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return httpError(resp)
	}
	if output == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(output); err != nil {
		return fmt.Errorf("nexus decode response: %w", err)
	}
	return nil
}

type FilePart struct {
	FileName    string
	ContentType string
	Reader      io.Reader
}

func (c *Client) apiPath(path string) string {
	prefix := "/api/v1"
	if c != nil && strings.TrimSpace(c.apiPrefix) != "" {
		prefix = c.apiPrefix
	}
	return prefix + "/" + strings.TrimLeft(path, "/")
}

func (c *Client) integrationPath(path string) string {
	return c.apiPath("/integration/" + strings.TrimLeft(path, "/"))
}

func normalizeAPIPrefix(prefix string) string {
	prefix = strings.Trim(strings.TrimSpace(prefix), "/")
	if prefix == "" {
		return "/api/v1"
	}
	return "/" + prefix
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func escapeMultipartQuote(value string) string {
	return strings.NewReplacer("\\", "\\\\", `"`, "\\\"").Replace(value)
}

func httpError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	bodyText := strings.TrimSpace(string(body))
	method := ""
	path := ""
	if resp.Request != nil {
		method = resp.Request.Method
		if resp.Request.URL != nil {
			path = resp.Request.URL.EscapedPath()
		}
	}
	message := fmt.Sprintf("nexus returned status %d", resp.StatusCode)
	if method != "" && path != "" {
		message = fmt.Sprintf("nexus %s %s returned status %d", method, path, resp.StatusCode)
	}
	return &Error{
		Code:       errorCode(resp.StatusCode),
		Message:    message,
		StatusCode: resp.StatusCode,
		Body:       bodyText,
	}
}

func errorCode(statusCode int) string {
	switch {
	case statusCode == http.StatusUnauthorized:
		return "nexus_unauthorized"
	case statusCode == http.StatusForbidden:
		return "nexus_forbidden"
	case statusCode == http.StatusNotFound:
		return "nexus_not_found"
	case statusCode == http.StatusConflict:
		return "nexus_conflict"
	case statusCode >= http.StatusInternalServerError:
		return "nexus_unavailable"
	default:
		return "nexus_error"
	}
}

func pathSegment(value string) string {
	return url.PathEscape(strings.Trim(strings.TrimSpace(value), "/"))
}

func documentPath(value string) string {
	parts := strings.Split(strings.Trim(strings.TrimSpace(value), "/"), "/")
	encoded := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		encoded = append(encoded, url.PathEscape(part))
	}
	return strings.Join(encoded, "/")
}
