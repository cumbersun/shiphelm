package logic

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/gitlab"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

const knowledgeGitLabNotConfiguredMessage = "GitLab not configured"

var knowledgeContentPaths = []string{"product", "tech", "contracts"}

type knowledgeLiveDocument struct {
	ID              string
	ProjectID       string
	DocType         string
	TraceID         string
	Path            string
	Title           string
	Summary         string
	Tags            []string
	ContentRaw      string
	ContentRendered string
	SourceCommit    string
	UpdatedAt       int64
	CreatedAt       int64
}

// KnowledgeLogic 处理知识库相关业务逻辑。
type KnowledgeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewKnowledgeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *KnowledgeLogic {
	return &KnowledgeLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// TestGitLabConnection 使用请求体中的 baseUrl+token 临时测试连通性（不影响全局配置）。
func (l *KnowledgeLogic) TestGitLabConnection(req *types.GitLabTestConnectionRequest) error {
	if req == nil {
		return fmt.Errorf("request body is required")
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	token := strings.TrimSpace(req.Token)
	if baseURL == "" {
		return fmt.Errorf("baseUrl is required")
	}
	if token == "" {
		return fmt.Errorf("token is required")
	}
	c := gitlab.NewClient(baseURL, token, 10)
	return c.TestConnection(l.ctx)
}

// SetKnowledgeSource 绑定或更新项目的 Hub 仓库配置。
func (l *KnowledgeLogic) SetKnowledgeSource(projectID string, req *types.SetKnowledgeSourceRequest) (*types.KnowledgeSourceResponse, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeSourceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("project id is required")
	}
	repoURL := strings.TrimSpace(req.RepoURL)
	if repoURL == "" {
		return nil, fmt.Errorf("repoUrl is required")
	}
	if err := l.ensureProjectExists(projectID); err != nil {
		return nil, err
	}
	if l.svcCtx.GitLabClient == nil {
		return nil, fmt.Errorf(knowledgeGitLabNotConfiguredMessage)
	}
	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		branch = "main"
	}
	projectPath, err := extractGitLabProjectPath(repoURL, l.svcCtx.Conf().GitLab.BaseURL)
	if err != nil {
		return nil, err
	}
	// 若全局 GitLab client 已配置，验证实例连通性
	if err := l.svcCtx.GitLabClient.TestConnection(l.ctx); err != nil {
		return nil, fmt.Errorf("gitlab connection failed: %s", err.Error())
	}
	if _, err := l.svcCtx.GitLabClient.ListTree(l.ctx, projectPath, branch); err != nil {
		return nil, fmt.Errorf("gitlab connection failed: %s", err.Error())
	}
	provider := strings.TrimSpace(req.Provider)
	if provider == "" {
		provider = "gitlab"
	}
	record, err := l.svcCtx.KnowledgeSourceRepo.Upsert(l.ctx, repo.UpsertKnowledgeSourceInput{
		ProjectID: projectID,
		RepoURL:   repoURL,
		Branch:    branch,
		Provider:  provider,
	})
	if err != nil {
		return nil, err
	}
	return knowledgeSourceRecordToResponse(record), nil
}

// GetKnowledgeSource 获取项目绑定的知识源配置。
func (l *KnowledgeLogic) GetKnowledgeSource(projectID string) (*types.KnowledgeSourceResponse, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeSourceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if err := l.ensureProjectExists(projectID); err != nil {
		return nil, err
	}
	record, err := l.svcCtx.KnowledgeSourceRepo.GetByProjectID(l.ctx, strings.TrimSpace(projectID))
	if err != nil {
		if errors.Is(err, repo.ErrKnowledgeSourceNotFound) {
			return &types.KnowledgeSourceResponse{
				ProjectID:  strings.TrimSpace(projectID),
				SyncStatus: "idle",
			}, nil
		}
		return nil, err
	}
	return knowledgeSourceRecordToResponse(record), nil
}

