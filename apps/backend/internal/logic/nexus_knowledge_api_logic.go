package logic

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/golang-jwt/jwt/v5"
	"github.com/zeromicro/go-zero/core/logx"
)

var (
	ErrNexusKnowledgeProjectIDRequired = errors.New("project id is required")
	ErrNexusMappingRepoMissing         = errors.New("nexus mapping repository is not configured")
	ErrNexusClientMissing              = errors.New("nexus client is not configured")
	ErrNexusMappingWikiIDRequired      = errors.New("wikiId is required")
	ErrNexusDocumentPathRequired       = errors.New("document path is required")
	ErrNexusDisplayNameRequired        = errors.New("displayName is required")
	ErrNexusClassificationUnsupported  = errors.New("only Business wiki classification is supported")
	ErrNexusMaterialsRequired          = errors.New("materials are required")
	ErrNexusPermissionUsersRequired    = errors.New("permission users are required")
	ErrNexusPermissionBusinessRequired = errors.New("businessIds is required")
	ErrNexusBusinessLinesRequired      = errors.New("businessIds is required for standalone wiki creation")
	ErrNexusUsersModelMissing          = errors.New("users model is not configured")
	ErrNexusWikiDeleteScopeMissing     = errors.New("nexus api token missing scope: wiki:delete")
)

type NexusKnowledgeAPILogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewNexusKnowledgeAPILogic(ctx context.Context, svcCtx *svc.ServiceContext) *NexusKnowledgeAPILogic {
	return &NexusKnowledgeAPILogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *NexusKnowledgeAPILogic) ListNexusWikis(wikiType string) ([]types.NexusWikiData, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	resp, err := l.svcCtx.NexusClient.ListWikis(l.ctx, wikiType)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return []types.NexusWikiData{}, nil
	}
	wikiIDs := make([]string, 0, len(resp.Items))
	for _, item := range resp.Items {
		wikiIDs = append(wikiIDs, strings.TrimSpace(item.ID))
	}
	// 业务线可见性过滤是可选的:DB 不可用时跳过过滤(保持旧行为),
	// 避免在测试桩 / 早期启动阶段把整个端点搞挂。
	var builder *nexusWikiVisibilityBuilder
	if l.svcCtx.DefaultDB != nil {
		var err error
		builder, err = newNexusWikiVisibilityBuilder(l.ctx, l.svcCtx)
		if err != nil {
			return nil, err
		}
		if err := builder.loadForWikis(l.ctx, wikiIDs); err != nil {
			return nil, err
		}
	}
	out := make([]types.NexusWikiData, 0, len(resp.Items))
	for _, item := range resp.Items {
		wikiID := strings.TrimSpace(item.ID)
		if builder != nil && !builder.visibleToCaller(wikiID) {
			continue
		}
		data := types.NexusWikiData{
			ID:          wikiID,
			Name:        strings.TrimSpace(item.Name),
			Description: strings.TrimSpace(item.Description),
		}
		if builder != nil {
			data.BusinessIDs = builder.businessIDsFor(wikiID)
			data.BusinessLines = convertBusinessLinesToData(builder.businessLinesFor(wikiID))
		}
		if data.BusinessIDs == nil {
			data.BusinessIDs = []string{}
		}
		if data.BusinessLines == nil {
			data.BusinessLines = []types.NexusBusinessRef{}
		}
		out = append(out, data)
	}
	return out, nil
}

func (l *NexusKnowledgeAPILogic) ListNexusDocuments(wikiID string, prefix string, limit int) (*types.NexusDocumentListData, error) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	if err := l.requireWikiReadAccess(wikiID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 500
	}
	resp, err := l.svcCtx.NexusClient.ListDocuments(l.ctx, wikiID, prefix, limit)
	if err != nil {
		return nil, err
	}
	out := &types.NexusDocumentListData{Items: []types.NexusDocumentSummaryData{}}
	if resp == nil {
		return out, nil
	}
	out.Items = make([]types.NexusDocumentSummaryData, 0, len(resp.Items))
	for _, item := range resp.Items {
		out.Items = append(out.Items, types.NexusDocumentSummaryData{
			ID:        strings.TrimSpace(item.ID),
			Title:     strings.TrimSpace(item.Title),
			Path:      strings.TrimSpace(item.Path),
			Summary:   strings.TrimSpace(item.Summary),
			UpdatedAt: strings.TrimSpace(item.UpdatedAt),
		})
	}
	return out, nil
}

