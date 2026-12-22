package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

// 评审状态机（§5.4，批次二 A）。
// 决议（2026-10-21）：默认 pass_rule=OWNER_DECIDE；通过/关闭权 = 集合创建人 或 关联需求 QC 角色
// （BASELINE 无关联需求回落业务线负责人=空间 Owner）；REQUIRED_ALL 为发起时可选配置。

// md 集合的评审结论也记在 case_reviews（已关闭行，scope.kind = markdown，见 CaseMarkdownReview），但不是一场结构化评审：
// 结构化评审的列表与按 id 读写都用这个条件排除它。结构化评审的 scope 没有 kind 键，比较须空值安全（<> 会把它们一并滤掉）。
const caseReviewStructuredOnly = `scope->>'kind' is distinct from 'markdown'`

// newCaseEngine 带评审失效复核钩子的提交引擎（全部写路径统一经此构造）。
func newCaseEngine(svcCtx *svc.ServiceContext) *CaseCommitEngine {
	return &CaseCommitEngine{DB: svcCtx.DefaultDB, Invalidation: func(tx *gorm.DB, setID string, touched []string) error {
		return caseReviewInvalidation(tx, setID, touched)
	}}
}

// caseReviewInvalidation 失效复核（commit 事务内，§5.4）：
// 触及用例 ∈ OPEN 评审范围 且 存在未失效 PASS 且 当前哈希 ≠ 锚定哈希 → 标记失效、回退参与人进度；
// 物化列按新状态重算。
func caseReviewInvalidation(tx *gorm.DB, setID string, touched []string) error {
	if len(touched) == 0 {
		return nil
	}
	var review repo.CaseReviewRow
	err := tx.Where("set_id = ? and status = 'OPEN'", setID).First(&review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return caseRecomputeEffectiveWith(tx, setID, touched, nil)
	}
	if err != nil {
		return err
	}
	// 范围内触及的用例。
	var scoped []string
	if err := tx.Raw(`select case_id from case_review_scope_items
		where review_id = ? and case_id in ?`, review.ID, touched).Scan(&scoped).Error; err != nil {
		return err
	}
	for _, caseID := range scoped {
		var cur repo.CaseRow
		if err := tx.Where("id = ?", caseID).First(&cur).Error; err != nil {
			continue // 删除类 commit：行可能已软删，交给重算
		}
		// 使锚定哈希 ≠ 当前哈希的未失效 PASS 失效（按需归一：V1 期两侧同版，直接比较）。
		res := tx.Exec(`update case_review_marks set invalidated = true,
			invalidated_by_case_version = ?, updated_at = now()
			where review_id = ? and case_id = ? and mark = 'PASS' and invalidated = false
			and anchored_content_hash <> ?`, cur.Version, review.ID, caseID, cur.ContentHash)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			// 负责范围含该用例的 DONE 参与人回退 IN_PROGRESS（§5.4 失效回退）。
			if err := tx.Exec(`update case_review_participants set progress = 'IN_PROGRESS'
				where review_id = ? and progress = 'DONE' and ? = any(scope_case_ids)`,
				review.ID, caseID).Error; err != nil {
				return err
			}
		}
	}
	return caseRecomputeEffectiveWith(tx, setID, touched, &review)
}

// caseRecomputeEffective 物化列重算（§5.4 派生优先级）：
// OPEN 范围内状态机值 → 哈希等于通过锚点 → UNSUBMITTED；集合级按范围聚合 + 计数全量校正（≤1000 规模）。
func caseRecomputeEffective(tx *gorm.DB, setID string, touched []string) error {
	var review repo.CaseReviewRow
	if err := tx.Where("set_id = ? and status = 'OPEN'", setID).First(&review).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return caseRecomputeEffectiveWith(tx, setID, touched, nil)
	}
	return caseRecomputeEffectiveWith(tx, setID, touched, &review)
}