// GetKnowledgeOverview 返回项目知识库统计概览。
func (l *KnowledgeLogic) GetKnowledgeOverview(projectID string) (*types.KnowledgeOverviewResponse, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeSourceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if err := l.ensureProjectExists(projectID); err != nil {
		return nil, err
	}
	source, err := l.svcCtx.KnowledgeSourceRepo.GetByProjectID(l.ctx, projectID)
	if errors.Is(err, repo.ErrKnowledgeSourceNotFound) {
		return &types.KnowledgeOverviewResponse{SyncStatus: "idle"}, nil
	}
	if err != nil {
		return nil, err
	}
	projectPath, err := extractGitLabProjectPath(source.RepoURL, l.svcCtx.Conf().GitLab.BaseURL)
	if err != nil {
		return nil, err
	}
	entries, err := l.listKnowledgeEntries(projectPath, source.Branch)
	if err != nil {
		return nil, err
	}
	liveCommit, liveSyncedAt := l.liveKnowledgeSourceMetadata(projectPath, source.Branch)
	docCount := int64(0)
	for _, entry := range entries {
		if entry.Type != "blob" {
			continue
		}
		path := strings.TrimSpace(entry.Path)
		_, _, ok := knowledgeDocTypeFromPath(path)
		if !ok {
			continue
		}
		docCount++
	}
	resp := &types.KnowledgeOverviewResponse{
		SyncStatus:       source.SyncStatus,
		LastCommit:       firstNonEmptyString(liveCommit, source.LastCommit),
		DocumentCount:    docCount,
		TraceCount:       0,
		ActiveTraceCount: 0,
	}
	if liveSyncedAt != nil {
		ts := liveSyncedAt.UTC().Unix()
		resp.LastSyncedAt = &ts
	} else if source.LastSyncedAt != nil {
		ts := source.LastSyncedAt.UTC().Unix()
		resp.LastSyncedAt = &ts
	}
	return resp, nil
}