func (l *NexusKnowledgeAPILogic) ReadNexusDocument(wikiID string, docPath string) (*types.NexusDocumentData, error) {
	wikiID = strings.TrimSpace(wikiID)
	docPath = strings.Trim(strings.TrimSpace(docPath), "/")
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	if docPath == "" {
		return nil, ErrNexusDocumentPathRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	if err := l.requireWikiReadAccess(wikiID); err != nil {
		return nil, err
	}
	doc, err := l.svcCtx.NexusClient.ReadDocument(l.ctx, wikiID, docPath)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return &types.NexusDocumentData{Path: docPath}, nil
	}
	return &types.NexusDocumentData{
		ID:              strings.TrimSpace(doc.ID),
		Title:           strings.TrimSpace(doc.Title),
		Path:            strings.TrimSpace(doc.Path),
		ContentRaw:      doc.ContentRaw,
		ContentRendered: doc.ContentRendered,
		UpdatedAt:       strings.TrimSpace(doc.UpdatedAt),
	}, nil
}

func (l *NexusKnowledgeAPILogic) ReadNexusContextDocument(wikiID string) (*types.NexusContextDocumentData, error) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	if err := l.requireWikiReadAccess(wikiID); err != nil {
		return nil, err
	}
	doc, err := l.svcCtx.NexusClient.ReadContextDocument(l.ctx, wikiID)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return &types.NexusContextDocumentData{WikiID: wikiID, Status: "empty"}, nil
	}
	return &types.NexusContextDocumentData{
		WikiID:    firstNonEmpty(strings.TrimSpace(doc.WikiID), wikiID),
		Status:    strings.TrimSpace(doc.Status),
		State:     strings.TrimSpace(doc.State),
		Document:  doc.Document,
		UpdatedAt: strings.TrimSpace(doc.UpdatedAt),
	}, nil
}

func (l *NexusKnowledgeAPILogic) CreateNexusWiki(req *types.CreateNexusWikiReq) (*types.CreateNexusWikiRespData, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	displayName := ""
	classification := ""
	var businessIDs []string
	if req != nil {
		displayName = strings.TrimSpace(req.DisplayName)
		classification = strings.TrimSpace(req.Classification)
		businessIDs = dedupeStrings(req.BusinessIDs)
	}
	if displayName == "" {
		return nil, ErrNexusDisplayNameRequired
	}
	if classification == "" {
		classification = "Business"
	}
	if classification != "Business" {
		return nil, ErrNexusClassificationUnsupported
	}
	resp, err := l.svcCtx.NexusClient.CreateWiki(l.ctx, nexus.CreateWikiRequest{DisplayName: displayName, Classification: classification})
	if err != nil {
		return nil, err
	}
	wikiID := ""
	if resp != nil {
		wikiID = strings.TrimSpace(firstNonEmpty(resp.ID, resp.WikiID))
	}
	if wikiID != "" && len(businessIDs) > 0 && l.svcCtx.KnowledgeMappingRepo != nil {
		if err := l.svcCtx.KnowledgeMappingRepo.UpsertStandaloneWikiVisibility(l.ctx, wikiID, businessIDs); err != nil {
			l.Logger.Errorf("upsert standalone wiki visibility failed wiki=%s: %v", wikiID, err)
		}
	}
	if resp == nil {
		return &types.CreateNexusWikiRespData{DisplayName: displayName, Classification: classification}, nil
	}
	return &types.CreateNexusWikiRespData{
		ID:             wikiID,
		DisplayName:    firstNonEmpty(strings.TrimSpace(resp.DisplayName), strings.TrimSpace(resp.Name), displayName),
		Classification: firstNonEmpty(strings.TrimSpace(resp.Classification), classification),
	}, nil
}