// caseRecomputeEffectiveWith 用已加载的 OPEN 评审（nil = 无）做集合式重算：一条 update 覆盖四种判定
// （范围内有未解决 NEED_FIX → NEED_FIX；范围内其余 → IN_REVIEW；范围外锚点等于当前哈希 → APPROVED；
// 其余 → UNSUBMITTED），不再逐用例查询（导入 99 条此前 99 次往返）。无 OPEN 评审时 review_id 传 NULL，
// 范围与标记子查询自然为空。
func caseRecomputeEffectiveWith(tx *gorm.DB, setID string, touched []string, review *repo.CaseReviewRow) error {
	hasOpen := review != nil
	var reviewID *string
	if hasOpen {
		reviewID = &review.ID
	}
	args := []any{reviewID, reviewID, setID}
	filter := ""
	if len(touched) > 0 {
		filter = " and c.id in ?"
		args = append(args, touched)
	}
	if err := tx.Exec(`update cases set effective_review_state = x.state, review_state = x.state
		from (select c.id, case
				when exists (select 1 from case_review_scope_items si
					where si.review_id = ?::uuid and si.case_id = c.id) then
					case when exists (select 1 from case_review_marks m
						where m.review_id = ?::uuid and m.case_id = c.id and m.mark = 'NEED_FIX'
						and m.resolved_state = 'OPEN' and m.invalidated = false)
					then 'NEED_FIX' else 'IN_REVIEW' end
				when c.approved_content_hash <> '' and c.approved_content_hash = c.content_hash
					and c.approved_hash_version = c.hash_version then 'APPROVED'
				else 'UNSUBMITTED' end as state
			from cases c where c.set_id = ? and c.deleted_at is null`+filter+`) x
		where cases.id = x.id`, args...).Error; err != nil {
		return err
	}
	// 集合级聚合 + 计数全量校正。
	setStatus := "NONE"
	if hasOpen {
		var needFix int64
		if err := tx.Raw(`select count(*) from cases
			where set_id = ? and deleted_at is null and effective_review_state = 'NEED_FIX'`, setID).
			Scan(&needFix).Error; err != nil {
			return err
		}
		if needFix > 0 {
			setStatus = "NEED_FIX"
		} else {
			setStatus = "IN_REVIEW"
		}
	} else {
		var active, approved int64
		tx.Raw(`select count(*) from cases where set_id = ? and deleted_at is null and lifecycle = 'ACTIVE'`, setID).Scan(&active)
		tx.Raw(`select count(*) from cases where set_id = ? and deleted_at is null and lifecycle = 'ACTIVE'
			and effective_review_state = 'APPROVED'`, setID).Scan(&approved)
		switch {
		case active > 0 && active == approved:
			setStatus = "APPROVED"
		case approved > 0:
			// 评审已结束且部分有效用例通过、其余保留：仍判 NEED_FIX（非未评审 NONE，§5.4）；
			// effective_review_status 受 ck_case_sets_review 约束，取值限 NONE/IN_REVIEW/NEED_FIX/APPROVED。
			setStatus = "NEED_FIX"
		}
	}
	// md 集合（markdown_version > 0）没有 cases 行，active_case_count 来自最新版本行，这里不能按 cases 表重算成 0；
	// 评审状态同理，由评审结论维护（CaseMarkdownReview），不能按 cases 表重算成 NONE。
	return tx.Exec(`update case_sets set effective_review_status = case when markdown_version > 0 then effective_review_status else ? end,
		active_case_count = case when markdown_version > 0 then active_case_count
			else (select count(*) from cases where set_id = ? and deleted_at is null and lifecycle = 'ACTIVE') end,
		approved_effective_count = (select count(*) from cases where set_id = ? and deleted_at is null
			and lifecycle = 'ACTIVE' and effective_review_state = 'APPROVED'),
		updated_at = now() where id = ?`, setStatus, setID, setID, setID).Error
}

// caseReviewCloseAllowed 通过/关闭与参与人管理权（2026-10-21 决议）：
// 集合创建人 或 关联需求 QC 角色；BASELINE 回落空间 Owner；系统管理员放行。
func caseReviewCloseAllowed(ctx context.Context, svcCtx *svc.ServiceContext, set *repo.CaseSetRow, uid string) bool {
	if caseIsSystemAdmin(ctx) {
		return true
	}
	if strOrEmpty(set.CreatedBy) == uid {
		return true
	}
	if set.RequirementID != nil && *set.RequirementID != "" && svcCtx.RequirementsModel != nil {
		if req, err := svcCtx.RequirementsModel.FindOne(ctx, *set.RequirementID); err == nil && req != nil {
			if caseRequirementHasQCRole(req.Extra, uid) {
				return true
			}
		}
		return false
	}
	// BASELINE 或需求缺失：回落业务线负责人（空间 Owner）。
	if svcCtx.RoleAssignmentsModel != nil {
		if ok, err := svcCtx.RoleAssignmentsModel.IsSpaceOwner(ctx, uid, set.SpaceID); err == nil && ok {
			return true
		}
	}
	return false
}

// caseRequirementHasQCRole 解析需求 extra->lifecycle->members 中的 QC 角色成员。
func caseRequirementHasQCRole(extraRaw, uid string) bool {
	if strings.TrimSpace(extraRaw) == "" {
		return false
	}
	var extra struct {
		Lifecycle struct {
			Members map[string][]string `json:"members"`
		} `json:"lifecycle"`
	}
	if err := json.Unmarshal([]byte(extraRaw), &extra); err != nil {
		return false
	}
	for role, users := range extra.Lifecycle.Members {
		if !strings.Contains(strings.ToUpper(role), "QC") {
			continue
		}
		for _, u := range users {
			if u == uid {
				return true
			}
		}
	}
	return false
}


// caseScopeArray 把负责范围转为非 nil 的 pq.StringArray：
// scope_case_ids 列 NOT NULL default '{}'，GORM 显式带列传 nil 会写成 NULL 违反约束。
func caseScopeArray(ids []string) pq.StringArray {
	if ids == nil {
		return pq.StringArray{}
	}
	return pq.StringArray(ids)
}

