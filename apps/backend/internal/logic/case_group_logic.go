package logic

import (
	"context"
	"encoding/json"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/lexorank"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 普通集合既有分组改名 / 删除（技术方案 §5.3 结构规则，2026-11-25 决议）：和图内移动用例（CaseMove）一样是立即生效的
// STRUCTURE 操作——锁集合行、改分组树、结构版本（case_sets.version）与 commit_seq 各 +1、写结构日志，不进草稿。
// 不带乐观锁，以执行时的分组树为准。md 集合的分组写在正文里、不落 case_groups，走 md ops。

const (
	caseGroupNameMaxRunes = 120 // case_groups.name varchar(120)

	caseGroupDeleteLift    = "LIFT"
	caseGroupDeleteRecycle = "RECYCLE"
)

// CaseGroupRename 既有分组改名；名称没变不出提交。
func CaseGroupRename(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseGroupPatchReq) (*types.CaseGraphGroup, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, caseInvalidParam("分组名称不能为空", "")
	}
	if cerr := caseNameTooLong(name, caseGroupNameMaxRunes, "分组名称"); cerr != nil {
		return nil, cerr
	}
	group, cerr := caseGroupVisible(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	out := &types.CaseGraphGroup{ID: group.ID, ParentID: strOrEmpty(group.ParentID), Name: name, Desc: group.Description, SortKey: group.SortKey}
	if group.Name == name {
		return out, nil
	}
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t := &repo.CaseTx{Tx: tx}
		set, err := t.LockSet(group.SetID)
		if err != nil {
			return err
		}
		if set.BlockingOp != nil {
			return repo.ErrCaseSetBlocked
		}
		res := tx.Exec(`update case_groups set name = ?, updated_by = ?, updated_at = now()
			where id = ? and deleted_at is null`, name, uid, group.ID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return repo.ErrCaseNotFound // 锁集合前已被删除
		}
		return caseGroupStructureCommit(t, set.ID, "MANUAL", uid, nil, map[string]any{
			"op": "GROUP_RENAME", "group_id": group.ID, "from": group.Name, "to": name,
		})
	})
	if err != nil {
		return nil, caseCommitErr(err)
	}
	return out, nil
}

// CaseGroupDelete 既有分组删除，二选一（§5.3）：
//   - LIFT（缺省）：只删这一层，直属子分组挂到上一级，直属用例按原次序追加到上一级末尾；不出内容版本、不动评审。
//   - RECYCLE：分组连同全部子分组删除，子树内用例按图内删除进回收站——与保存时删除用例同一口径：软删、version+1、
//     写 DELETE 版本行、扣生效用例数、评审失效重算；恢复时落到最近的存活祖先（CaseRestore）。
func CaseGroupDelete(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseGroupDeleteReq) (*types.CaseGroupDeleteResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	mode := strings.ToUpper(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = caseGroupDeleteLift
	}
	if mode != caseGroupDeleteLift && mode != caseGroupDeleteRecycle {
		return nil, caseInvalidParam("mode 非法", "", caseGroupDeleteLift, caseGroupDeleteRecycle)
	}
	group, cerr := caseGroupVisible(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	out := &types.CaseGroupDeleteResp{Mode: mode, DeletedGroupIDs: []string{}, MovedGroupIDs: []string{},
		MovedCaseIDs: []string{}, DeletedCaseIDs: []string{}}
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		t := &repo.CaseTx{Tx: tx}
		set, err := t.LockSet(group.SetID)
		if err != nil {
			return err
		}
		if set.BlockingOp != nil {
			return repo.ErrCaseSetBlocked
		}
		var groups []repo.CaseGroupRow
		if err := tx.Where("set_id = ? and deleted_at is null", set.ID).Order("sort_key, created_at").Find(&groups).Error; err != nil {
			return err
		}
		subtree := caseGroupSubtree(groups, group.ID)
		if len(subtree) == 0 {
			return repo.ErrCaseNotFound // 锁集合前已被删除
		}
		// 分组以锁内读到的这一行为准：等锁期间上级可能已被并发删除，沿用锁前读到的上级会把内容挂到已删分组下。
		for i := range groups {
			if groups[i].ID == group.ID {
				group = &groups[i]
				break
			}
		}
		if mode == caseGroupDeleteLift {
			return caseGroupDeleteLiftTx(t, group, groups, uid, out)
		}
		return caseGroupDeleteRecycleTx(t, group, subtree, uid, out)
	})
	if err != nil {
		return nil, caseCommitErr(err)
	}
	return out, nil
}