func (l *NexusKnowledgeAPILogic) DeleteNexusWiki(wikiID string) error {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return ErrNexusMappingWikiIDRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return ErrNexusClientMissing
	}
	if err := l.svcCtx.NexusClient.DeleteWiki(l.ctx, wikiID); err != nil {
		return mapNexusWikiDeleteError(err)
	}
	if l.svcCtx.KnowledgeMappingRepo != nil {
		if err := l.svcCtx.KnowledgeMappingRepo.DeleteWikiMappings(l.ctx, wikiID); err != nil {
			return err
		}
	}
	return nil
}

// requireWikiReadAccess 是 ReadNexusDocument / ListNexusDocuments / ListNexusWikiUsers 的统一入口。
// admin 直接放行;否则要求 wiki 至少有一个业务线与 caller 的业务线相交。
func (l *NexusKnowledgeAPILogic) requireWikiReadAccess(wikiID string) error {
	if l == nil || l.svcCtx == nil {
		return ErrNexusClientMissing
	}
	if l.svcCtx.DefaultDB == nil {
		return ErrNexusWikiVisibilityMissingDB
	}
	resolver := &nexusWikiBusinessIDResolver{db: l.svcCtx.DefaultDB, mappingRepo: l.svcCtx.KnowledgeMappingRepo}
	return RequireWikiReadAccess(l.ctx, wikiID, resolver)
}

func (l *NexusKnowledgeAPILogic) UploadNexusMaterials(wikiID string, req *types.UploadNexusMaterialsReq) (*types.UploadNexusMaterialsRespData, error) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	if req == nil || len(req.Items) == 0 {
		return nil, ErrNexusMaterialsRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	items := make([]nexus.MaterialItem, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, nexus.MaterialItem{
			URL:   strings.TrimSpace(item.URL),
			Title: strings.TrimSpace(item.Title),
			Slug:  strings.TrimSpace(item.Slug),
		})
	}
	resp, err := l.svcCtx.NexusClient.UploadMaterials(l.ctx, wikiID, nexus.UploadMaterialsRequest{Items: items})
	if err != nil {
		return nil, err
	}
	return materialUploadResponseToData(resp), nil
}

func (l *NexusKnowledgeAPILogic) UploadNexusMaterialFiles(wikiID string, files []nexus.FilePart, itemsJSON string) (*types.UploadNexusMaterialsRespData, error) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	if len(files) == 0 {
		return nil, ErrNexusMaterialsRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	resp, err := l.svcCtx.NexusClient.UploadMaterialFiles(l.ctx, wikiID, files, itemsJSON)
	if err != nil {
		return nil, err
	}
	return materialUploadResponseToData(resp), nil
}

func (l *NexusKnowledgeAPILogic) GrantNexusWikiUsers(wikiID string, req *types.GrantNexusWikiUsersReq) error {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return ErrNexusMappingWikiIDRequired
	}
	if req == nil || (strings.TrimSpace(req.Identity) == "" && len(req.Users) == 0) {
		return ErrNexusPermissionUsersRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return ErrNexusClientMissing
	}
	if err := l.requireWikiReadAccess(wikiID); err != nil {
		return err
	}
	grantReq, err := resolveNexusGrantRequest(l.ctx, l.svcCtx.UsersModel, req)
	if err != nil {
		return err
	}
	return l.svcCtx.NexusClient.GrantWikiUserPermissions(l.ctx, wikiID, grantReq)
}