// CaseReviewCreate 发起评审（REVIEW_ACTIVATING 互斥；范围锚定当前哈希；默认排除 DRAFT/DEPRECATED）。
func CaseReviewCreate(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseReviewCreateReq) (*types.CaseReviewHead, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	set, err := svcCtx.CaseSetRepo.Get(ctx, req.SetID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, set.BusinessID); cerr != nil {
		return nil, caseNotFound()
	}
	var openCount int64
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseReviewRow{}).
		Where("set_id = ? and status = 'OPEN'", req.SetID).Count(&openCount).Error; err != nil {
		return nil, caseSetErr(err)
	}
	if openCount > 0 {
		return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_REVIEW_OPEN_EXISTS",
			Message: "集合已有进行中的评审", Hint: "先关闭或撤回当前评审"}
	}
	passRule := strings.ToUpper(strings.TrimSpace(req.PassRule))
	if passRule == "" {
		passRule = "OWNER_DECIDE"
	}
	if passRule != "OWNER_DECIDE" && passRule != "REQUIRED_ALL" {
		return nil, caseInvalidParam("pass_rule 非法", "", "OWNER_DECIDE", "REQUIRED_ALL")
	}
	owner := strings.TrimSpace(req.OwnerID)
	if owner == "" {
		owner = uid
	}
	// 范围：默认全部 ACTIVE（排除 DRAFT/DEPRECATED，可显式包含）。
	cases, err := svcCtx.CaseRepo.ListBySet(ctx, req.SetID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	pick := map[string]bool{}
	for _, id := range req.CaseIDs {
		pick[id] = true
	}
	var scoped []repo.CaseRow
	for i := range cases {
		row := cases[i]
		if len(pick) > 0 && !pick[row.ID] {
			continue
		}
		if row.Lifecycle == "DRAFT" && !req.IncludeDraft && !pick[row.ID] {
			continue
		}
		if row.Lifecycle == "DEPRECATED" && !req.IncludeDeprecated && !pick[row.ID] {
			continue
		}
		scoped = append(scoped, row)
	}
	if len(scoped) == 0 {
		return nil, caseStateInvalid("评审范围为空", "EMPTY")
	}
	// 参与人可见性校验（§5.4 #98：不引入评审期临时授权）。
	for _, p := range req.Participants {
		if cerr := caseReviewParticipantVisible(ctx, svcCtx, set.BusinessID, p.UserID); cerr != nil {
			return nil, cerr
		}
	}

	// 发起说明存 scope jsonb（避免为可选文案加列）；head 读回。
	scopeJSON := []byte(`{}`)
	if strings.TrimSpace(req.Description) != "" {
		if raw, err := json.Marshal(map[string]string{"description": req.Description}); err == nil {
			scopeJSON = raw
		}
	}
	review := repo.CaseReviewRow{SetID: req.SetID, OwnerID: owner, PassRule: passRule,
		Status: "OPEN", CreatedBy: &uid, Scope: scopeJSON}
	if strings.TrimSpace(req.DueAt) != "" {
		due, err := time.Parse(time.RFC3339, req.DueAt)
		if err != nil {
			return nil, caseInvalidParam("due_at 需为 RFC3339", err.Error())
		}
		// 已经过去的截止时间没有意义（前端按所选日期 23:59:59 发送，选今天仍放行）。
		if due.Before(time.Now()) {
			return nil, caseInvalidParam("due_at 不能早于当前时间", "截止时间至少为今天")
		}
		review.DueAt = &due
	}
	// REVIEW_ACTIVATING 互斥窗口内完成锚定（≤1000 规模单事务秒级）。
	taskID := "review-activate"
	if err := svcCtx.CaseSetRepo.AcquireBlocking(ctx, req.SetID, "REVIEW_ACTIVATING", taskID); err != nil {
		return nil, caseSetErr(err)
	}
	defer func() { _ = svcCtx.CaseSetRepo.ReleaseBlocking(context.Background(), req.SetID, taskID) }()

	err = svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&review).Error; err != nil {
			return err
		}
		for i := range scoped {
			row := &scoped[i]
			item := repo.CaseReviewScopeItemRow{
				ReviewID: review.ID, CaseID: row.ID,
				AnchoredCaseVersion: row.Version, AnchoredContentHash: row.ContentHash,
				AnchoredHashVersion: row.HashVersion, DeprecatedFlag: row.Lifecycle == "DEPRECATED",
			}
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
		}
		for _, p := range req.Participants {
			participant := repo.CaseReviewParticipantRow{
				ReviewID: review.ID, UserID: p.UserID, Required: p.Required,
				Progress: "PENDING", ScopeCaseIDs: caseScopeArray(p.ScopeCaseIDs),
			}
			if err := tx.Create(&participant).Error; err != nil {
				return err
			}
		}
		touched := make([]string, 0, len(scoped))
		for i := range scoped {
			touched = append(touched, scoped[i].ID)
		}
		return caseRecomputeEffective(tx, req.SetID, touched)
	})
	if err != nil {
		return nil, caseSetErr(err)
	}
	head, cerr := caseReviewHead(ctx, svcCtx, review.ID)
	if cerr != nil {
		return nil, cerr
	}
	return head, nil
}

