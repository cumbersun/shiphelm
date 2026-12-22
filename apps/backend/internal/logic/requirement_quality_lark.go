package logic

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/review"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

func (l *RequirementQualityReviewLogic) larkOAuthConfig() larkopenapi.OAuthConfig {
	if l == nil || l.svcCtx == nil {
		return larkopenapi.OAuthConfig{}
	}
	conf := l.svcCtx.Config.LarkOpenAPI
	return larkopenapi.OAuthConfig{
		RedirectURL: conf.OAuthRedirectURL,
		Scopes:      conf.OAuthScopes,
	}
}

func (l *RequirementQualityReviewLogic) larkOAuthStore() *review.LarkOAuthGrantStore {
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil {
		return nil
	}
	return review.NewLarkOAuthGrantStore(l.svcCtx.MongoDB)
}

func (l *RequirementQualityReviewLogic) resolveLarkContext(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound) *review.QualityLarkContext {
	sourceURL, objType, documentID := qualityLarkIdentity(unit, currentRound)
	if sourceURL == "" && documentID == "" {
		return nil
	}
	if objType == "" {
		objType = review.QualityLarkObjDocx
	}
	return &review.QualityLarkContext{
		ObjType:        objType,
		SourceURL:      sourceURL,
		DocumentID:     documentID,
		Embeddable:     true,
		WriteSupported: true,
	}
}

func qualityLarkIdentity(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound) (sourceURL, objType, documentID string) {
	if currentRound != nil {
		meta := currentRound.AIResult.Source
		if meta.SourceURL != nil {
			sourceURL = strings.TrimSpace(*meta.SourceURL)
		}
		if meta.ObjType != nil {
			objType = strings.TrimSpace(*meta.ObjType)
		}
		if meta.SourceType == review.QualitySourceLark && strings.TrimSpace(meta.SourceID) != "" {
			documentID = strings.TrimSpace(meta.SourceID)
		}
	}
	if unit != nil && unit.WorkingArtifact != nil {
		if review.IsLarkQualityFormat(unit.WorkingArtifact.Format) {
			if objType == "" {
				objType = review.LarkObjTypeFromFormat(unit.WorkingArtifact.Format)
			}
			if documentID == "" {
				documentID = strings.TrimSpace(unit.WorkingArtifact.ArtifactID)
			}
		}
	}
	if sourceURL != "" {
		if parsed, ok := review.ParseLarkURL(sourceURL); ok {
			if objType == "" {
				objType = parsed.ObjType
			}
			if documentID == "" && parsed.ObjType != "wiki" && parsed.ObjType != "docs" {
				documentID = parsed.Token
			}
		}
	}
	return sourceURL, objType, documentID
}

func (l *RequirementQualityReviewLogic) StartLarkOAuth(reviewWorkItemID, returnPath string) (*review.QualityLarkOAuthStartResponse, error) {
	parent, unit, _, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	_ = parent
	currentRound, err := l.store.GetCurrentRound(l.ctx, unit)
	if err != nil {
		return nil, err
	}
	ctx := l.resolveLarkContext(unit, currentRound)
	if ctx == nil || !ctx.WriteSupported || strings.TrimSpace(ctx.DocumentID) == "" {
		return nil, review.NewError(409, "QUALITY_LARK_PATCH_UNSUPPORTED", "当前审查对象不支持飞书写回授权", false)
	}
	client := l.svcCtx.LarkOpenAPIClient
	oauth := l.larkOAuthConfig()
	if client == nil || !client.OAuthEnabled(oauth) {
		return nil, review.NewError(503, "QUALITY_LARK_OAUTH_UNAVAILABLE", "飞书写权限未配置，请联系管理员", false)
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil || strings.TrimSpace(actorID) == "" {
		return nil, review.NewError(401, "REVIEW_FORBIDDEN", "未登录，无法发起飞书授权", false)
	}
	store := l.larkOAuthStore()
	if store == nil {
		return nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "审查存储不可用", false)
	}
	stateID := uuid.NewString()
	state := review.LarkOAuthState{
		State:      stateID,
		UserID:     actorID,
		WorkItemID: reviewWorkItemID,
		ObjectID:   ctx.DocumentID,
		ObjType:    ctx.ObjType,
		ReturnPath: strings.TrimSpace(returnPath),
		ExpiresAt:  time.Now().UTC().Add(15 * time.Minute),
		CreatedAt:  time.Now().UTC(),
	}
	if err := store.SaveState(l.ctx, state); err != nil {
		return nil, err
	}
	authorizeURL, err := client.BuildUserAuthorizeURL(oauth, stateID)
	if err != nil {
		return nil, review.NewError(503, "QUALITY_LARK_OAUTH_UNAVAILABLE", err.Error(), false)
	}
	return &review.QualityLarkOAuthStartResponse{AuthorizeURL: authorizeURL, State: stateID}, nil
}