func (l *NexusKnowledgeAPILogic) GrantNexusWikiBusinessLines(wikiID string, req *types.GrantNexusWikiBusinessLinesReq) (*types.GrantNexusWikiBusinessLinesRespData, error) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	if req == nil || len(dedupeStrings(req.BusinessIDs)) == 0 {
		return nil, ErrNexusPermissionBusinessRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	if l.svcCtx.KnowledgeBaseIdentityRepo == nil {
		return nil, ErrNexusUsersModelMissing
	}
	if err := l.requireWikiReadAccess(wikiID); err != nil {
		return nil, err
	}
	users, err := buildNexusBusinessLineGrantUsers(l.ctx, l.svcCtx.KnowledgeBaseIdentityRepo, req.BusinessIDs, req.Permission)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return &types.GrantNexusWikiBusinessLinesRespData{GrantedCount: 0}, nil
	}
	if err := l.svcCtx.NexusClient.GrantWikiUserPermissions(l.ctx, wikiID, nexus.GrantWikiUserPermissionsRequest{Users: users}); err != nil {
		return nil, err
	}
	return &types.GrantNexusWikiBusinessLinesRespData{GrantedCount: len(users)}, nil
}

func buildNexusBusinessLineGrantUsers(ctx context.Context, identities repo.KnowledgeBasePermissionIdentityRepository, businessIDs []string, permission string) ([]nexus.GrantWikiUserPermissionRequest, error) {
	if identities == nil {
		return nil, ErrNexusUsersModelMissing
	}
	permission = strings.TrimSpace(permission)
	if permission == "" {
		permission = "Write"
	}
	emails := make([]string, 0)
	for _, businessID := range dedupeStrings(businessIDs) {
		items, err := identities.ListBusinessUserEmails(ctx, businessID)
		if err != nil {
			return nil, err
		}
		emails = append(emails, items...)
	}
	emails = dedupeProjectEmails(emails)
	users := make([]nexus.GrantWikiUserPermissionRequest, 0, len(emails))
	for _, email := range emails {
		users = append(users, nexus.GrantWikiUserPermissionRequest{
			Identity:   email,
			Permission: permission,
		})
	}
	return users, nil
}

func (l *NexusKnowledgeAPILogic) SearchNexusUsers(q string, limit int) (*types.NexusUserListData, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return nil, ErrNexusUsersModelMissing
	}
	return searchLocalNexusUsers(l.ctx, l.svcCtx.UsersModel, q, limit)
}

func (l *NexusKnowledgeAPILogic) ListNexusWikiUsers(wikiID string) (*types.NexusWikiUsersData, error) {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	if err := l.requireWikiReadAccess(wikiID); err != nil {
		return nil, err
	}
	resp, err := l.svcCtx.NexusClient.ListWikiUsers(l.ctx, wikiID)
	if err != nil {
		return nil, err
	}
	out := &types.NexusWikiUsersData{WikiID: wikiID, Users: []types.NexusWikiPermissionUserData{}}
	if resp == nil {
		return out, nil
	}
	if strings.TrimSpace(resp.WikiID) != "" {
		out.WikiID = strings.TrimSpace(resp.WikiID)
	}
	out.Users = make([]types.NexusWikiPermissionUserData, 0, len(resp.Users))

	// 收集 identity/email 用于批量查询本地用户头像
	// Nexus 存的是 nexusEmailFromUserKey(userKey) 处理后的 email 格式(小写+@gate.me后缀)，
	// 需要同时尝试原始值和去掉 @gate.me 后缀的版本匹配本地 user_key。
	localKeys := make([]string, 0, len(resp.Users)*3)
	seenKeys := make(map[string]struct{}, len(resp.Users)*3)
	addKey := func(k string) {
		k = strings.TrimSpace(k)
		if k == "" {
			return
		}
		if _, ok := seenKeys[k]; ok {
			return
		}
		seenKeys[k] = struct{}{}
		localKeys = append(localKeys, k)
	}
	for _, user := range resp.Users {
		addKey(user.Identity)
		addKey(user.Email)
		// 去掉 @gate.me 后缀尝试匹配原始 user_key
		if stripped := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(user.Identity)), "@gate.me"); stripped != "" {
			addKey(stripped)
		}
		if stripped := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(user.Email)), "@gate.me"); stripped != "" {
			addKey(stripped)
		}
	}

	// 批量查询本地用户头像
	avatarByKey := make(map[string]string, len(localKeys))
	if len(localKeys) > 0 && l.svcCtx.UsersModel != nil {
		if localUsers, err := l.svcCtx.UsersModel.FindByUserKeys(l.ctx, localKeys); err == nil {
			for _, u := range localUsers {
				avatar := strings.TrimSpace(u.AvatarURL.String)
				if avatar == "" {
					continue
				}
				key := strings.TrimSpace(u.UserKey)
				avatarByKey[key] = avatar
				avatarByKey[strings.ToLower(key)] = avatar
			}
		}
	}

	for _, user := range resp.Users {
		if !shouldDisplayNexusWikiPermissionUser(user) {
			continue
		}
		avatarURL := strings.TrimSpace(user.AvatarURL)
		if avatarURL == "" {
			for _, candidate := range []string{
				strings.TrimSpace(user.Identity),
				strings.ToLower(strings.TrimSpace(user.Identity)),
				strings.TrimSuffix(strings.ToLower(strings.TrimSpace(user.Identity)), "@gate.me"),
				strings.TrimSpace(user.Email),
				strings.ToLower(strings.TrimSpace(user.Email)),
				strings.TrimSuffix(strings.ToLower(strings.TrimSpace(user.Email)), "@gate.me"),
			} {
				if avatar, ok := avatarByKey[candidate]; ok && avatar != "" {
					avatarURL = avatar
					break
				}
			}
		}
		out.Users = append(out.Users, types.NexusWikiPermissionUserData{
			Identity:    strings.TrimSpace(user.Identity),
			Email:       strings.TrimSpace(user.Email),
			DisplayName: strings.TrimSpace(user.DisplayName),
			AvatarURL:   avatarURL,
			Status:      strings.TrimSpace(user.Status),
			Permission:  strings.TrimSpace(user.Permission),
			GrantedAt:   strings.TrimSpace(user.GrantedAt),
		})
	}
	return out, nil
}