func caseReviewParticipantVisible(ctx context.Context, svcCtx *svc.ServiceContext, businessID, userID string) *CaseError {
	if strings.TrimSpace(userID) == "" {
		return caseInvalidParam("participant user_id 必填", "")
	}
	if svcCtx.BusinessScopeRepo == nil {
		return nil
	}
	if admin, err := svcCtx.RoleAssignmentsModel.IsSystemAdmin(ctx, userID); err == nil && admin {
		return nil
	}
	ids, err := svcCtx.BusinessScopeRepo.GetBusinessIDsByUserID(ctx, userID)
	if err != nil {
		return caseSetErr(err)
	}
	for _, id := range ids {
		if id == businessID {
			return nil
		}
	}
	return &CaseError{Status: http.StatusConflict, Code: "CASE_REVIEW_PARTICIPANT_INVISIBLE",
		Message: "参与人对该集合不可见", Hint: "先为其授予业务线访问与 CASE_VIEW，再加入评审",
		Extra: map[string]any{"user_id": userID}}
}

func caseReviewGetRow(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*repo.CaseReviewRow, *repo.CaseSetRow, *CaseError) {
	var row repo.CaseReviewRow
	err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ?", id).Where(caseReviewStructuredOnly).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, caseNotFound()
	}
	if err != nil {
		return nil, nil, caseSetErr(err)
	}
	set, err := svcCtx.CaseSetRepo.Get(ctx, row.SetID)
	if err != nil {
		return nil, nil, caseNotFound()
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, set.BusinessID); cerr != nil {
		return nil, nil, caseNotFound()
	}
	return &row, set, nil
}