func (l *KnowledgeLogic) GetKnowledgeBaseOverview(knowledgeBaseID string) (*types.KnowledgeOverviewResponse, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	source, err := l.getSourceRecordByKnowledgeBaseID(knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	return l.getKnowledgeOverviewFromSource(source)
}

// ListKnowledgeDocuments 分页查询文档列表。
func (l *KnowledgeLogic) ListKnowledgeDocuments(projectID string, req *types.KnowledgeDocumentListRequest) (*types.KnowledgeDocumentListResponse, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeSourceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if err := l.ensureProjectExists(projectID); err != nil {
		return nil, err
	}
	if req == nil {
		req = &types.KnowledgeDocumentListRequest{}
	}
	source, err := l.svcCtx.KnowledgeSourceRepo.GetByProjectID(l.ctx, projectID)
	if errors.Is(err, repo.ErrKnowledgeSourceNotFound) {
		return &types.KnowledgeDocumentListResponse{List: []types.KnowledgeDocumentSummary{}, Total: 0, Page: 1, PageSize: 20}, nil
	}
	if err != nil {
		return nil, err
	}
	projectPath, err := extractGitLabProjectPath(source.RepoURL, l.svcCtx.Conf().GitLab.BaseURL)
	if err != nil {
		return nil, err
	}
	entries, err := l.listKnowledgeEntries(projectPath, source.Branch)
	if err != nil {
		return nil, err
	}
	docTypeFilter := strings.TrimSpace(req.DocType)
	traceIDFilter := strings.TrimSpace(req.TraceID)
	keyword := strings.ToLower(strings.TrimSpace(req.Keyword))
	docs := make([]knowledgeLiveDocument, 0)
	preferredScopes := preferredKnowledgeDocScopes(entries)
	for _, entry := range entries {
		if entry.Type != "blob" {
			continue
		}
		docType, traceID, ok := preferredKnowledgeDocTypeFromPath(strings.TrimSpace(entry.Path), preferredScopes)
		if !ok || docType == "trace" {
			continue
		}
		if docTypeFilter != "" && docType != docTypeFilter {
			continue
		}
		if traceIDFilter != "" && traceID != traceIDFilter {
			continue
		}
		doc := buildKnowledgeLiveDocument(projectID, entry.Path, docType, traceID, nil, source.LastCommit)
		if keyword != "" {
			combined := strings.ToLower(doc.Path + " " + doc.Title + " " + doc.Summary)
			if !strings.Contains(combined, keyword) {
				continue
			}
		}
		docs = append(docs, doc)
	}
	sort.Slice(docs, func(i, j int) bool {
		return docs[i].Path < docs[j].Path
	})
	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	total := int64(len(docs))
	start := (page - 1) * pageSize
	if start > len(docs) {
		start = len(docs)
	}
	end := start + pageSize
	if end > len(docs) {
		end = len(docs)
	}
	list := make([]types.KnowledgeDocumentSummary, 0, end-start)
	for _, r := range docs[start:end] {
		list = append(list, liveDocToSummary(r))
	}
	return &types.KnowledgeDocumentListResponse{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func (l *KnowledgeLogic) ListKnowledgeBaseDocuments(knowledgeBaseID string, req *types.KnowledgeDocumentListRequest) (*types.KnowledgeDocumentListResponse, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	source, err := l.getSourceRecordByKnowledgeBaseID(knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	return l.listKnowledgeDocumentsFromSource(source, req)
}

// GetKnowledgeDocument 返回文档详情。
func (l *KnowledgeLogic) GetKnowledgeDocument(projectID, docID string) (*types.KnowledgeDocumentDetail, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeSourceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	projectID = strings.TrimSpace(projectID)
	if err := l.ensureProjectExists(projectID); err != nil {
		return nil, err
	}
	source, err := l.svcCtx.KnowledgeSourceRepo.GetByProjectID(l.ctx, projectID)
	if errors.Is(err, repo.ErrKnowledgeSourceNotFound) {
		return nil, fmt.Errorf("knowledge document not found")
	}
	if err != nil {
		return nil, err
	}
	projectPath, err := extractGitLabProjectPath(source.RepoURL, l.svcCtx.Conf().GitLab.BaseURL)
	if err != nil {
		return nil, err
	}
	path, err := decodeKnowledgeDocumentID(strings.TrimSpace(docID))
	if err != nil || path == "" {
		return nil, fmt.Errorf("knowledge document not found")
	}
	docType, traceID, ok := knowledgeDocTypeFromPath(path)
	if !ok || docType == "trace" {
		return nil, fmt.Errorf("knowledge document not found")
	}
	content, err := l.svcCtx.GitLabClient.GetFileContent(l.ctx, projectPath, path, source.Branch)
	if err != nil {
		return nil, fmt.Errorf("knowledge document not found")
	}
	doc := buildKnowledgeLiveDocument(projectID, path, docType, traceID, content, source.LastCommit)
	return liveDocToDetail(doc), nil
}

func (l *KnowledgeLogic) GetKnowledgeBaseDocument(knowledgeBaseID, docID string) (*types.KnowledgeDocumentDetail, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	source, err := l.getSourceRecordByKnowledgeBaseID(knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	return l.getKnowledgeDocumentFromSource(source, docID)
}

// ListKnowledgeTraces 分页查询 Trace 列表。
func (l *KnowledgeLogic) ListKnowledgeTraces(projectID string, req *types.KnowledgeTraceListRequest) (*types.KnowledgeTraceListResponse, error) {
	if err := l.ensureProjectExists(strings.TrimSpace(projectID)); err != nil {
		return nil, err
	}
	page := 1
	pageSize := 20
	if req != nil {
		if req.Page > 0 {
			page = req.Page
		}
		if req.PageSize > 0 {
			pageSize = req.PageSize
		}
	}
	return &types.KnowledgeTraceListResponse{
		List:     []types.KnowledgeTraceSummary{},
		Total:    0,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// GetKnowledgeTrace 返回 Trace 详情（包含聚合的各类文档内容）。
func (l *KnowledgeLogic) GetKnowledgeTrace(projectID, traceID string) (*types.KnowledgeTraceDetail, error) {
	if err := l.ensureProjectExists(strings.TrimSpace(projectID)); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("knowledge trace not found")
}

func (l *KnowledgeLogic) ensureProjectExists(projectID string) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return fmt.Errorf("project id is required")
	}
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil
	}
	_, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return mapProjectRepoLogicError(err)
	}
	return nil
}

func (l *KnowledgeLogic) listKnowledgeEntries(projectPath, branch string) ([]gitlab.TreeEntry, error) {
	if l.svcCtx == nil || l.svcCtx.GitLabClient == nil {
		return nil, fmt.Errorf(knowledgeGitLabNotConfiguredMessage)
	}
	entries := make([]gitlab.TreeEntry, 0, 128)
	for _, contentPath := range knowledgeContentPaths {
		rows, err := l.svcCtx.GitLabClient.ListTreeAtPath(l.ctx, projectPath, branch, contentPath)
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "returned 404") || strings.Contains(strings.ToLower(msg), "not found") {
				continue
			}
			return nil, fmt.Errorf("gitlab connection failed: %s", err.Error())
		}
		entries = append(entries, rows...)
	}
	return entries, nil
}

func (l *KnowledgeLogic) getSourceRecordByKnowledgeBaseID(knowledgeBaseID string) (repo.KnowledgeSourceRecord, error) {
	row, err := l.svcCtx.KnowledgeBaseRepo.Get(l.ctx, strings.TrimSpace(knowledgeBaseID))
	if err == repo.ErrKnowledgeBaseNotFound {
		return repo.KnowledgeSourceRecord{}, fmt.Errorf("knowledge base not found")
	}
	if err != nil {
		return repo.KnowledgeSourceRecord{}, err
	}
	return repo.KnowledgeSourceRecord{ID: row.ID, ProjectID: "", RepoURL: row.RepoURL, Branch: row.Branch, Provider: row.Provider, SyncStatus: "live", LastCommit: "", CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, nil
}

func (l *KnowledgeLogic) getKnowledgeOverviewFromSource(source repo.KnowledgeSourceRecord) (*types.KnowledgeOverviewResponse, error) {
	projectPath, err := extractGitLabProjectPath(source.RepoURL, l.svcCtx.Conf().GitLab.BaseURL)
	if err != nil {
		return nil, err
	}
	entries, err := l.listKnowledgeEntries(projectPath, source.Branch)
	if err != nil {
		return nil, err
	}
	liveCommit, liveSyncedAt := l.liveKnowledgeSourceMetadata(projectPath, source.Branch)
	docCount := int64(0)
	preferredScopes := preferredKnowledgeDocScopes(entries)
	for _, entry := range entries {
		if entry.Type != "blob" {
			continue
		}
		if _, _, ok := preferredKnowledgeDocTypeFromPath(strings.TrimSpace(entry.Path), preferredScopes); ok {
			docCount++
		}
	}
	resp := &types.KnowledgeOverviewResponse{SyncStatus: source.SyncStatus, LastCommit: firstNonEmptyString(liveCommit, source.LastCommit), DocumentCount: docCount, TraceCount: 0, ActiveTraceCount: 0}
	if liveSyncedAt != nil {
		ts := liveSyncedAt.UTC().Unix()
		resp.LastSyncedAt = &ts
	} else if source.LastSyncedAt != nil {
		ts := source.LastSyncedAt.UTC().Unix()
		resp.LastSyncedAt = &ts
	}
	return resp, nil
}

func (l *KnowledgeLogic) liveKnowledgeSourceMetadata(projectPath, branch string) (string, *time.Time) {
	now := time.Now().UTC()
	if l.svcCtx == nil || l.svcCtx.GitLabClient == nil {
		return "", &now
	}
	branch = strings.TrimSpace(branch)
	if branch == "" {
		branch = "main"
	}
	info, err := l.svcCtx.GitLabClient.GetBranch(l.ctx, projectPath, branch)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[knowledge] get branch metadata failed project=%s branch=%s err=%v", projectPath, branch, err)
		return "", &now
	}
	commit := strings.TrimSpace(info.Commit.ShortID)
	if commit == "" {
		commit = strings.TrimSpace(info.Commit.ID)
		if len(commit) > 12 {
			commit = commit[:12]
		}
	}
	return commit, &now
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (l *KnowledgeLogic) listKnowledgeDocumentsFromSource(source repo.KnowledgeSourceRecord, req *types.KnowledgeDocumentListRequest) (*types.KnowledgeDocumentListResponse, error) {
	projectPath, err := extractGitLabProjectPath(source.RepoURL, l.svcCtx.Conf().GitLab.BaseURL)
	if err != nil {
		return nil, err
	}
	entries, err := l.listKnowledgeEntries(projectPath, source.Branch)
	if err != nil {
		return nil, err
	}
	if req == nil {
		req = &types.KnowledgeDocumentListRequest{}
	}
	docTypeFilter := strings.TrimSpace(req.DocType)
	keyword := strings.ToLower(strings.TrimSpace(req.Keyword))
	docs := make([]knowledgeLiveDocument, 0)
	preferredScopes := preferredKnowledgeDocScopes(entries)
	for _, entry := range entries {
		if entry.Type != "blob" {
			continue
		}
		docType, traceID, ok := preferredKnowledgeDocTypeFromPath(strings.TrimSpace(entry.Path), preferredScopes)
		if !ok {
			continue
		}
		if docTypeFilter != "" && docType != docTypeFilter {
			continue
		}
		doc := buildKnowledgeLiveDocument("", entry.Path, docType, traceID, nil, source.LastCommit)
		if keyword != "" {
			combined := strings.ToLower(doc.Path + " " + doc.Title + " " + doc.Summary)
			if !strings.Contains(combined, keyword) {
				continue
			}
		}
		docs = append(docs, doc)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	total := int64(len(docs))
	start := (page - 1) * pageSize
	if start > len(docs) {
		start = len(docs)
	}
	end := start + pageSize
	if end > len(docs) {
		end = len(docs)
	}
	list := make([]types.KnowledgeDocumentSummary, 0, end-start)
	for _, r := range docs[start:end] {
		list = append(list, liveDocToSummary(r))
	}
	return &types.KnowledgeDocumentListResponse{List: list, Total: total, Page: page, PageSize: pageSize}, nil
}

func (l *KnowledgeLogic) getKnowledgeDocumentFromSource(source repo.KnowledgeSourceRecord, docID string) (*types.KnowledgeDocumentDetail, error) {
	projectPath, err := extractGitLabProjectPath(source.RepoURL, l.svcCtx.Conf().GitLab.BaseURL)
	if err != nil {
		return nil, err
	}
	path, err := decodeKnowledgeDocumentID(strings.TrimSpace(docID))
	if err != nil || path == "" {
		return nil, fmt.Errorf("knowledge document not found")
	}
	docType, traceID, ok := knowledgeDocTypeFromPath(path)
	if !ok {
		return nil, fmt.Errorf("knowledge document not found")
	}
	content, err := l.svcCtx.GitLabClient.GetFileContent(l.ctx, projectPath, path, source.Branch)
	if err != nil {
		return nil, fmt.Errorf("knowledge document not found")
	}
	doc := buildKnowledgeLiveDocument("", path, docType, traceID, content, source.LastCommit)
	return liveDocToDetail(doc), nil
}

func extractGitLabProjectPath(repoURL, baseURL string) (string, error) {
	repoURL = strings.TrimSpace(repoURL)
	if repoURL == "" {
		return "", fmt.Errorf("repoUrl is required")
	}
	baseHost := gitLabHost(baseURL)
	if strings.HasPrefix(strings.ToLower(repoURL), "git@") {
		return extractGitLabProjectPathFromSCP(repoURL, baseHost)
	}
	u, err := url.Parse(repoURL)
	if err != nil {
		return "", fmt.Errorf("repoUrl is invalid")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("repoUrl is invalid")
	}
	if baseHost != "" && !strings.EqualFold(host, baseHost) {
		return "", fmt.Errorf("repoUrl host must match configured GitLab host")
	}
	path := strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/")
	if path == "" || !strings.Contains(path, "/") {
		return "", fmt.Errorf("repoUrl is invalid")
	}
	return path, nil
}

func extractGitLabProjectPathFromSCP(repoURL, baseHost string) (string, error) {
	rest := strings.TrimPrefix(repoURL, "git@")
	parts := strings.SplitN(rest, ":", 2)
	if len(parts) != 2 {
		return "", fmt.Errorf("repoUrl is invalid")
	}
	host := strings.TrimSpace(parts[0])
	if host == "" {
		return "", fmt.Errorf("repoUrl is invalid")
	}
	if baseHost != "" && !strings.EqualFold(host, baseHost) {
		return "", fmt.Errorf("repoUrl host must match configured GitLab host")
	}
	path := strings.Trim(strings.TrimSuffix(parts[1], ".git"), "/")
	if path == "" || !strings.Contains(path, "/") {
		return "", fmt.Errorf("repoUrl is invalid")
	}
	return path, nil
}

func gitLabHost(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(u.Hostname())
}

// ---- 私有转换辅助 ----

func knowledgeSourceRecordToResponse(r repo.KnowledgeSourceRecord) *types.KnowledgeSourceResponse {
	resp := &types.KnowledgeSourceResponse{
		ID:         r.ID,
		ProjectID:  r.ProjectID,
		RepoURL:    r.RepoURL,
		Branch:     r.Branch,
		Provider:   r.Provider,
		SyncStatus: r.SyncStatus,
		LastCommit: r.LastCommit,
		CreatedAt:  r.CreatedAt.UTC().Unix(),
		UpdatedAt:  r.UpdatedAt.UTC().Unix(),
	}
	if r.LastSyncedAt != nil {
		ts := r.LastSyncedAt.UTC().Unix()
		resp.LastSyncedAt = &ts
	}
	return resp
}

func liveDocToSummary(r knowledgeLiveDocument) types.KnowledgeDocumentSummary {
	return types.KnowledgeDocumentSummary{
		ID:           r.ID,
		DocType:      r.DocType,
		TraceID:      r.TraceID,
		Path:         r.Path,
		Title:        r.Title,
		Summary:      r.Summary,
		Tags:         r.Tags,
		SourceCommit: r.SourceCommit,
		UpdatedAt:    r.UpdatedAt,
	}
}

func liveDocToDetail(r knowledgeLiveDocument) *types.KnowledgeDocumentDetail {
	return &types.KnowledgeDocumentDetail{
		ID:              r.ID,
		ProjectID:       r.ProjectID,
		DocType:         r.DocType,
		TraceID:         r.TraceID,
		Path:            r.Path,
		Title:           r.Title,
		Summary:         r.Summary,
		Tags:            r.Tags,
		ContentRaw:      r.ContentRaw,
		ContentRendered: r.ContentRendered,
		SourceCommit:    r.SourceCommit,
		UpdatedAt:       r.UpdatedAt,
		CreatedAt:       r.CreatedAt,
	}
}

type knowledgeDocScope int

const (
	knowledgeDocScopeUnknown knowledgeDocScope = iota
	knowledgeDocScopeRoot
	knowledgeDocScopeDocs
)

func knowledgeDocTypeFromPath(path string) (docType, traceID string, ok bool) {
	docType, traceID, _, ok = classifyKnowledgeDocPath(path)
	return docType, traceID, ok
}

func classifyKnowledgeDocPath(path string) (docType, traceID string, scope knowledgeDocScope, ok bool) {
	clean := strings.Trim(strings.TrimSpace(path), "/")
	lower := strings.ToLower(clean)
	switch {
	case strings.HasPrefix(lower, "product/") || lower == "product-map.md":
		return "product", "", knowledgeDocScopeRoot, true
	case strings.HasPrefix(lower, "docs/product/") || lower == "docs/product-map.md":
		return "product", "", knowledgeDocScopeDocs, true
	case strings.HasPrefix(lower, "tech/") || lower == "tech-map.md":
		return "tech", "", knowledgeDocScopeRoot, true
	case strings.HasPrefix(lower, "docs/tech/") || lower == "docs/tech-map.md":
		return "tech", "", knowledgeDocScopeDocs, true
	case strings.HasPrefix(lower, "contracts/"):
		return "contracts", "", knowledgeDocScopeRoot, true
	case strings.HasPrefix(lower, "docs/contracts/"):
		return "contracts", "", knowledgeDocScopeDocs, true
	}
	return "", "", knowledgeDocScopeUnknown, false
}

func preferredKnowledgeDocScopes(entries []gitlab.TreeEntry) map[string]knowledgeDocScope {
	preferred := map[string]knowledgeDocScope{}
	docsFallback := map[string]bool{}
	for _, entry := range entries {
		if entry.Type != "blob" {
			continue
		}
		docType, _, scope, ok := classifyKnowledgeDocPath(strings.TrimSpace(entry.Path))
		if !ok {
			continue
		}
		if scope == knowledgeDocScopeRoot {
			preferred[docType] = knowledgeDocScopeRoot
			continue
		}
		if _, exists := preferred[docType]; !exists && scope == knowledgeDocScopeDocs {
			docsFallback[docType] = true
		}
	}
	for _, docType := range []string{"product", "tech", "contracts"} {
		if _, exists := preferred[docType]; exists {
			continue
		}
		if docsFallback[docType] {
			preferred[docType] = knowledgeDocScopeDocs
		}
	}
	return preferred
}

func preferredKnowledgeDocTypeFromPath(path string, preferred map[string]knowledgeDocScope) (docType, traceID string, ok bool) {
	docType, traceID, scope, ok := classifyKnowledgeDocPath(path)
	if !ok {
		return "", "", false
	}
	preferredScope, exists := preferred[docType]
	if !exists || preferredScope != scope {
		return "", "", false
	}
	return docType, traceID, true
}

func buildKnowledgeLiveDocument(projectID, path, docType, traceID string, content []byte, sourceCommit string) knowledgeLiveDocument {
	body := string(content)
	title, summary := extractKnowledgeTitleAndSummary(path, body)
	if title == "" {
		title = path
	}
	now := time.Now().UTC().Unix()
	return knowledgeLiveDocument{
		ID:              encodeKnowledgeDocumentID(path),
		ProjectID:       projectID,
		DocType:         docType,
		TraceID:         traceID,
		Path:            path,
		Title:           title,
		Summary:         summary,
		Tags:            []string{},
		ContentRaw:      body,
		ContentRendered: body,
		SourceCommit:    sourceCommit,
		UpdatedAt:       now,
		CreatedAt:       now,
	}
}

func encodeKnowledgeDocumentID(path string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.TrimSpace(path)))
}

func decodeKnowledgeDocumentID(id string) (string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(id))
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}

func extractKnowledgeTitleAndSummary(path, body string) (string, string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return defaultKnowledgeTitle(path), ""
	}
	lines := strings.Split(body, "\n")
	title := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			title = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			break
		}
		if trimmed != "" {
			title = trimmed
			break
		}
	}
	if title == "" {
		title = defaultKnowledgeTitle(path)
	}
	summary := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		summary = trimmed
		break
	}
	if len(summary) > 140 {
		summary = summary[:140]
	}
	return title, summary
}

func defaultKnowledgeTitle(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 {
		return path
	}
	return parts[len(parts)-1]
}