func shouldDisplayNexusWikiPermissionUser(user nexus.WikiUser) bool {
	values := []string{user.Identity, user.Email, user.DisplayName}
	for _, value := range values {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(value)), "api:") {
			return false
		}
	}
	return true
}

func mapNexusWikiDeleteError(err error) error {
	if isNexusMissingScope(err, "wiki:delete") {
		return ErrNexusWikiDeleteScopeMissing
	}
	return err
}

func isNexusMissingScope(err error, scope string) bool {
	var nexusErr *nexus.Error
	if !errors.As(err, &nexusErr) || nexusErr.StatusCode != http.StatusForbidden {
		return false
	}
	body := strings.ToLower(nexusErr.Body)
	scope = strings.ToLower(strings.TrimSpace(scope))
	return strings.Contains(body, "scope-denied") && strings.Contains(body, scope)
}

func (l *NexusKnowledgeAPILogic) GetProjectNexusMapping(projectID string) (*types.NexusMappingData, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, ErrNexusKnowledgeProjectIDRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.KnowledgeMappingRepo == nil {
		return nil, ErrNexusMappingRepoMissing
	}
	rec, err := l.svcCtx.KnowledgeMappingRepo.GetProjectDefault(l.ctx, projectID)
	if err != nil {
		if errors.Is(err, repo.ErrKnowledgeMappingNotFound) {
			return &types.NexusMappingData{
				ProjectID:       projectID,
				RetrievalPolicy: map[string]any{},
				MaterialPolicy:  map[string]any{},
				Enabled:         false,
			}, nil
		}
		return nil, err
	}
	rec, err = l.repairProjectNexusMappingIfMissing(projectID, rec)
	if err != nil {
		return nil, err
	}
	out := knowledgeMappingRecordToData(rec)
	return &out, nil
}