func caseReviewHead(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseReviewHead, *CaseError) {
	row, _, cerr := caseReviewGetRow(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	db := svcCtx.DefaultDB.WithContext(ctx)
	head := &types.CaseReviewHead{
		ID: row.ID, SetID: row.SetID, OwnerID: row.OwnerID, PassRule: row.PassRule,
		Status: row.Status, CreatedBy: strOrEmpty(row.CreatedBy),
		CreatedAt: row.CreatedAt.Format(time.RFC3339),
	}
	if row.DueAt != nil {
		head.DueAt = row.DueAt.Format(time.RFC3339)
	}
	if len(row.Scope) > 0 {
		var sc struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(row.Scope, &sc) == nil {
			head.Description = sc.Description
		}
	}
	var scopeCount, passCount, needFixCount, questionCount, invalidated int64
	db.Table("case_review_scope_items").Where("review_id = ?", row.ID).Count(&scopeCount)
	db.Raw(`select count(distinct case_id) from case_review_marks
		where review_id = ? and mark = 'PASS' and invalidated = false`, row.ID).Scan(&passCount)
	db.Raw(`select count(distinct case_id) from case_review_marks
		where review_id = ? and mark = 'NEED_FIX' and resolved_state = 'OPEN' and invalidated = false`, row.ID).Scan(&needFixCount)
	// 疑问与待修复同口径：仍 OPEN 且未失效；改打通过 / 待修复后被收尾为 FIXED，退出计数。
	db.Raw(`select count(distinct case_id) from case_review_marks
		where review_id = ? and mark = 'QUESTION' and resolved_state = 'OPEN' and invalidated = false`, row.ID).Scan(&questionCount)
	// 只计仍待复核的失效（未被后续重打标收尾为 CLOSED，TC 复核通过后"已失效"不清）。
	db.Raw(`select count(distinct case_id) from case_review_marks
		where review_id = ? and invalidated = true and resolved_state <> 'CLOSED'`, row.ID).Scan(&invalidated)
	head.ScopeCount, head.PassCount, head.NeedFixCount, head.QuestionCount, head.InvalidatedCount =
		int(scopeCount), int(passCount), int(needFixCount), int(questionCount), int(invalidated)
	return head, nil
}

// CaseReviewGet 评审详情。
func CaseReviewGet(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseReviewDetailResp, *CaseError) {
	head, cerr := caseReviewHead(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	db := svcCtx.DefaultDB.WithContext(ctx)
	resp := &types.CaseReviewDetailResp{Head: *head}
	var participants []repo.CaseReviewParticipantRow
	if err := db.Where("review_id = ?", id).Find(&participants).Error; err != nil {
		return nil, caseSetErr(err)
	}
	for _, p := range participants {
		resp.Participants = append(resp.Participants, types.CaseReviewParticipantItem{
			UserID: p.UserID, Required: p.Required, Progress: p.Progress,
			ScopeCaseIDs: p.ScopeCaseIDs, WaiveReason: p.WaiveReason,
		})
	}
	var items []repo.CaseReviewScopeItemRow
	if err := db.Where("review_id = ?", id).Find(&items).Error; err != nil {
		return nil, caseSetErr(err)
	}
	caseIDs := make([]string, 0, len(items))
	for _, item := range items {
		caseIDs = append(caseIDs, item.CaseID)
	}
	current := map[string]repo.CaseRow{}
	if len(caseIDs) > 0 {
		var rows []repo.CaseRow
		if err := db.Where("id in ?", caseIDs).Find(&rows).Error; err != nil {
			return nil, caseSetErr(err)
		}
		for i := range rows {
			current[rows[i].ID] = rows[i]
		}
	}
	markState := map[string]string{}
	var marks []repo.CaseReviewMarkRow
	if err := db.Where("review_id = ? and invalidated = false", id).Order("created_at").Find(&marks).Error; err != nil {
		return nil, caseSetErr(err)
	}
	// 未解决 NEED_FIX 置顶；否则取该用例最新一条标记（marks 按 created_at 升序，后者覆盖）。
	// 已收尾（FIXED/CLOSED）的 NEED_FIX 不得再压住状态（TC_M07_009）。
	needFixOpen := map[string]bool{}
	blocking := map[string]bool{} // 持久化的未解决阻断标记（TC_M07_009 跨会话标识）
	for _, m := range marks {
		if m.Mark == "NEED_FIX" && m.ResolvedState == "OPEN" {
			needFixOpen[m.CaseID] = true
			if m.Blocking {
				blocking[m.CaseID] = true
			}
		}
		markState[m.CaseID] = m.Mark
	}
	for cid := range needFixOpen {
		markState[cid] = "NEED_FIX"
	}
	for _, item := range items {
		out := types.CaseReviewScopeItem{
			CaseID: item.CaseID, AnchoredCaseVersion: item.AnchoredCaseVersion,
			AnchoredContentHash: item.AnchoredContentHash, DeprecatedFlag: item.DeprecatedFlag,
			MarkState: "NONE", Blocking: blocking[item.CaseID],
		}
		if cur, ok := current[item.CaseID]; ok {
			out.CurrentHashMatches = cur.ContentHash == item.AnchoredContentHash
		}
		if s, ok := markState[item.CaseID]; ok {
			out.MarkState = s
		}
		resp.ScopeItems = append(resp.ScopeItems, out)
	}
	return resp, nil
}

// CaseReviewComment 评论（OPEN 评审内）。
func CaseReviewComment(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseReviewCommentReq) (*types.CaseReviewCommentItem, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	row, _, cerr := caseReviewGetRow(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	if row.Status != "OPEN" {
		return nil, caseStateInvalid("评审已结束，不可评论", row.Status)
	}
	if strings.TrimSpace(req.Content) == "" {
		return nil, caseInvalidParam("content 必填", "")
	}
	comment := repo.CaseReviewCommentRow{ReviewID: req.ID, CaseID: req.CaseID,
		Content: req.Content, CreatedBy: &uid,
		Anchor: req.Anchor, Mentions: []byte(`[]`), Attachments: []byte(`[]`)}
	if comment.Anchor == nil {
		comment.Anchor = []byte(`{}`)
	}
	if strings.TrimSpace(req.ParentID) != "" {
		pid := req.ParentID
		comment.ParentID = &pid
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Create(&comment).Error; err != nil {
		return nil, caseSetErr(err)
	}
	var name string
	svcCtx.DefaultDB.WithContext(ctx).Raw(`select username from users where id = ?`, uid).Scan(&name)
	return &types.CaseReviewCommentItem{
		ID: comment.ID, CaseID: comment.CaseID, Content: comment.Content,
		Anchor: comment.Anchor, ParentID: strOrEmpty(comment.ParentID),
		Resolved: comment.Resolved, CreatedBy: uid, CreatedByName: name,
		CreatedAt: comment.CreatedAt.Format(time.RFC3339),
	}, nil
}

// CaseReviewMark 打标（锚定 case_id@content_hash）。
func CaseReviewMark(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseReviewMarkReq) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, set, cerr := caseReviewGetRow(ctx, svcCtx, req.ID)
	if cerr != nil {
		return cerr
	}
	if row.Status != "OPEN" {
		return caseStateInvalid("仅进行中评审可打标", row.Status)
	}
	mark := strings.ToUpper(strings.TrimSpace(req.Mark))
	if mark != "PASS" && mark != "NEED_FIX" && mark != "QUESTION" {
		return caseInvalidParam("mark 非法", "", "PASS", "NEED_FIX", "QUESTION")
	}
	var scopeCnt int64
	if err := svcCtx.DefaultDB.WithContext(ctx).Table("case_review_scope_items").
		Where("review_id = ? and case_id = ?", req.ID, req.CaseID).Count(&scopeCnt).Error; err != nil {
		return caseSetErr(err)
	}
	if scopeCnt == 0 {
		return caseStateInvalid("用例不在评审范围内（范围外新增见差异面板）", "OUT_OF_SCOPE")
	}
	cur, err := svcCtx.CaseRepo.Get(ctx, req.CaseID)
	if err != nil {
		return caseNotFound()
	}
	markRow := repo.CaseReviewMarkRow{
		ReviewID: req.ID, CaseID: req.CaseID, CaseVersion: cur.Version,
		AnchoredContentHash: cur.ContentHash, AnchoredHashVersion: cur.HashVersion,
		ReviewerID: uid, Mark: mark, IssueType: req.IssueType, Blocking: req.Blocking,
		ResolvedState: "OPEN",
	}
	if strings.TrimSpace(req.AssigneeID) != "" {
		aid := req.AssigneeID
		markRow.AssigneeID = &aid
	}
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 新标记取代本评审内该用例此前仍 OPEN 的活动标记（TC_M07_009：
		// 原 NEED_FIX 不收尾会一直压住 effective，改打通过也解除不了待修复）。
		// 标 FIXED 保留历史、退出"未解决 NEED_FIX"计数。
		if err := tx.Exec(`update case_review_marks set resolved_state = 'FIXED', updated_at = now()
			where review_id = ? and case_id = ? and resolved_state = 'OPEN' and invalidated = false`,
			req.ID, req.CaseID).Error; err != nil {
			return err
		}
		// 该用例此前失效的旧标记也收尾为 CLOSED（TC 复核通过后"已失效"不清）：
		// 用例改过后复核重新打标，旧的 invalidated 记录不该继续计入"已失效"。
		if err := tx.Exec(`update case_review_marks set resolved_state = 'CLOSED', updated_at = now()
			where review_id = ? and case_id = ? and invalidated = true and resolved_state <> 'CLOSED'`,
			req.ID, req.CaseID).Error; err != nil {
			return err
		}
		if err := tx.Create(&markRow).Error; err != nil {
			return err
		}
		// 本人打标 → 参与人进度 IN_PROGRESS（若有记录且仍 PENDING）。
		if err := tx.Exec(`update case_review_participants set progress = 'IN_PROGRESS'
			where review_id = ? and user_id = ? and progress = 'PENDING'`, req.ID, uid).Error; err != nil {
			return err
		}
		return caseRecomputeEffective(tx, set.ID, []string{req.CaseID})
	}))
}

