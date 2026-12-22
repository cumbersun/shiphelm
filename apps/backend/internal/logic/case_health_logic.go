package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
)

// CaseHealth /internal/v1/case-health（§19-9）：§17 各步验证的自动化承载。
// 检查：前缀表生效、权限种子完整（含 EDIT⊃VIEW）、blocking 积压、版本不变式抽查。
type CaseHealthResp struct {
	Healthy           bool     `json:"healthy"`
	EnforcedPrefixes  []string `json:"enforced_prefixes"`
	SeedKeysMissing   []string `json:"seed_keys_missing"`
	EditImpliesViewOK bool     `json:"edit_implies_view_ok"`
	// EditGroupsMissingView 持写类键但缺 CASE_VIEW 的权限组 id。
	EditGroupsMissingView []string `json:"edit_groups_missing_view,omitempty"`
	BlockingSets          int64    `json:"blocking_sets"`
	BlockingOldestMinutes int64    `json:"blocking_oldest_minutes"`
	InvariantSampled      int      `json:"invariant_sampled"`
	InvariantViolations   []string `json:"invariant_violations,omitempty"`
	Error                 string   `json:"error,omitempty"`
}

var caseSeedKeys = []string{
	"CASE_VIEW", "CASE_EDIT", "CASE_IMPORT", "CASE_REVIEW_INITIATE", "CASE_REVIEW_PARTICIPATE",
	"CASE_REVIEW_CLOSE", "CASE_BASELINE_MANAGE", "CASE_TRANSFER", "CASE_PROPOSAL_DECIDE", "CASE_CONFIG",
}

// CaseHealth 运维自检。
func CaseHealth(ctx context.Context, svcCtx *svc.ServiceContext) *CaseHealthResp {
	cfg := svcCtx.Conf()
	resp := &CaseHealthResp{
		Healthy:          true,
		EnforcedPrefixes: cfg.EnforcedPermissionPrefixes(),
		SeedKeysMissing:  []string{},
	}
	db := svcCtx.DefaultDB.WithContext(ctx)

	// 1. 权限种子完整性。
	var present []string
	if err := db.Raw(`select item_key from permission_items
		where item_key in ? and deleted_at is null`, caseSeedKeys).Scan(&present).Error; err != nil {
		resp.Healthy, resp.Error = false, err.Error()
		return resp
	}
	have := map[string]bool{}
	for _, k := range present {
		have[k] = true
	}
	for _, k := range caseSeedKeys {
		if !have[k] {
			resp.SeedKeysMissing = append(resp.SeedKeysMissing, k)
		}
	}
	if len(resp.SeedKeysMissing) > 0 {
		resp.Healthy = false
	}

	// 2. EDIT⊃VIEW（第十轮附加 2）：持写类键的权限组必须同时含 CASE_VIEW。
	var missingView []string
	if err := db.Raw(`
		with writers as (
			select distinct pgi.group_id as gid
			from permission_group_items pgi
			join permission_items pi on pi.id = pgi.permission_item_id and pi.deleted_at is null
			where pgi.deleted_at is null and pi.item_key in
				('CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE',
				 'CASE_REVIEW_CLOSE','CASE_BASELINE_MANAGE','CASE_TRANSFER','CASE_PROPOSAL_DECIDE','CASE_CONFIG')
		)
		select gid from writers w
		where not exists (
			select 1 from permission_group_items pgi2
			join permission_items pi2 on pi2.id = pgi2.permission_item_id and pi2.deleted_at is null
			where pgi2.deleted_at is null and pgi2.group_id = w.gid and pi2.item_key = 'CASE_VIEW'
		)`).Scan(&missingView).Error; err != nil {
		resp.Healthy, resp.Error = false, err.Error()
		return resp
	}
	resp.EditImpliesViewOK = len(missingView) == 0
	resp.EditGroupsMissingView = missingView
	if !resp.EditImpliesViewOK {
		resp.Healthy = false
	}

	// 3. blocking 积压。
	var oldest *time.Time
	if err := db.Raw(`select count(*), min(blocking_since) from case_sets
		where blocking_op is not null and deleted_at is null`).Row().
		Scan(&resp.BlockingSets, &oldest); err == nil && oldest != nil {
		resp.BlockingOldestMinutes = int64(time.Since(*oldest).Minutes())
	}

	// 4. 版本 1:1 不变式抽查（最近 20 条）。
	var bad []string
	if err := db.Raw(`select c.id from cases c
		where not exists (select 1 from case_versions v where v.case_id = c.id and v.version = c.version)
		order by c.updated_at desc limit 20`).Scan(&bad).Error; err != nil {
		resp.Healthy, resp.Error = false, err.Error()
		return resp
	}
	resp.InvariantSampled = 20
	resp.InvariantViolations = bad
	if len(bad) > 0 {
		resp.Healthy = false
	}
	return resp
}