func (l *NexusKnowledgeAPILogic) repairProjectNexusMappingIfMissing(projectID string, rec repo.KnowledgeMappingRecord) (repo.KnowledgeMappingRecord, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil || l.svcCtx.KnowledgeMappingRepo == nil {
		return rec, nil
	}
	if !rec.Enabled || strings.TrimSpace(rec.WikiID) == "" {
		return rec, nil
	}
	if _, err := l.svcCtx.NexusClient.ListDocuments(l.ctx, rec.WikiID, "", 1); err == nil || !isNexusStatus(err, http.StatusNotFound) {
		return rec, nil
	}
	displayName := firstNonEmpty(strings.TrimSpace(rec.WikiName), l.projectNameForNexusRepair(projectID), strings.TrimSpace(projectID))
	resp, err := createVerifiedNexusWiki(l.ctx, l.svcCtx.NexusClient, displayName)
	if err != nil {
		return repo.KnowledgeMappingRecord{}, err
	}
	if resp == nil || strings.TrimSpace(firstNonEmpty(resp.ID, resp.WikiID)) == "" {
		return repo.KnowledgeMappingRecord{}, fmt.Errorf("nexus wiki id is empty")
	}
	wikiID := strings.TrimSpace(firstNonEmpty(resp.ID, resp.WikiID))
	wikiName := firstNonEmpty(strings.TrimSpace(resp.DisplayName), strings.TrimSpace(resp.Name), strings.TrimSpace(rec.WikiName), displayName)
	return l.svcCtx.KnowledgeMappingRepo.UpsertProjectDefault(l.ctx, repo.KnowledgeMappingRecord{
		ProjectID:       projectID,
		WikiID:          wikiID,
		WikiName:        wikiName,
		RetrievalPolicy: ensureJSONMap(rec.RetrievalPolicy),
		MaterialPolicy:  ensureJSONMap(rec.MaterialPolicy),
		Enabled:         true,
	})
}

func (l *NexusKnowledgeAPILogic) projectNameForNexusRepair(projectID string) string {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return ""
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, strings.TrimSpace(projectID))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(project.Name)
}