// CaseReviewClose 通过/关闭（收尾裁决清单，§5.4）。
func CaseReviewClose(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseReviewCloseReq) (*types.CaseReviewCloseResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	row, set, cerr := caseReviewGetRow(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	if row.Status != "OPEN" {
		return nil, caseStateInvalid("评审不在进行中", row.Status)
	}
	if !caseReviewCloseAllowed(ctx, svcCtx, set, uid) {
		return nil, casePermissionDenied("通过/关闭权限：集合创建人 或 关联需求 QC 角色（基线集合为业务线负责人）")
	}
	db := svcCtx.DefaultDB.WithContext(ctx)
	// REQUIRED_ALL 前置：全部 required 参与人 DONE/WAIVED；存在未关闭阻塞标记禁 close。
	if row.PassRule == "REQUIRED_ALL" {
		var undone int64
		if err := db.Table("case_review_participants").
			Where("review_id = ? and required = true and progress not in ('DONE','WAIVED')", req.ID).
			Count(&undone).Error; err != nil {
			return nil, caseSetErr(err)
		}
		if undone > 0 {
			return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_REVIEW_BLOCKING_UNRESOLVED",
				Message: "存在未完成的必要参与人", Extra: map[string]any{"undone_required": undone}}
		}
		var blocking int64
		if err := db.Table("case_review_marks").
			Where("review_id = ? and blocking = true and resolved_state = 'OPEN' and invalidated = false", req.ID).
			Count(&blocking).Error; err != nil {
			return nil, caseSetErr(err)
		}
		if blocking > 0 {
			return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_REVIEW_BLOCKING_UNRESOLVED",
				Message: "存在未关闭的阻塞标记", Extra: map[string]any{"open_blocking": blocking}}
		}
	}
	var items []repo.CaseReviewScopeItemRow
	if err := db.Where("review_id = ?", req.ID).Find(&items).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseReviewCloseResp{Status: "CLOSED",
		ApprovedCases: []string{}, KeptCases: []string{}, ExcludedCases: []string{}}
	err := db.Transaction(func(tx *gorm.DB) error {
		var touched []string
		for _, item := range items {
			touched = append(touched, item.CaseID)
			var cur repo.CaseRow
			if err := tx.Where("id = ? and deleted_at is null", item.CaseID).First(&cur).Error; err != nil {
				resp.ExcludedCases = append(resp.ExcludedCases, item.CaseID)
				continue
			}
			// DRAFT 与评审中被废弃：不落锚点，单列（§5.1 #97）。
			if cur.Lifecycle != "ACTIVE" {
				resp.ExcludedCases = append(resp.ExcludedCases, item.CaseID)
				continue
			}
			var validPass int64
			if err := tx.Table("case_review_marks").
				Where("review_id = ? and case_id = ? and mark = 'PASS' and invalidated = false and anchored_content_hash = ?",
					req.ID, item.CaseID, cur.ContentHash).Count(&validPass).Error; err != nil {
				return err
			}
			decision := strings.ToUpper(req.Decisions[item.CaseID])
			approve := false
			if validPass > 0 {
				approve = decision != "KEEP" // 未失效 PASS 默认通过
			} else {
				approve = decision == "PASS" // 无 PASS 逐项裁决
			}
			if approve {
				if err := tx.Exec(`update cases set approved_case_version = version,
					approved_content_hash = content_hash, approved_hash_version = hash_version
					where id = ?`, cur.ID).Error; err != nil {
					return err
				}
				resp.ApprovedCases = append(resp.ApprovedCases, cur.ID)
			} else {
				// 本轮仍有未解决待修复却「保留」：撤掉上一轮留下的通过锚点（2026-11-16 决议），
				// 否则关闭后按旧锚点推导又算回已通过，集合显示「已通过」与刚标的待修复矛盾；下一轮通过再重新落锚点。
				var openNeedFix int64
				if err := tx.Table("case_review_marks").
					Where("review_id = ? and case_id = ? and mark = 'NEED_FIX' and resolved_state = 'OPEN' and invalidated = false",
						req.ID, item.CaseID).Count(&openNeedFix).Error; err != nil {
					return err
				}
				if openNeedFix > 0 && cur.ApprovedContentHash != "" {
					if err := tx.Exec(`update cases set approved_case_version = null,
						approved_content_hash = '', approved_hash_version = null where id = ?`, cur.ID).Error; err != nil {
						return err
					}
				}
				resp.KeptCases = append(resp.KeptCases, cur.ID)
			}
		}
		summary, _ := json.Marshal(map[string]any{
			"approved": len(resp.ApprovedCases), "kept": len(resp.KeptCases),
			"excluded": len(resp.ExcludedCases), "note": req.Summary,
		})
		if err := tx.Model(&repo.CaseReviewRow{}).Where("id = ?", req.ID).
			Updates(map[string]any{"status": "CLOSED", "summary": string(summary), "updated_at": time.Now()}).Error; err != nil {
			return err
		}
		return caseRecomputeEffective(tx, set.ID, touched)
	})
	if err != nil {
		return nil, caseSetErr(err)
	}
	return resp, nil
}

