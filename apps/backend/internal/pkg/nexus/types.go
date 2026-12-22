package nexus

import (
	"encoding/json"
	"strings"
)

type Config struct {
	BaseURL        string
	APIKey         string
	APIToken       string
	APIPrefix      string
	WorkspaceID    string
	TimeoutSeconds int
}

type DisableProjectWikiBindingRequest struct {
	WorkspaceID             string `json:"workspaceId"`
	ExpectedBindingRevision string `json:"expectedBindingRevision"`
	Reason                  string `json:"reason"`
}

type ProjectWikiBindingSummary struct {
	BindingID       string `json:"bindingId"`
	WorkspaceID     string `json:"workspaceId"`
	ObjectType      string `json:"sourceObjectType"`
	ObjectID        string `json:"sourceObjectId"`
	WikiID          string `json:"wikiId"`
	Relation        string `json:"relation"`
	Status          string `json:"status"`
	BindingRevision string `json:"bindingRevision"`
}

type ProjectWikiBindingListResponse struct {
	Items []ProjectWikiBindingSummary `json:"items"`
}

func (r *ProjectWikiBindingListResponse) UnmarshalJSON(raw []byte) error {
	var payload struct {
		Items []ProjectWikiBindingSummary `json:"items"`
		Data  struct {
			Items []ProjectWikiBindingSummary `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	r.Items = payload.Items
	if len(r.Items) == 0 {
		r.Items = payload.Data.Items
	}
	return nil
}

type DisableProjectWikiBindingResponse struct {
	Binding ProjectWikiBindingSummary `json:"binding"`
}

func (r *DisableProjectWikiBindingResponse) UnmarshalJSON(raw []byte) error {
	var payload struct {
		Binding ProjectWikiBindingSummary `json:"binding"`
		Data    struct {
			Binding ProjectWikiBindingSummary `json:"binding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	r.Binding = payload.Binding
	if r.Binding.Status == "" {
		r.Binding = payload.Data.Binding
	}
	return nil
}

type Wiki struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type DocumentSummary struct {
	ID        string `json:"id,omitempty"`
	Title     string `json:"title"`
	Path      string `json:"path"`
	Summary   string `json:"summary,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type ListDocumentsResponse struct {
	Items []DocumentSummary `json:"items"`
}

type documentListItem struct {
	ID        string `json:"id"`
	DocID     string `json:"docId"`
	Title     string `json:"title"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	DocPath   string `json:"docPath"`
	FilePath  string `json:"filePath"`
	FullPath  string `json:"fullPath"`
	Summary   string `json:"summary"`
	Snippet   string `json:"snippet"`
	UpdatedAt string `json:"updatedAt"`
}

func (r *ListDocumentsResponse) UnmarshalJSON(raw []byte) error {
	var directItems []documentListItem
	if err := json.Unmarshal(raw, &directItems); err == nil {
		r.Items = documentItemsToSummaries(directItems)
		return nil
	}
	var directPaths []string
	if err := json.Unmarshal(raw, &directPaths); err == nil {
		r.Items = documentPathsToSummaries(directPaths)
		return nil
	}
	var payload struct {
		Items     []documentListItem `json:"items"`
		Documents []documentListItem `json:"documents"`
		Files     []documentListItem `json:"files"`
		List      []documentListItem `json:"list"`
		Data      struct {
			Items     []documentListItem `json:"items"`
			Documents []documentListItem `json:"documents"`
			Files     []documentListItem `json:"files"`
			List      []documentListItem `json:"list"`
			Paths     []string           `json:"paths"`
		} `json:"data"`
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	source := payload.Items
	if len(source) == 0 {
		source = payload.Documents
	}
	if len(source) == 0 {
		source = payload.Files
	}
	if len(source) == 0 {
		source = payload.List
	}
	if len(source) == 0 {
		source = payload.Data.Items
	}
	if len(source) == 0 {
		source = payload.Data.Documents
	}
	if len(source) == 0 {
		source = payload.Data.Files
	}
	if len(source) == 0 {
		source = payload.Data.List
	}
	if len(source) == 0 && len(payload.Paths) > 0 {
		r.Items = documentPathsToSummaries(payload.Paths)
		return nil
	}
	if len(source) == 0 && len(payload.Data.Paths) > 0 {
		r.Items = documentPathsToSummaries(payload.Data.Paths)
		return nil
	}
	r.Items = documentItemsToSummaries(source)
	return nil
}

func documentItemsToSummaries(source []documentListItem) []DocumentSummary {
	out := make([]DocumentSummary, 0, len(source))
	for _, entry := range source {
		doc := DocumentSummary{
			ID:        firstTrimmed(entry.ID, entry.DocID),
			Title:     firstTrimmed(entry.Title, entry.Name),
			Path:      firstTrimmed(entry.Path, entry.DocPath, entry.FilePath, entry.FullPath),
			Summary:   firstTrimmed(entry.Summary, entry.Snippet),
			UpdatedAt: strings.TrimSpace(entry.UpdatedAt),
		}
		if doc.Path == "" && doc.ID == "" && doc.Title == "" {
			continue
		}
		if doc.Title == "" {
			doc.Title = baseName(doc.Path)
		}
		out = append(out, doc)
	}
	return out
}

func documentPathsToSummaries(paths []string) []DocumentSummary {
	out := make([]DocumentSummary, 0, len(paths))
	for _, path := range paths {
		path = strings.Trim(strings.TrimSpace(path), "/")
		if path == "" {
			continue
		}
		out = append(out, DocumentSummary{Title: baseName(path), Path: path})
	}
	return out
}

type Document struct {
	ID              string `json:"id,omitempty"`
	Title           string `json:"title"`
	Path            string `json:"path"`
	ContentRaw      string `json:"contentRaw"`
	ContentRendered string `json:"contentRendered,omitempty"`
	UpdatedAt       string `json:"updatedAt,omitempty"`
}

func (d *Document) UnmarshalJSON(raw []byte) error {
	var payload struct {
		ID              string `json:"id"`
		DocID           string `json:"docId"`
		Title           string `json:"title"`
		Name            string `json:"name"`
		Path            string `json:"path"`
		DocPath         string `json:"docPath"`
		Content         string `json:"content"`
		ContentRaw      string `json:"contentRaw"`
		Raw             string `json:"raw"`
		Markdown        string `json:"markdown"`
		ContentRendered string `json:"contentRendered"`
		HTML            string `json:"html"`
		UpdatedAt       string `json:"updatedAt"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	d.ID = firstTrimmed(payload.ID, payload.DocID)
	d.Title = firstTrimmed(payload.Title, payload.Name)
	d.Path = firstTrimmed(payload.Path, payload.DocPath)
	d.ContentRaw = firstTrimmed(payload.ContentRaw, payload.Content, payload.Markdown, payload.Raw)
	d.ContentRendered = firstTrimmed(payload.ContentRendered, payload.HTML)
	d.UpdatedAt = strings.TrimSpace(payload.UpdatedAt)
	return nil
}

type ContextDocument struct {
	WikiID    string `json:"wikiId"`
	Status    string `json:"status"`
	State     string `json:"state,omitempty"`
	Document  string `json:"document"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type CreateWikiRequest struct {
	DisplayName    string `json:"displayName"`
	Classification string `json:"classification"`
}

type CreateWikiResponse struct {
	ID             string `json:"id"`
	WikiID         string `json:"wikiId,omitempty"`
	DisplayName    string `json:"displayName,omitempty"`
	Name           string `json:"name,omitempty"`
	Classification string `json:"classification,omitempty"`
}

func (r *CreateWikiResponse) UnmarshalJSON(raw []byte) error {
	type wikiPayload struct {
		ID             string `json:"id"`
		WikiID         string `json:"wikiId"`
		WikiIDSnake    string `json:"wiki_id"`
		DisplayName    string `json:"displayName"`
		DisplayNameAlt string `json:"display_name"`
		Name           string `json:"name"`
		Classification any    `json:"classification"`
	}
	var payload struct {
		wikiPayload
		Data   wikiPayload `json:"data"`
		Wiki   wikiPayload `json:"wiki"`
		Result wikiPayload `json:"result"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	source := payload.wikiPayload
	if firstTrimmed(source.ID, source.WikiID, source.WikiIDSnake) == "" {
		source = payload.Data
	}
	if firstTrimmed(source.ID, source.WikiID, source.WikiIDSnake) == "" {
		source = payload.Wiki
	}
	if firstTrimmed(source.ID, source.WikiID, source.WikiIDSnake) == "" {
		source = payload.Result
	}
	id := firstTrimmed(source.ID, source.WikiID, source.WikiIDSnake)
	r.ID = id
	r.WikiID = id
	r.DisplayName = firstTrimmed(source.DisplayName, source.DisplayNameAlt)
	r.Name = strings.TrimSpace(source.Name)
	r.Classification = classificationName(source.Classification)
	return nil
}

func classificationName(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		for _, key := range []string{"displayName", "name", "id"} {
			if raw, ok := v[key].(string); ok && strings.TrimSpace(raw) != "" {
				return strings.TrimSpace(raw)
			}
		}
	}
	return ""
}

type MaterialItem struct {
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	Slug  string `json:"slug,omitempty"`
}

type UploadMaterialsRequest struct {
	Items []MaterialItem `json:"items"`
}

type UploadMaterialsResponse struct {
	WikiID    string                 `json:"wikiId"`
	Total     int                    `json:"total"`
	Succeeded int                    `json:"succeeded"`
	Failed    int                    `json:"failed"`
	Items     []MaterialUploadResult `json:"items"`
}

type MaterialImportLink struct {
	ObjectType   string `json:"objectType,omitempty"`
	ObjectID     string `json:"objectId,omitempty"`
	Provider     string `json:"provider,omitempty"`
	ConnectionID string `json:"connectionId,omitempty"`
	ExternalID   string `json:"externalId,omitempty"`
	ExternalKey  string `json:"externalKey,omitempty"`
	Relation     string `json:"relation,omitempty"`
}

type MaterialImportContext struct {
	Intent          string `json:"intent,omitempty"`
	Role            string `json:"role,omitempty"`
	SlotKey         string `json:"slotKey,omitempty"`
	ReplaceExisting bool   `json:"replaceExisting,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

type MaterialImportOriginal struct {
	Name        string `json:"name"`
	BlobRef     string `json:"blobRef"`
	MimeType    string `json:"mimeType,omitempty"`
	Size        int64  `json:"size,omitempty"`
	ContentHash string `json:"contentHash,omitempty"`
}

type CreateMaterialImportJobRequest struct {
	WorkspaceID        string                   `json:"workspaceId,omitempty"`
	SpaceID            string                   `json:"spaceId,omitempty"`
	WikiID             string                   `json:"wikiId,omitempty"`
	ScopeType          string                   `json:"scopeType,omitempty"`
	ScopeID            string                   `json:"scopeId,omitempty"`
	Title              string                   `json:"title,omitempty"`
	SourceType         string                   `json:"sourceType"`
	Content            string                   `json:"content,omitempty"`
	SourceURL          string                   `json:"sourceUrl,omitempty"`
	Sensitivity        string                   `json:"sensitivity,omitempty"`
	Visibility         string                   `json:"visibility,omitempty"`
	PermissionBindings []string                 `json:"permissionBindings"`
	Tags               []string                 `json:"tags"`
	Links              []MaterialImportLink     `json:"links"`
	Context            MaterialImportContext    `json:"context"`
	Originals          []MaterialImportOriginal `json:"originals"`
	IdempotencyKey     string                   `json:"idempotencyKey"`
	ContentHash        string                   `json:"contentHash,omitempty"`
	Provenance         map[string]any           `json:"provenance,omitempty"`
	Confirmation       map[string]any           `json:"confirmation"`
	ScanStatus         string                   `json:"scanStatus"`
	CorrelationID      string                   `json:"correlationId,omitempty"`
}

type MaterialUploadInitRequest struct {
	WorkspaceID    string `json:"workspaceId,omitempty"`
	WikiID         string `json:"wikiId,omitempty"`
	ScopeType      string `json:"scopeType,omitempty"`
	ScopeID        string `json:"scopeId,omitempty"`
	Filename       string `json:"filename"`
	ContentType    string `json:"contentType,omitempty"`
	Size           int64  `json:"size"`
	ContentHash    string `json:"contentHash"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
}

type MaterialUploadSessionResponse struct {
	UploadSessionID string `json:"uploadSessionId"`
	WorkspaceID     string `json:"workspaceId"`
	WikiID          string `json:"wikiId,omitempty"`
	ScopeType       string `json:"scopeType,omitempty"`
	ScopeID         string `json:"scopeId,omitempty"`
	Status          string `json:"status"`
	Filename        string `json:"filename"`
	ContentType     string `json:"contentType"`
	Size            int64  `json:"size"`
	ContentHash     string `json:"contentHash"`
	PartSize        int64  `json:"partSize"`
	ReceivedParts   []int  `json:"receivedParts"`
	ExpiresAt       string `json:"expiresAt"`
	BlobRef         string `json:"blobRef"`
	Deduplicated    bool   `json:"deduplicated"`
}

type MaterialImportJobEntry struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspaceId"`
	WikiID      string         `json:"wikiId,omitempty"`
	ScopeType   string         `json:"scopeType,omitempty"`
	ScopeID     string         `json:"scopeId,omitempty"`
	Status      string         `json:"status"`
	MaterialID  string         `json:"materialId"`
	ParseStatus string         `json:"parseStatus"`
	IndexStatus string         `json:"indexStatus"`
	Stages      map[string]any `json:"stages"`
	Error       map[string]any `json:"error"`
	SubmittedAt string         `json:"submittedAt"`
	StartedAt   string         `json:"startedAt"`
	CompletedAt string         `json:"completedAt"`
}

type MaterialImportJobResponse struct {
	Job        MaterialImportJobEntry `json:"job"`
	MaterialID string                 `json:"materialId"`
	Provenance map[string]any         `json:"provenance,omitempty"`
	IndexLag   map[string]any         `json:"indexLag,omitempty"`
}

type MaterialUploadResult struct {
	Index  int            `json:"index"`
	Status string         `json:"status"`
	Result map[string]any `json:"result,omitempty"`
	Error  map[string]any `json:"error,omitempty"`
}

type User struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"email,omitempty"`
	Identity string `json:"identity,omitempty"`
}

type SearchUsersResponse struct {
	Items []User `json:"items"`
}

type WikiUser struct {
	Identity    string `json:"identity"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	AvatarURL   string `json:"avatarUrl"`
	Status      string `json:"status"`
	Permission  string `json:"permission"`
	GrantedAt   string `json:"grantedAt"`
}

type ListWikiUsersResponse struct {
	WikiID string     `json:"wikiId"`
	Users  []WikiUser `json:"users"`
}

func (r *SearchUsersResponse) UnmarshalJSON(raw []byte) error {
	type user struct {
		ID       string `json:"id"`
		UserID   string `json:"userId"`
		Name     string `json:"name"`
		Username string `json:"username"`
		Email    string `json:"email"`
		Identity string `json:"identity"`
	}
	var payload struct {
		Items []user `json:"items"`
		Users []user `json:"users"`
		List  []user `json:"list"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	source := payload.Items
	if len(source) == 0 {
		source = payload.Users
	}
	if len(source) == 0 {
		source = payload.List
	}
	r.Items = make([]User, 0, len(source))
	for _, entry := range source {
		u := User{
			ID:       firstTrimmed(entry.ID, entry.UserID),
			Name:     firstTrimmed(entry.Name, entry.Username),
			Email:    strings.TrimSpace(entry.Email),
			Identity: firstTrimmed(entry.Identity, entry.Email, entry.Username),
		}
		if u.ID == "" && u.Identity == "" && u.Name == "" {
			continue
		}
		r.Items = append(r.Items, u)
	}
	return nil
}

type ListWikisResponse struct {
	Items []Wiki `json:"items"`
	Wikis []Wiki `json:"wikis,omitempty"`
}

func (r *ListWikisResponse) UnmarshalJSON(raw []byte) error {
	type nexusWiki struct {
		ID             string `json:"id"`
		WikiID         string `json:"wikiId"`
		Name           string `json:"name"`
		DisplayName    string `json:"displayName"`
		Description    string `json:"description"`
		Classification struct {
			DisplayName string `json:"displayName"`
		} `json:"classification"`
	}
	var payload struct {
		Items []nexusWiki `json:"items"`
		Wikis []nexusWiki `json:"wikis"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	source := payload.Items
	if len(source) == 0 {
		source = payload.Wikis
	}
	r.Items = make([]Wiki, 0, len(source))
	r.Wikis = nil
	for _, item := range source {
		wiki := Wiki{
			ID:          firstTrimmed(item.ID, item.WikiID),
			Name:        firstTrimmed(item.Name, item.DisplayName),
			Description: firstTrimmed(item.Description, item.Classification.DisplayName),
		}
		if wiki.ID == "" {
			continue
		}
		r.Items = append(r.Items, wiki)
	}
	return nil
}

type GrantWikiUserPermissionRequest struct {
	Identity   string `json:"identity"`
	Permission string `json:"permission"`
}

type GrantWikiUserPermissionsRequest struct {
	Identity   string                           `json:"identity,omitempty"`
	Permission string                           `json:"permission,omitempty"`
	Users      []GrantWikiUserPermissionRequest `json:"users,omitempty"`
}

type Error struct {
	Code       string
	Message    string
	StatusCode int
	Body       string
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" && e.Body != "" {
		return e.Message + ": " + e.Body
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Body != "" {
		return e.Body
	}
	if e.Code != "" {
		return e.Code
	}
	return "nexus error"
}

func firstTrimmed(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func baseName(path string) string {
	path = strings.Trim(strings.TrimSpace(path), "/")
	if path == "" {
		return ""
	}
	parts := strings.Split(path, "/")
	return parts[len(parts)-1]
}