func caseGroupDeleteLiftTx(t *repo.CaseTx, group *repo.CaseGroupRow, groups []repo.CaseGroupRow, uid string, out *types.CaseGroupDeleteResp) error {
	tx := t.Tx
	for _, g := range groups {
		if g.ParentID != nil && *g.ParentID == group.ID {
			out.MovedGroupIDs = append(out.MovedGroupIDs, g.ID)
		}
	}
	if len(out.MovedGroupIDs) > 0 {
		if err := tx.Exec(`update case_groups set parent_id = ?, updated_by = ?, updated_at = now() where id in ?`,
			group.ParentID, uid, out.MovedGroupIDs).Error; err != nil {
			return err
		}
	}
	var cases []repo.CaseRow
	if err := tx.Where("set_id = ? and group_id = ? and deleted_at is null", group.SetID, group.ID).
		Order("sort_key, display_no").Find(&cases).Error; err != nil {
		return err
	}
	if len(cases) > 0 {
		// 追加到上一级末尾、保持脑图上的原次序（排序键相同按编号，同 ListBySet）；键与 CaseMove 同一套 lexorank。
		target := tx.Model(&repo.CaseRow{}).Where("set_id = ? and deleted_at is null", group.SetID)
		if group.ParentID != nil {
			target = target.Where("group_id = ?", *group.ParentID)
		} else {
			target = target.Where("group_id is null")
		}
		var last string
		if err := target.Select("coalesce(max(sort_key), '')").Scan(&last).Error; err != nil {
			return err
		}
		prev := ""
		if last != "" {
			prev = lexorank.Normalize(last)
		}
		for _, c := range cases {
			key := lexorank.Between(prev, "")
			if err := tx.Exec(`update cases set group_id = ?, sort_key = ?, updated_by = ?, updated_at = now() where id = ?`,
				group.ParentID, key, uid, c.ID).Error; err != nil {
				return err
			}
			prev = key
			out.MovedCaseIDs = append(out.MovedCaseIDs, c.ID)
		}
	}
	if err := tx.Exec(`update case_groups set deleted_at = now(), updated_by = ?, updated_at = now() where id = ?`, uid, group.ID).Error; err != nil {
		return err
	}
	out.DeletedGroupIDs = []string{group.ID}
	return caseGroupStructureCommit(t, group.SetID, "MANUAL", uid, out.MovedCaseIDs, map[string]any{
		"op": "GROUP_DELETE", "mode": caseGroupDeleteLift, "group_id": group.ID, "name": group.Name,
		"to_group_id": strOrEmpty(group.ParentID), "moved_group_ids": out.MovedGroupIDs, "moved_case_ids": out.MovedCaseIDs,
	})
}