func (l *RequirementQualityReviewLogic) HandleLarkOAuthCallback(w http.ResponseWriter, r *http.Request, code, stateID, oauthError string) {
	frontend := strings.TrimSpace(l.svcCtx.Config.LarkOpenAPI.OAuthFrontendReturnURL)
	if frontend == "" {
		frontend = "/"
	}
	resolveFrontend := func(returnPath string) string {
		base := frontend
		returnPath = strings.TrimSpace(returnPath)
		if returnPath == "" {
			return base
		}
		if strings.HasPrefix(returnPath, "http://") || strings.HasPrefix(returnPath, "https://") {
			return returnPath
		}
		if !strings.HasPrefix(returnPath, "/") {
			return base
		}
		parsed, err := url.Parse(base)
		if err != nil {
			return returnPath
		}
		ref, err := url.Parse(returnPath)
		if err != nil {
			return base
		}
		return parsed.ResolveReference(ref).String()
	}
	redirectWith := func(returnPath string, query url.Values) {
		target := resolveFrontend(returnPath)
		parsed, err := url.Parse(target)
		if err != nil {
			http.Error(w, "invalid frontend return url", http.StatusInternalServerError)
			return
		}
		existing := parsed.Query()
		for key, values := range query {
			for _, value := range values {
				existing.Add(key, value)
			}
		}
		parsed.RawQuery = existing.Encode()
		http.Redirect(w, r, parsed.String(), http.StatusFound)
	}

	if strings.TrimSpace(oauthError) != "" {
		redirectWith("", url.Values{"lark_oauth": {"error"}, "message": {oauthError}})
		return
	}
	store := l.larkOAuthStore()
	client := l.svcCtx.LarkOpenAPIClient
	oauth := l.larkOAuthConfig()
	if store == nil || client == nil || !client.OAuthEnabled(oauth) {
		redirectWith("", url.Values{"lark_oauth": {"error"}, "message": {"oauth_unavailable"}})
		return
	}
	state, err := store.ConsumeState(l.ctx, stateID)
	if err != nil {
		redirectWith("", url.Values{"lark_oauth": {"error"}, "message": {"invalid_state"}})
		return
	}
	token, err := client.ExchangeUserCode(l.ctx, oauth, code)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[quality-review] lark oauth exchange failed: %v", err)
		redirectWith(state.ReturnPath, url.Values{"lark_oauth": {"error"}, "message": {"exchange_failed"}})
		return
	}
	grant := review.LarkOAuthGrant{
		UserID:       state.UserID,
		ObjectID:     state.ObjectID,
		ObjType:      state.ObjType,
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		Scope:        token.Scope,
		OpenID:       token.OpenID,
		ExpiresAt:    token.ExpiresAt,
	}
	if err := store.UpsertGrant(l.ctx, grant); err != nil {
		redirectWith(state.ReturnPath, url.Values{"lark_oauth": {"error"}, "message": {"store_failed"}})
		return
	}
	redirectWith(state.ReturnPath, url.Values{"lark_oauth": {"success"}, "workItemId": {state.WorkItemID}})
}