func (l *NexusKnowledgeAPILogic) PatchProjectNexusMapping(projectID string, req *types.PatchProjectNexusMappingReq) (*types.NexusMappingData, error) {
	// 权限校验：仅管理员可修改项目知识库映射
	if l == nil || l.ctx == nil {
		return nil, fmt.Errorf("logic context not initialized")
	}
	if !IsAdminFromCtx(l.ctx) {
		return nil, ErrPermNexusMapping
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, ErrNexusKnowledgeProjectIDRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.KnowledgeMappingRepo == nil {
		return nil, ErrNexusMappingRepoMissing
	}
	wikiID := ""
	if req != nil {
		wikiID = strings.TrimSpace(req.WikiID)
	}
	if wikiID == "" {
		return nil, ErrNexusMappingWikiIDRequired
	}
	rec := repo.KnowledgeMappingRecord{
		ProjectID:       projectID,
		WikiID:          wikiID,
		Enabled:         true,
		RetrievalPolicy: map[string]any{},
		MaterialPolicy:  map[string]any{},
	}
	if req != nil {
		rec.WikiName = strings.TrimSpace(req.WikiName)
		rec.Enabled = req.Enabled
		rec.RetrievalPolicy = ensureJSONMap(req.RetrievalPolicy)
		rec.MaterialPolicy = ensureJSONMap(req.MaterialPolicy)
	}
	updated, err := l.svcCtx.KnowledgeMappingRepo.UpsertProjectDefault(l.ctx, rec)
	if err != nil {
		return nil, err
	}
	out := knowledgeMappingRecordToData(updated)
	return &out, nil
}

func knowledgeMappingRecordToData(rec repo.KnowledgeMappingRecord) types.NexusMappingData {
	return types.NexusMappingData{
		ID:              rec.ID,
		ProjectID:       rec.ProjectID,
		WikiID:          rec.WikiID,
		WikiName:        rec.WikiName,
		RetrievalPolicy: ensureJSONMap(rec.RetrievalPolicy),
		MaterialPolicy:  ensureJSONMap(rec.MaterialPolicy),
		Enabled:         rec.Enabled,
		UpdatedAt:       rec.UpdatedAt.UTC().Unix(),
	}
}

func ensureJSONMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func materialUploadResponseToData(resp *nexus.UploadMaterialsResponse) *types.UploadNexusMaterialsRespData {
	if resp == nil {
		return &types.UploadNexusMaterialsRespData{Items: []types.NexusMaterialUploadItemData{}}
	}
	items := make([]types.NexusMaterialUploadItemData, 0, len(resp.Items))
	for _, item := range resp.Items {
		items = append(items, types.NexusMaterialUploadItemData{
			Index:  item.Index,
			Status: strings.TrimSpace(item.Status),
			Result: item.Result,
			Error:  item.Error,
		})
	}
	return &types.UploadNexusMaterialsRespData{
		WikiID:    strings.TrimSpace(resp.WikiID),
		Total:     resp.Total,
		Succeeded: resp.Succeeded,
		Failed:    resp.Failed,
		Items:     items,
	}
}

var (
	ErrCLILoginConfigMissing = errors.New("nexus cli-login config is missing (kid/audience/privateKey)")
	ErrCLILoginUserNotFound  = errors.New("current user not found")
)

// NexusCLILoginTokenResp is the response payload for the CLI login token endpoint.
type NexusCLILoginTokenResp struct {
	Email      string `json:"email"`
	LoginToken string `json:"loginToken"`
	ExpiresAt  int64  `json:"expiresAt"`  // Unix 秒级时间戳，与 JWT exp claim 一致。
	TTLSeconds int    `json:"ttlSeconds"` // token 有效时长（秒），方便客户端展示倒计时。
}

// GenerateCLILoginToken 为当前登录用户签发一个短期 RS256 JWT，用于 Nexus CLI 免密登录。
// userID 由 auth middleware 注入到 context 中（ctxkey.UserIDKey）。
func (l *NexusKnowledgeAPILogic) GenerateCLILoginToken(userID string) (*NexusCLILoginTokenResp, error) {
	if l == nil || l.svcCtx == nil {
		return nil, ErrCLILoginConfigMissing
	}

	cfg := l.svcCtx.Conf().Nexus.CLILogin
	if cfg.KID == "" || cfg.Audience == "" || cfg.PrivateKey == "" {
		return nil, ErrCLILoginConfigMissing
	}

	// 1. 查询当前用户，取 user_key 拼邮箱。
	row, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("find user %s: %w", userID, err)
	}
	if row == nil || row.UserKey == "" {
		return nil, ErrCLILoginUserNotFound
	}

	emailSuffix := cfg.EmailSuffix
	if emailSuffix == "" {
		emailSuffix = "@gate.me"
	}
	email := strings.ToLower(row.UserKey) + emailSuffix

	// 2. 签发 RS256 JWT。
	token, expiresAt, ttlSeconds, err := signNexusCLILoginJWT(cfg, email)
	if err != nil {
		return nil, fmt.Errorf("sign cli-login jwt: %w", err)
	}

	return &NexusCLILoginTokenResp{
		Email:      email,
		LoginToken: token,
		ExpiresAt:  expiresAt,
		TTLSeconds: ttlSeconds,
	}, nil
}