func caseGroupDeleteRecycleTx(t *repo.CaseTx, group *repo.CaseGroupRow, subtree []string, uid string, out *types.CaseGroupDeleteResp) error {
	tx := t.Tx
	var ids []string
	if err := tx.Model(&repo.CaseRow{}).Where("set_id = ? and group_id in ? and deleted_at is null", group.SetID, subtree).
		Order("sort_key, display_no").Pluck("id", &ids).Error; err != nil {
		return err
	}
	locked, err := t.LockCases(group.SetID, ids)
	if err != nil {
		return err
	}
	tags, err := loadCaseTagNames(tx, ids)
	if err != nil {
		return err
	}
	reason := "删除分组「" + group.Name + "」"
	in := CommitInput{SetID: group.SetID, Source: "DELETE", Actor: &uid, Reason: reason}
	activeDelta := 0
	for _, id := range ids {
		row, ok := locked[id]
		if !ok {
			continue
		}
		if err := tx.Exec(`update cases set deleted_at = now(), delete_reason = ?,
			version = version + 1, updated_by = ?, updated_at = now() where id = ?`, reason, uid, id).Error; err != nil {
			return err
		}
		row.Version++
		if err := t.InsertCaseVersion(buildVersionRowTags(row, row.Version, in, nil, tags[id])); err != nil {
			return err
		}
		if row.Lifecycle == "ACTIVE" {
			activeDelta--
		}
		out.DeletedCaseIDs = append(out.DeletedCaseIDs, id)
	}
	if err := tx.Exec(`update case_groups set deleted_at = now(), updated_by = ?, updated_at = now() where id in ?`, uid, subtree).Error; err != nil {
		return err
	}
	out.DeletedGroupIDs = subtree
	if err := caseGroupStructureCommit(t, group.SetID, "DELETE", uid, out.DeletedCaseIDs, map[string]any{
		"op": "GROUP_DELETE", "mode": caseGroupDeleteRecycle, "group_id": group.ID, "name": group.Name,
		"group_ids": subtree, "deleted_case_ids": out.DeletedCaseIDs,
	}); err != nil {
		return err
	}
	if err := t.AdjustCounters(group.SetID, activeDelta, 0); err != nil {
		return err
	}
	return caseReviewInvalidation(tx, group.SetID, out.DeletedCaseIDs)
}

// caseGroupStructureCommit 分组树变更的提交尾：结构版本 +1、commit_seq +1、写结构日志。
func caseGroupStructureCommit(t *repo.CaseTx, setID, source, uid string, touched []string, op map[string]any) error {
	if err := t.Tx.Exec(`update case_sets set version = version + 1 where id = ?`, setID).Error; err != nil {
		return err
	}
	seq, err := t.BumpCommit(setID, source, &uid, touched)
	if err != nil {
		return err
	}
	ops, _ := json.Marshal([]map[string]any{op})
	return t.InsertStructureLog(&repo.CaseStructureLogRow{SetID: setID, CommitSeq: seq, Ops: ops, Actor: &uid})
}

// caseGroupVisible 取存活的既有分组，并校验所属集合对当前用户可见（无权同 404，§4.0）。
func caseGroupVisible(ctx context.Context, svcCtx *svc.ServiceContext, groupID string) (*repo.CaseGroupRow, *CaseError) {
	var group repo.CaseGroupRow
	if err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ? and deleted_at is null", groupID).First(&group).Error; err != nil {
		return nil, caseNotFound()
	}
	if _, cerr := CaseSetGet(ctx, svcCtx, group.SetID); cerr != nil {
		return nil, cerr
	}
	return &group, nil
}

// caseGroupSubtree rootID 及其全部存活子孙（广度优先，根在前）；rootID 不在 groups 里返回空。
func caseGroupSubtree(groups []repo.CaseGroupRow, rootID string) []string {
	children := map[string][]string{}
	found := false
	for _, g := range groups {
		if g.ID == rootID {
			found = true
		}
		if g.ParentID != nil {
			children[*g.ParentID] = append(children[*g.ParentID], g.ID)
		}
	}
	if !found {
		return nil
	}
	out := []string{rootID}
	for i := 0; i < len(out); i++ {
		out = append(out, children[out[i]]...)
	}
	return out
}

// caseLiveGroupResolver 分组 id 指向已删分组时换成最近的存活祖先，整条链都删了返回 nil（根）；存活分组、
// 本集合查不到的 id 原样返回。既有分组可删后，草稿新建、回收站恢复都可能指向已删分组（§5.3「目标分组已删落最近存活祖先」）。
func caseLiveGroupResolver(tx *gorm.DB, setID string) (func(*string) *string, error) {
	var rows []repo.CaseGroupRow
	if err := tx.Select("id, parent_id, deleted_at").Where("set_id = ?", setID).Find(&rows).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]repo.CaseGroupRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	return func(id *string) *string {
		for cur := id; cur != nil; {
			g, ok := byID[*cur]
			if !ok || g.DeletedAt == nil {
				return cur
			}
			cur = g.ParentID
		}
		return nil
	}, nil
}