func (l *RequirementQualityReviewLogic) GetLarkAuthStatus(reviewWorkItemID string) (*review.QualityLarkAuthStatusResponse, error) {
	_, unit, _, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	currentRound, err := l.store.GetCurrentRound(l.ctx, unit)
	if err != nil {
		return nil, err
	}
	ctx := l.resolveLarkContext(unit, currentRound)
	client := l.svcCtx.LarkOpenAPIClient
	oauth := l.larkOAuthConfig()
	resp := &review.QualityLarkAuthStatusResponse{
		Configured: client != nil && client.OAuthEnabled(oauth),
	}
	if ctx != nil {
		resp.ObjType = ctx.ObjType
		resp.DocumentID = ctx.DocumentID
		resp.SourceURL = ctx.SourceURL
	}
	if ctx == nil || ctx.DocumentID == "" {
		return resp, nil
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	token, expiresAt, err := l.ensureLarkUserToken(actorID, ctx.DocumentID)
	if err != nil {
		return resp, nil
	}
	resp.Authorized = strings.TrimSpace(token) != ""
	resp.ExpiresAt = expiresAt
	return resp, nil
}

func (l *RequirementQualityReviewLogic) ensureLarkUserToken(userID, objectID string) (string, *time.Time, error) {
	store := l.larkOAuthStore()
	client := l.svcCtx.LarkOpenAPIClient
	if store == nil || client == nil {
		return "", nil, review.NewError(503, "QUALITY_LARK_OAUTH_UNAVAILABLE", "飞书写权限未配置", false)
	}
	grant, err := store.GetGrant(l.ctx, userID, objectID)
	if err != nil {
		return "", nil, err
	}
	if grant == nil || strings.TrimSpace(grant.AccessToken) == "" {
		return "", nil, review.NewError(403, "QUALITY_LARK_WRITE_AUTH_REQUIRED", "请先完成飞书写权限授权", true)
	}
	expiresAt := grant.ExpiresAt
	if time.Now().UTC().Before(grant.ExpiresAt.Add(-2 * time.Minute)) {
		return grant.AccessToken, &expiresAt, nil
	}
	if strings.TrimSpace(grant.RefreshToken) == "" {
		return "", nil, review.NewError(403, "QUALITY_LARK_WRITE_AUTH_REQUIRED", "飞书写权限已过期，请重新授权", true)
	}
	refreshed, err := client.RefreshUserToken(l.ctx, grant.RefreshToken)
	if err != nil {
		return "", nil, review.NewError(403, "QUALITY_LARK_WRITE_AUTH_REQUIRED", "飞书写权限刷新失败，请重新授权", true)
	}
	grant.AccessToken = refreshed.AccessToken
	if refreshed.RefreshToken != "" {
		grant.RefreshToken = refreshed.RefreshToken
	}
	grant.ExpiresAt = refreshed.ExpiresAt
	grant.Scope = refreshed.Scope
	if err := store.UpsertGrant(l.ctx, *grant); err != nil {
		return "", nil, err
	}
	expiresAt = grant.ExpiresAt
	return grant.AccessToken, &expiresAt, nil
}

func (l *RequirementQualityReviewLogic) ConfirmExternalEdit(reviewWorkItemID, findingID string, guard review.QualityMutationGuard) (*review.QualityReviewViewResponse, error) {
	parent, unit, source, err := l.authorizeUnit(reviewWorkItemID)
	if err != nil {
		return nil, err
	}
	if err := validateQualityGuard(unit, guard); err != nil {
		return nil, err
	}
	currentRound, err := l.requireCurrentQualityRound(unit)
	if err != nil {
		return nil, err
	}
	finding, err := pendingQualityFinding(unit, currentRound, findingID)
	if err != nil {
		return nil, err
	}
	if finding.WritePlan.Mode != review.QualityWriteManual {
		return nil, review.NewError(409, "QUALITY_WRITE_MODE_MISMATCH", "该问题不支持外部确认编辑", false)
	}
	larkCtx := l.resolveLarkContext(unit, currentRound)
	if larkCtx == nil {
		return nil, review.NewError(409, "QUALITY_LARK_PATCH_UNSUPPORTED", "当前不是飞书 PRD，请使用在线编辑", false)
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	resolution := review.QualityResolution{
		ResolutionID: review.NewID(),
		FindingID:    findingID,
		Action:       review.QualityResolutionApplied,
		Changes:      []review.QualityPatchChange{},
		ActorID:      actorID,
		CreatedAt:    time.Now().UTC(),
	}
	updated, err := l.store.AppendResolution(l.ctx, unit.UnitID, unit.CycleID, unit.CurrentRoundID, resolution)
	if err != nil {
		return nil, err
	}
	return l.qualityView(parent, source, updated, true)
}

func (l *RequirementQualityReviewLogic) executeLarkDocxWriteback(
	unit *review.QualityReviewUnit,
	current *review.QualityArtifactRef,
	finding review.QualityFinding,
	changes []review.QualityPatchChange,
	actorID string,
	larkCtx *review.QualityLarkContext,
) (*review.QualityReviewUnit, error) {
	if larkCtx == nil {
		return nil, review.NewError(409, "QUALITY_LARK_PATCH_UNSUPPORTED", "当前飞书对象类型不支持自动合并", false)
	}
	client := l.svcCtx.LarkOpenAPIClient
	if client == nil {
		return nil, review.NewError(503, "QUALITY_LARK_OAUTH_UNAVAILABLE", "飞书写权限未配置", false)
	}
	token, _, err := l.ensureLarkUserToken(actorID, larkCtx.DocumentID)
	if err != nil {
		return nil, err
	}
	for _, change := range changes {
		if change.Action != review.QualityPatchReplace {
			return nil, review.NewError(409, "QUALITY_LARK_PATCH_UNSUPPORTED", "当前仅支持段落替换写回", false)
		}
		if change.LocationIndex < 0 || change.LocationIndex >= len(finding.Locations) {
			return nil, review.NewError(400, "QUALITY_PATCH_INVALID", "定位索引无效", false)
		}
		location := finding.Locations[change.LocationIndex]
		blockID := ""
		if location.BlockID != nil {
			blockID = strings.TrimSpace(*location.BlockID)
		}
		if blockID == "" {
			return nil, review.NewError(409, "QUALITY_LARK_BLOCK_NOT_FOUND", "缺少 blockId，无法写回飞书", false)
		}
		currentText, err := client.GetDocxBlockText(l.ctx, token, larkCtx.DocumentID, blockID)
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[quality-review] lark get block failed: %v", err)
			return nil, review.NewError(502, "QUALITY_LARK_API", "读取飞书文档块失败，请重试", true)
		}
		if strings.TrimSpace(change.ExpectedTargetText) != "" && strings.TrimSpace(currentText) != strings.TrimSpace(change.ExpectedTargetText) {
			return nil, review.NewError(409, "QUALITY_LARK_REVISION_STALE", "飞书文档内容已变化，请刷新后重评", true)
		}
		newContent := ""
		if change.NewContent != nil {
			newContent = *change.NewContent
		}
		if err := client.PatchDocxBlockText(l.ctx, token, larkCtx.DocumentID, blockID, newContent); err != nil {
			logx.WithContext(l.ctx).Errorf("[quality-review] lark patch block failed: %v", err)
			return nil, review.NewError(502, "QUALITY_LARK_API", "写入飞书文档失败，请重试", true)
		}
	}

	now := time.Now().UTC()
	operation := review.QualityWritebackOperation{
		OperationID: review.NewID(), FindingID: finding.ID, CycleID: unit.CycleID, RoundID: unit.CurrentRoundID,
		Stage: review.QualityWritebackPrepared, ExpectedArtifact: *current, Changes: nonNilQualityChanges(changes),
		TargetLark: &review.QualityLarkWriteTarget{
			ObjType: larkCtx.ObjType, ObjectID: larkCtx.DocumentID,
			LocationKey: firstLarkLocationKey(finding, changes),
		},
		Resolution: review.QualityResolution{
			ResolutionID: review.NewID(), FindingID: finding.ID, Action: review.QualityResolutionApplied,
			Changes: nonNilQualityChanges(changes), ActorID: actorID, CreatedAt: now, Artifact: current,
		},
		CreatedAt: now, UpdatedAt: now,
	}
	if _, err := l.store.PrepareWriteback(l.ctx, unit.UnitID, unit.CycleID, unit.CurrentRoundID, operation); err != nil {
		return nil, err
	}
	if _, err := l.store.RecordWritebackArtifact(l.ctx, unit.UnitID, unit.CycleID, operation.OperationID, *current); err != nil {
		return nil, err
	}
	return l.store.CompletePreparedWriteback(l.ctx, unit.UnitID, unit.CycleID, operation.OperationID)
}

func firstLarkLocationKey(finding review.QualityFinding, changes []review.QualityPatchChange) string {
	for _, change := range changes {
		if change.LocationIndex < 0 || change.LocationIndex >= len(finding.Locations) {
			continue
		}
		location := finding.Locations[change.LocationIndex]
		if location.BlockID != nil && strings.TrimSpace(*location.BlockID) != "" {
			return strings.TrimSpace(*location.BlockID)
		}
	}
	return ""
}

func qualityUsesLarkWriteback(unit *review.QualityReviewUnit, currentRound *review.QualityReviewRound, finding review.QualityFinding) bool {
	if currentRound != nil && currentRound.AIResult.Source.SourceType == review.QualitySourceLark {
		return true
	}
	if unit != nil && unit.WorkingArtifact != nil && review.IsLarkQualityFormat(unit.WorkingArtifact.Format) {
		return true
	}
	for _, change := range finding.WritePlan.Changes {
		if strings.HasPrefix(strings.ToLower(change.ContentFormat), "lark_") {
			return true
		}
	}
	return false
}