// CaseReviewWithdraw 撤回（发起人或 owner）。
func CaseReviewWithdraw(ctx context.Context, svcCtx *svc.ServiceContext, id string) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, set, cerr := caseReviewGetRow(ctx, svcCtx, id)
	if cerr != nil {
		return cerr
	}
	if row.Status != "OPEN" {
		return caseStateInvalid("评审不在进行中", row.Status)
	}
	if strOrEmpty(row.CreatedBy) != uid && row.OwnerID != uid && !caseIsSystemAdmin(ctx) {
		return casePermissionDenied("仅发起人或评审负责人可撤回")
	}
	var touched []string
	svcCtx.DefaultDB.WithContext(ctx).Raw(`select case_id from case_review_scope_items where review_id = ?`, id).Scan(&touched)
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&repo.CaseReviewRow{}).Where("id = ?", id).
			Updates(map[string]any{"status": "WITHDRAWN", "updated_at": time.Now()}).Error; err != nil {
			return err
		}
		return caseRecomputeEffective(tx, set.ID, touched)
	}))
}

// CaseReviewParticipantDone 本人标记完成。
func CaseReviewParticipantDone(ctx context.Context, svcCtx *svc.ServiceContext, reviewID, userID string) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	if uid != userID {
		return casePermissionDenied("仅本人可标记完成")
	}
	row, _, cerr := caseReviewGetRow(ctx, svcCtx, reviewID)
	if cerr != nil {
		return cerr
	}
	if row.Status != "OPEN" {
		return caseStateInvalid("评审不在进行中", row.Status)
	}
	res := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseReviewParticipantRow{}).
		Where("review_id = ? and user_id = ? and progress <> 'WAIVED'", reviewID, userID).
		Update("progress", "DONE")
	if res.Error != nil {
		return caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return caseNotFound()
	}
	return nil
}

// CaseReviewParticipantsPatch owner 增删/豁免/负责范围（权限同 close）。
func CaseReviewParticipantsPatch(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseReviewParticipantsPatchReq) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, set, cerr := caseReviewGetRow(ctx, svcCtx, req.ID)
	if cerr != nil {
		return cerr
	}
	if row.Status != "OPEN" {
		return caseStateInvalid("评审不在进行中", row.Status)
	}
	if !caseReviewCloseAllowed(ctx, svcCtx, set, uid) && row.OwnerID != uid {
		return casePermissionDenied("参与人管理权限：评审负责人、集合创建人或关联需求 QC 角色")
	}
	for _, p := range req.Add {
		if cerr := caseReviewParticipantVisible(ctx, svcCtx, set.BusinessID, p.UserID); cerr != nil {
			return cerr
		}
	}
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, p := range req.Add {
			participant := repo.CaseReviewParticipantRow{ReviewID: req.ID, UserID: p.UserID,
				Required: p.Required, Progress: "PENDING", ScopeCaseIDs: caseScopeArray(p.ScopeCaseIDs)}
			if err := tx.Clauses().Create(&participant).Error; err != nil {
				if isUnique(err) { // 已存在：更新 required 与负责范围快照
					if err2 := tx.Model(&repo.CaseReviewParticipantRow{}).
						Where("review_id = ? and user_id = ?", req.ID, p.UserID).
						Updates(map[string]any{"required": p.Required,
							"scope_case_ids": caseScopeArray(p.ScopeCaseIDs)}).Error; err2 != nil {
						return err2
					}
					continue
				}
				return err
			}
		}
		for _, userID := range req.Remove {
			if err := tx.Exec(`delete from case_review_participants where review_id = ? and user_id = ?`,
				req.ID, userID).Error; err != nil {
				return err
			}
		}
		for _, w := range req.Waive {
			if strings.TrimSpace(w.Reason) == "" {
				return errors.New("waive reason required")
			}
			if err := tx.Model(&repo.CaseReviewParticipantRow{}).
				Where("review_id = ? and user_id = ?", req.ID, w.UserID).
				Updates(map[string]any{"progress": "WAIVED", "waive_reason": w.Reason}).Error; err != nil {
				return err
			}
		}
		return nil
	}))
}