// signNexusCLILoginJWT 使用 RS256 算法签发 Nexus CLI 登录 JWT。
// 每次调用都生成新的随机 nonce，防止重放攻击。
// 返回值：signedToken、过期 Unix 时间戳、TTL 秒数。
func signNexusCLILoginJWT(cfg config.NexusCLILoginConf, email string) (string, int64, int, error) {
	ttl := cfg.TTLSeconds
	if ttl <= 0 {
		ttl = 604800 // 7 days
	}
	issuer := cfg.Issuer
	if issuer == "" {
		issuer = "codrive"
	}

	now := time.Now()

	// 生成 16 字节随机 nonce（base64url 编码）。
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return "", 0, 0, fmt.Errorf("generate nonce: %w", err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)

	// 解析 PEM 私钥。
	// normalizePEMPrivateKey 处理三种配置来源的格式差异：
	//   1. YAML block scalar（本地 aicp-local.yaml）：换行正常。
	//   2. Nacos JSON：换行符可能被序列化为字面量 "\n"（两个字符）。
	//   3. YAML 双引号多行（旧写法）：换行被折叠为空格，base64 行结构损坏。
	pemKey := normalizePEMPrivateKey(cfg.PrivateKey)
	privateKey, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(pemKey))
	if err != nil {
		return "", 0, 0, fmt.Errorf("parse private key: %w", err)
	}

	expiresAt := now.Add(time.Duration(ttl) * time.Second)

	// 构建 Claims（包含 Nexus 要求的自定义字段）。
	// 注意：外层 Audience string 会覆盖 RegisteredClaims.Audience 的序列化，
	// 使 JWT payload 中 "aud" 输出为字符串而非数组（Nexus 服务端要求）。
	claims := nexusCLILoginClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
		Audience: cfg.Audience,
		Email:    email,
		Nonce:    nonce,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = cfg.KID

	signed, err := token.SignedString(privateKey)
	if err != nil {
		return "", 0, 0, fmt.Errorf("sign jwt: %w", err)
	}

	return signed, expiresAt.Unix(), ttl, nil
}

// normalizePEMPrivateKey 对来自不同配置源的 PEM 私钥做格式归一化。
//
// 处理场景：
//   - Nacos JSON：换行符被序列化为字面量 "\n"（两个字符 \ 和 n）。
//   - YAML 双引号多行（旧写法）：YAML line folding 把换行折叠为空格，
//     导致 PEM base64 行结构损坏。
//   - YAML block scalar（推荐写法）：格式正确，直接通过。
func normalizePEMPrivateKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return s
	}

	// 1. 还原被转义的字面量 "\n"（常见于 JSON / Nacos 配置）。
	s = strings.ReplaceAll(s, `\n`, "\n")

	// 2. 尝试直接解析；成功则原样返回。
	if block, _ := pem.Decode([]byte(s)); block != nil {
		return s
	}

	// 3. 解析失败：提取 BEGIN/END 之间的 base64 内容，
	//    去除所有空白字符（空格、换行、制表符），按 64 字符重新分行。
	beginMarker := "-----BEGIN PRIVATE KEY-----"
	endMarker := "-----END PRIVATE KEY-----"
	beginIdx := strings.Index(s, beginMarker)
	endIdx := strings.LastIndex(s, endMarker)
	if beginIdx < 0 || endIdx <= beginIdx {
		// 无法识别 PEM 结构，返回清理后的原始字符串让调用方报错。
		return s
	}

	b64 := s[beginIdx+len(beginMarker) : endIdx]
	var cleaned strings.Builder
	cleaned.Grow(len(b64))
	for _, r := range b64 {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			cleaned.WriteRune(r)
		}
	}
	raw64 := cleaned.String()

	var out strings.Builder
	out.WriteString(beginMarker)
	out.WriteByte('\n')
	for i := 0; i < len(raw64); i += 64 {
		end := i + 64
		if end > len(raw64) {
			end = len(raw64)
		}
		out.WriteString(raw64[i:end])
		out.WriteByte('\n')
	}
	out.WriteString(endMarker)
	out.WriteByte('\n')
	return out.String()
}

// nexusCLILoginClaims 扩展 RegisteredClaims，加入 Nexus CLI 登录所需的 email 和 nonce。
// Audience 用 string 覆盖 RegisteredClaims.Audience（jwt.ClaimStrings，固定序列化为数组），
// 以满足 Nexus 服务端对 aud 必须为单字符串的校验要求。
type nexusCLILoginClaims struct {
	jwt.RegisteredClaims
	Audience string `json:"aud"`
	Email    string `json:"email"`
	Nonce    string `json:"nonce"`
}

func convertBusinessLinesToData(items []typesBusinessLine) []types.NexusBusinessRef {
	if len(items) == 0 {
		return []types.NexusBusinessRef{}
	}
	out := make([]types.NexusBusinessRef, 0, len(items))
	for _, item := range items {
		out = append(out, types.NexusBusinessRef{
			ID:   item.ID,
			Name: item.Name,
		})
	}
	return out
}