// CaseReviewSummary 汇总（含范围外新增计数）。
func CaseReviewSummary(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseReviewSummaryResp, *CaseError) {
	head, cerr := caseReviewHead(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	db := svcCtx.DefaultDB.WithContext(ctx)
	resp := &types.CaseReviewSummaryResp{Head: *head, ByMark: map[string]int{}}
	var rows []struct {
		Mark  string `gorm:"column:mark"`
		Count int    `gorm:"column:count"`
	}
	if err := db.Raw(`select mark, count(*) as count from case_review_marks
		where review_id = ? and invalidated = false group by mark`, id).Scan(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	for _, r := range rows {
		resp.ByMark[r.Mark] = r.Count
	}
	var outOfScope int64
	if err := db.Raw(`select count(*) from cases c
		where c.set_id = ? and c.deleted_at is null
		and not exists (select 1 from case_review_scope_items s where s.review_id = ? and s.case_id = c.id)`,
		head.SetID, id).Scan(&outOfScope).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp.OutOfScopeNew = int(outOfScope)
	return resp, nil
}

// CaseReviewListBySet 集合评审列表（最近 20 条，OPEN 优先）——前端评审面板的发现入口。
func CaseReviewListBySet(ctx context.Context, svcCtx *svc.ServiceContext, setID string) ([]types.CaseReviewHead, *CaseError) {
	if _, cerr := CaseSetGet(ctx, svcCtx, setID); cerr != nil {
		return nil, cerr
	}
	var rows []repo.CaseReviewRow
	if err := svcCtx.DefaultDB.WithContext(ctx).Where("set_id = ?", setID).Where(caseReviewStructuredOnly).
		Order("case when status = 'OPEN' then 0 else 1 end, created_at desc").Limit(20).Find(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	heads := make([]types.CaseReviewHead, 0, len(rows))
	for i := range rows {
		head, cerr := caseReviewHead(ctx, svcCtx, rows[i].ID)
		if cerr != nil {
			return nil, cerr
		}
		heads = append(heads, *head)
	}
	return heads, nil
}

// CaseReviewComments 评审评论列表（面板展示，TC_M07_010）。
func CaseReviewComments(ctx context.Context, svcCtx *svc.ServiceContext, reviewID, caseID string) (*types.CaseReviewCommentListResp, *CaseError) {
	if _, _, cerr := caseReviewGetRow(ctx, svcCtx, reviewID); cerr != nil {
		return nil, cerr
	}
	q := svcCtx.DefaultDB.WithContext(ctx).Where("review_id = ? and deleted_at is null", reviewID)
	if strings.TrimSpace(caseID) != "" {
		q = q.Where("case_id = ?", caseID)
	}
	var rows []repo.CaseReviewCommentRow
	if err := q.Order("created_at").Limit(500).Find(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseReviewCommentListResp{Comments: make([]types.CaseReviewCommentItem, 0, len(rows))}
	authorIDs := map[string]struct{}{}
	for i := range rows {
		if rows[i].CreatedBy != nil {
			authorIDs[*rows[i].CreatedBy] = struct{}{}
		}
	}
	names := map[string]string{}
	if list := keysOf(authorIDs); len(list) > 0 {
		var urows []struct {
			ID       string `gorm:"column:id"`
			Username string `gorm:"column:username"`
		}
		if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select id::text, username from users where id in ?`, list).Scan(&urows).Error; err == nil {
			for _, u := range urows {
				names[u.ID] = u.Username
			}
		}
	}
	for i := range rows {
		item := types.CaseReviewCommentItem{
			ID: rows[i].ID, CaseID: rows[i].CaseID, Content: rows[i].Content,
			Anchor: rows[i].Anchor, ParentID: strOrEmpty(rows[i].ParentID),
			Resolved: rows[i].Resolved, CreatedBy: strOrEmpty(rows[i].CreatedBy),
			CreatedByName: names[strOrEmpty(rows[i].CreatedBy)],
			CreatedAt:     rows[i].CreatedAt.Format(time.RFC3339),
		}
		resp.Comments = append(resp.Comments, item)
	}
	return resp, nil
}
