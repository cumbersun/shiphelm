package logic

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 普通集合既有分组改名 / 删除（2026-11-25 决议，§5.3 结构规则）：立即生效的结构操作，不进草稿。
// 删除二选一：LIFT 直属子分组与用例移到上一级；RECYCLE 连同子分组删除、子树用例进回收站。
// 草稿新建、回收站恢复指向已删分组时落到最近的存活祖先（没有则根）。CASE_POSTGRES_TEST_DSN 门控。

// caseGroupCommit 以 ctx 本人的草稿提交一批新建分组与用例。
func caseGroupCommit(t *testing.T, ctx context.Context, f *caseAPIFixture, setID string, patch types.CaseDraftPatch) {
	t.Helper()
	if _, cerr := CaseDraftPut(ctx, f.svcCtx, &types.CaseDraftPutReq{ID: setID, Patch: patch}, 0); cerr != nil {
		t.Fatalf("draft put: %v", cerr)
	}
	resp, cerr := CaseDraftCommit(ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: setID})
	if cerr != nil || len(resp.Conflicts) > 0 {
		t.Fatalf("commit = %+v err %v", resp, cerr)
	}
}

// caseGroupCaseOp 草稿新建一条用例，groupKey 为分组 temp_id 或既有分组 id，空串放根下。
func caseGroupCaseOp(title, groupKey string) types.CaseDraftOp {
	op := sampleDraftOp(title)
	if groupKey != "" {
		op.GroupID = strPtr(groupKey)
	}
	return op
}

// caseGroupView 读工作副本：分组名 → 分组、用例标题 → 用例。
func caseGroupView(t *testing.T, f *caseAPIFixture, setID string) (map[string]types.CaseGraphGroup, map[string]types.CaseGraphCase) {
	t.Helper()
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: setID})
	if cerr != nil {
		t.Fatalf("graph: %v", cerr)
	}
	groups := map[string]types.CaseGraphGroup{}
	for _, g := range graph.Groups {
		groups[g.Name] = g
	}
	cases := map[string]types.CaseGraphCase{}
	for _, c := range graph.Cases {
		cases[c.Data.Title] = c
	}
	return groups, cases
}

func caseGroupSetState(t *testing.T, f *caseAPIFixture, setID string) *types.CaseSetItem {
	t.Helper()
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, setID)
	if cerr != nil {
		t.Fatalf("get set: %v", cerr)
	}
	return set
}

func caseGroupLastStructureOp(t *testing.T, db *gorm.DB, setID string) map[string]any {
	t.Helper()
	var raw string
	if err := db.Raw(`select ops::text from case_set_structure_log where set_id = ? order by commit_seq desc limit 1`, setID).Scan(&raw).Error; err != nil {
		t.Fatalf("structure log: %v", err)
	}
	var ops []map[string]any
	if err := json.Unmarshal([]byte(raw), &ops); err != nil || len(ops) != 1 {
		t.Fatalf("structure log ops = %s err %v", raw, err)
	}
	return ops[0]
}

func sortedIDs(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}

func TestCaseGroupRename(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "分组改名")
	caseGroupCommit(t, f.ctx, f, set.ID, types.CaseDraftPatch{
		NewGroups: []types.CaseDraftNewGroup{{TempID: "tmp-g-login", Name: "登录"}},
		Ops:       map[string]types.CaseDraftOp{"tmp-c-1": caseGroupCaseOp("登录成功", "tmp-g-login")},
	})
	groups, _ := caseGroupView(t, f, set.ID)
	login := groups["登录"]
	before := caseGroupSetState(t, f, set.ID)

	got, cerr := CaseGroupRename(f.ctx, f.svcCtx, &types.CaseGroupPatchReq{ID: login.ID, Name: "  登录与注册 "})
	if cerr != nil || got.ID != login.ID || got.Name != "登录与注册" {
		t.Fatalf("rename = %+v err %v", got, cerr)
	}
	groups, cases := caseGroupView(t, f, set.ID)
	if _, ok := groups["登录与注册"]; !ok || cases["登录成功"].GroupID != login.ID {
		t.Fatalf("graph after rename: groups %v case group %s", groups, cases["登录成功"].GroupID)
	}
	after := caseGroupSetState(t, f, set.ID)
	if after.CommitSeq != before.CommitSeq+1 || after.Version != before.Version+1 {
		t.Fatalf("rename should bump commit_seq and structure version: before %d/%d after %d/%d",
			before.CommitSeq, before.Version, after.CommitSeq, after.Version)
	}
	if op := caseGroupLastStructureOp(t, db, set.ID); op["op"] != "GROUP_RENAME" || op["group_id"] != login.ID || op["from"] != "登录" || op["to"] != "登录与注册" {
		t.Fatalf("structure log = %v", op)
	}
	// 名称没变：不出提交。
	if _, cerr := CaseGroupRename(f.ctx, f.svcCtx, &types.CaseGroupPatchReq{ID: login.ID, Name: "登录与注册"}); cerr != nil {
		t.Fatalf("same-name rename: %v", cerr)
	}
	if again := caseGroupSetState(t, f, set.ID); again.CommitSeq != after.CommitSeq {
		t.Fatalf("same-name rename should not commit: %d → %d", after.CommitSeq, again.CommitSeq)
	}

	// 空名 / 超长 → 400；分组不存在、看不到集合 → 404；集合被占用 → 409。
	for _, name := range []string{"   ", strings.Repeat("长", 121)} {
		if _, cerr := CaseGroupRename(f.ctx, f.svcCtx, &types.CaseGroupPatchReq{ID: login.ID, Name: name}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
			t.Fatalf("bad name %q err = %v", name, cerr)
		}
	}
	if _, cerr := CaseGroupRename(f.ctx, f.svcCtx, &types.CaseGroupPatchReq{ID: uuid.NewString(), Name: "不存在"}); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("missing group err = %v", cerr)
	}
	outsider := context.WithValue(context.WithValue(context.Background(), ctxkey.UserIDKey, f.uid),
		ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{uuid.NewString()}})
	if _, cerr := CaseGroupRename(outsider, f.svcCtx, &types.CaseGroupPatchReq{ID: login.ID, Name: "越权"}); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("outsider err = %v", cerr)
	}
	if err := db.Exec(`update case_sets set blocking_op = 'IMPORTING' where id = ?`, set.ID).Error; err != nil {
		t.Fatalf("block: %v", err)
	}
	if _, cerr := CaseGroupRename(f.ctx, f.svcCtx, &types.CaseGroupPatchReq{ID: login.ID, Name: "占用中"}); cerr == nil || cerr.Code != "CASE_SET_BLOCKED_IMPORTING" {
		t.Fatalf("blocked rename err = %v", cerr)
	}
	if _, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: login.ID}); cerr == nil || cerr.Code != "CASE_SET_BLOCKED_IMPORTING" {
		t.Fatalf("blocked delete err = %v", cerr)
	}
	if err := db.Exec(`update case_sets set blocking_op = null where id = ?`, set.ID).Error; err != nil {
		t.Fatalf("unblock: %v", err)
	}
}

// LIFT：只删这一层，直属子分组挂到上一级，直属用例按原次序追加到上一级末尾；不出内容版本。
func TestCaseGroupDeleteLift(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "分组删除-上移")
	caseGroupCommit(t, f.ctx, f, set.ID, types.CaseDraftPatch{
		NewGroups: []types.CaseDraftNewGroup{
			{TempID: "tmp-g-p", Name: "交易"},
			{TempID: "tmp-g-q", Name: "下单", ParentID: strPtr("tmp-g-p")},
			{TempID: "tmp-g-r", Name: "资产"},
		},
		Ops: map[string]types.CaseDraftOp{
			"tmp-c-root": caseGroupCaseOp("根下用例", ""),
			"tmp-c-p1":   caseGroupCaseOp("交易一", "tmp-g-p"),
			"tmp-c-p2":   caseGroupCaseOp("交易二", "tmp-g-p"),
			"tmp-c-q1":   caseGroupCaseOp("下单一", "tmp-g-q"),
			"tmp-c-r1":   caseGroupCaseOp("资产一", "tmp-g-r"),
		},
	})
	groups, cases := caseGroupView(t, f, set.ID)
	p, q, r := groups["交易"], groups["下单"], groups["资产"]
	check, cerr := CaseGroupDeleteCheck(f.ctx, f.svcCtx, p.ID)
	if cerr != nil || check["children_count"] != 1 || check["case_count"] != 2 || check["subtree_group_count"] != 1 || check["subtree_case_count"] != 3 {
		t.Fatalf("delete-check = %v err %v", check, cerr)
	}
	p1, p2 := cases["交易一"], cases["交易二"]
	before := caseGroupSetState(t, f, set.ID)

	resp, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: p.ID, Mode: "lift"})
	if cerr != nil || resp.Mode != "LIFT" || !reflect.DeepEqual(resp.DeletedGroupIDs, []string{p.ID}) ||
		!reflect.DeepEqual(resp.MovedGroupIDs, []string{q.ID}) || !reflect.DeepEqual(sortedIDs(resp.MovedCaseIDs), sortedIDs([]string{p1.ID, p2.ID})) ||
		len(resp.DeletedCaseIDs) != 0 {
		t.Fatalf("lift delete = %+v err %v", resp, cerr)
	}
	groups, cases = caseGroupView(t, f, set.ID)
	if _, ok := groups["交易"]; ok {
		t.Fatal("deleted group still in graph")
	}
	if groups["下单"].ParentID != "" || cases["下单一"].GroupID != q.ID || cases["资产一"].GroupID != r.ID {
		t.Fatalf("after lift: 下单 parent %q, 下单一 in %q, 资产一 in %q", groups["下单"].ParentID, cases["下单一"].GroupID, cases["资产一"].GroupID)
	}
	m1, m2 := cases["交易一"], cases["交易二"]
	root := cases["根下用例"].SortKey
	// 脑图次序 = 排序键，键相同按编号（同 ListBySet）；同一次保存新建的用例键相同。
	shownBefore := func(a, b types.CaseGraphCase) bool {
		if a.SortKey != b.SortKey {
			return a.SortKey < b.SortKey
		}
		return a.DisplayNo < b.DisplayNo
	}
	if m1.GroupID != "" || m2.GroupID != "" || m1.SortKey <= root || m2.SortKey <= root || shownBefore(p1, p2) != shownBefore(m1, m2) {
		t.Fatalf("lifted cases: %+v %+v root key %s", m1, m2, root)
	}
	if m1.Version != p1.Version || m2.Version != p2.Version {
		t.Fatalf("structure move must not create content versions: %d→%d %d→%d", p1.Version, m1.Version, p2.Version, m2.Version)
	}
	after := caseGroupSetState(t, f, set.ID)
	if after.CommitSeq != before.CommitSeq+1 || after.Version != before.Version+1 || after.ActiveCaseCount != before.ActiveCaseCount {
		t.Fatalf("set after lift: before %+v after %+v", before, after)
	}
	if op := caseGroupLastStructureOp(t, db, set.ID); op["op"] != "GROUP_DELETE" || op["mode"] != "LIFT" || op["group_id"] != p.ID {
		t.Fatalf("structure log = %v", op)
	}

	// 已删分组再删 / 改名 → 404；mode 非法 → 400；缺省按 LIFT。
	if _, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: p.ID}); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("delete deleted group err = %v", cerr)
	}
	if _, cerr := CaseGroupRename(f.ctx, f.svcCtx, &types.CaseGroupPatchReq{ID: p.ID, Name: "复活"}); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("rename deleted group err = %v", cerr)
	}
	if _, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: q.ID, Mode: "MOVE"}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("bad mode err = %v", cerr)
	}
	if resp, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: r.ID}); cerr != nil || resp.Mode != "LIFT" || len(resp.MovedCaseIDs) != 1 {
		t.Fatalf("default mode delete = %+v err %v", resp, cerr)
	}
}

// LIFT 并发：删分组在锁集合之前读这一行，等集合锁期间上级可能已被另一个请求删掉（本组随之挂到再上一级）。
// 上移要以拿到锁之后的分组树为准：直属子分组与用例落到执行时的上一级，不能挂到已删的分组下。
func TestCaseGroupDeleteLiftParentDeletedWhileWaiting(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "分组删除-并发上移")
	caseGroupCommit(t, f.ctx, f, set.ID, types.CaseDraftPatch{
		NewGroups: []types.CaseDraftNewGroup{
			{TempID: "tmp-g-g", Name: "现货"},
			{TempID: "tmp-g-p", Name: "交易", ParentID: strPtr("tmp-g-g")},
			{TempID: "tmp-g-q", Name: "下单", ParentID: strPtr("tmp-g-p")},
			{TempID: "tmp-g-r", Name: "限价单", ParentID: strPtr("tmp-g-q")},
		},
		Ops: map[string]types.CaseDraftOp{"tmp-c-q1": caseGroupCaseOp("下单一", "tmp-g-q")},
	})
	groups, cases := caseGroupView(t, f, set.ID)
	g, p, q, r := groups["现货"], groups["交易"], groups["下单"], groups["限价单"]
	q1 := cases["下单一"]

	// 请求 A（删「交易」）的事务先占住集合锁。
	holder := db.Begin()
	if holder.Error != nil {
		t.Fatalf("begin: %v", holder.Error)
	}
	defer holder.Rollback()
	var holderPID int
	if err := holder.Raw(`select pg_backend_pid() from case_sets where id = ? for update`, set.ID).Scan(&holderPID).Error; err != nil || holderPID == 0 {
		t.Fatalf("hold set lock: pid %d err %v", holderPID, err)
	}

	// 请求 B（删「下单」）：锁前读到的上级还是「交易」，随后卡在集合锁上。
	type deleteResult struct {
		resp *types.CaseGroupDeleteResp
		cerr *CaseError
	}
	done := make(chan deleteResult, 1)
	go func() {
		resp, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: q.ID, Mode: "LIFT"})
		done <- deleteResult{resp, cerr}
	}()
	waiting := false
	for deadline := time.Now().Add(10 * time.Second); !waiting && time.Now().Before(deadline); {
		if err := db.Raw(`select exists(select 1 from pg_stat_activity where ? = any(pg_blocking_pids(pid)))`, holderPID).Scan(&waiting).Error; err != nil {
			t.Fatalf("poll lock waiters: %v", err)
		}
		if !waiting {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !waiting {
		t.Fatal("delete 下单 never waited for the set lock")
	}

	// A 在持锁事务里走真实的删除路径删掉「交易」（「下单」随之挂到「现货」下），提交后放行 B。
	holderSvc := &svc.ServiceContext{Config: config.Config{}, DefaultDB: holder}
	holderSvc.CaseModuleRepo = repo.NewCaseModuleRepository(holder)
	holderSvc.CaseSetRepo = repo.NewCaseSetRepository(holder)
	holderSvc.CaseRepo = repo.NewCaseRepository(holder)
	holderSvc.SpaceRepo = repo.NewSpaceRepository(holder)
	if _, cerr := CaseGroupDelete(f.ctx, holderSvc, &types.CaseGroupDeleteReq{ID: p.ID, Mode: "LIFT"}); cerr != nil {
		t.Fatalf("delete 交易: %v", cerr)
	}
	if err := holder.Commit().Error; err != nil {
		t.Fatalf("commit: %v", err)
	}

	var got deleteResult
	select {
	case got = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("delete 下单 did not finish after the set lock was released")
	}
	if got.cerr != nil || !reflect.DeepEqual(got.resp.DeletedGroupIDs, []string{q.ID}) ||
		!reflect.DeepEqual(got.resp.MovedGroupIDs, []string{r.ID}) || !reflect.DeepEqual(got.resp.MovedCaseIDs, []string{q1.ID}) {
		t.Fatalf("delete 下单 = %+v err %v", got.resp, got.cerr)
	}
	groups, cases = caseGroupView(t, f, set.ID)
	if len(groups) != 2 || groups["限价单"].ParentID != g.ID || cases["下单一"].GroupID != g.ID {
		t.Fatalf("lifted content should land under 现货 %s (交易 %s is deleted): groups %+v, 下单一 in %q",
			g.ID, p.ID, groups, cases["下单一"].GroupID)
	}
}

// RECYCLE：分组连同子分组删除，子树用例按图内删除进回收站（软删、版本 +1、DELETE 版本行、扣用例数、评审重算）；
// 回收站恢复时原分组已删 → 最近的存活祖先，整条链都删了 → 根下。
func TestCaseGroupDeleteRecycle(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "分组删除-回收")
	caseGroupCommit(t, f.ctx, f, set.ID, types.CaseDraftPatch{
		NewGroups: []types.CaseDraftNewGroup{
			{TempID: "tmp-g-p", Name: "交易"},
			{TempID: "tmp-g-q", Name: "下单", ParentID: strPtr("tmp-g-p")},
			{TempID: "tmp-g-l", Name: "限价", ParentID: strPtr("tmp-g-q")},
			{TempID: "tmp-g-r", Name: "资产"},
		},
		Ops: map[string]types.CaseDraftOp{
			"tmp-c-p1": caseGroupCaseOp("交易一", "tmp-g-p"),
			"tmp-c-q1": caseGroupCaseOp("下单一", "tmp-g-q"),
			"tmp-c-l1": caseGroupCaseOp("限价一", "tmp-g-l"),
			"tmp-c-r1": caseGroupCaseOp("资产一", "tmp-g-r"),
		},
	})
	groups, cases := caseGroupView(t, f, set.ID)
	p, q, l := groups["交易"], groups["下单"], groups["限价"]
	q1, l1 := cases["下单一"], cases["限价一"]
	// 进行中的评审覆盖全部用例：连同删除时评审跟着重算，不报错。
	if _, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID}); cerr != nil {
		t.Fatalf("review create: %v", cerr)
	}
	check, cerr := CaseGroupDeleteCheck(f.ctx, f.svcCtx, q.ID)
	if cerr != nil || check["children_count"] != 1 || check["case_count"] != 1 || check["subtree_group_count"] != 1 || check["subtree_case_count"] != 2 {
		t.Fatalf("delete-check = %v err %v", check, cerr)
	}
	before := caseGroupSetState(t, f, set.ID)

	resp, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: q.ID, Mode: "RECYCLE"})
	if cerr != nil || resp.Mode != "RECYCLE" || !reflect.DeepEqual(resp.DeletedGroupIDs, []string{q.ID, l.ID}) ||
		!reflect.DeepEqual(sortedIDs(resp.DeletedCaseIDs), sortedIDs([]string{q1.ID, l1.ID})) || len(resp.MovedCaseIDs) != 0 {
		t.Fatalf("recycle delete = %+v err %v", resp, cerr)
	}
	groups, cases = caseGroupView(t, f, set.ID)
	if _, ok := groups["下单"]; ok {
		t.Fatal("deleted group still in graph")
	}
	if _, ok := groups["限价"]; ok {
		t.Fatal("deleted sub group still in graph")
	}
	if _, ok := cases["下单一"]; ok {
		t.Fatal("deleted case still in graph")
	}
	if cases["交易一"].GroupID != p.ID || cases["资产一"].GroupID != groups["资产"].ID {
		t.Fatalf("untouched cases moved: %+v", cases)
	}
	after := caseGroupSetState(t, f, set.ID)
	if after.ActiveCaseCount != before.ActiveCaseCount-2 || after.CommitSeq != before.CommitSeq+1 || after.Version != before.Version+1 ||
		after.EffectiveReviewStatus != "IN_REVIEW" {
		t.Fatalf("set after recycle: before %+v after %+v", before, after)
	}
	var deleted []struct {
		Version      int64
		DeleteReason string
		Source       string
	}
	if err := db.Raw(`select c.version, c.delete_reason, v.source from cases c
		join case_versions v on v.case_id = c.id and v.version = c.version
		where c.id in ? and c.deleted_at is not null`, []string{q1.ID, l1.ID}).Scan(&deleted).Error; err != nil {
		t.Fatalf("deleted rows: %v", err)
	}
	if len(deleted) != 2 {
		t.Fatalf("deleted rows = %+v", deleted)
	}
	for _, row := range deleted {
		if row.Version != q1.Version+1 || row.Source != "DELETE" || !strings.Contains(row.DeleteReason, "下单") {
			t.Fatalf("deleted row = %+v", row)
		}
	}
	if op := caseGroupLastStructureOp(t, db, set.ID); op["op"] != "GROUP_DELETE" || op["mode"] != "RECYCLE" {
		t.Fatalf("structure log = %v", op)
	}
	recycle, cerr := CaseRecycleList(f.ctx, f.svcCtx, &types.CaseRecycleReq{Type: "case", SpaceID: f.space})
	if cerr != nil {
		t.Fatalf("recycle: %v", cerr)
	}
	inRecycle := map[string]bool{}
	for _, item := range recycle.Items {
		inRecycle[item.ID] = true
	}
	if !inRecycle[q1.ID] || !inRecycle[l1.ID] {
		t.Fatalf("recycle items = %+v", recycle.Items)
	}

	// 恢复：「限价」「下单」都删了 → 落到最近的存活祖先「交易」。
	if cerr := CaseRestore(f.ctx, f.svcCtx, l1.ID); cerr != nil {
		t.Fatalf("restore: %v", cerr)
	}
	if _, cases = caseGroupView(t, f, set.ID); cases["限价一"].GroupID != p.ID {
		t.Fatalf("restored case group = %q, want %q", cases["限价一"].GroupID, p.ID)
	}
	// 整条链都删了 → 根下。
	if _, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: p.ID, Mode: "RECYCLE"}); cerr != nil {
		t.Fatalf("recycle top group: %v", cerr)
	}
	if cerr := CaseRestore(f.ctx, f.svcCtx, q1.ID); cerr != nil {
		t.Fatalf("restore to root: %v", cerr)
	}
	if _, cases = caseGroupView(t, f, set.ID); cases["下单一"].GroupID != "" {
		t.Fatalf("restored case group = %q, want root", cases["下单一"].GroupID)
	}
}

// 别人还没保存的草稿往已删分组里建用例 / 子分组：保存时落到最近的存活祖先，整条链都删了放根下。
func TestCaseGroupDeleteDraftFallback(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "分组删除-草稿兜底")
	caseGroupCommit(t, f.ctx, f, set.ID, types.CaseDraftPatch{
		NewGroups: []types.CaseDraftNewGroup{
			{TempID: "tmp-g-p", Name: "交易"},
			{TempID: "tmp-g-q", Name: "下单", ParentID: strPtr("tmp-g-p")},
		},
		Ops: map[string]types.CaseDraftOp{"tmp-c-q1": caseGroupCaseOp("下单一", "tmp-g-q")},
	})
	groups, _ := caseGroupView(t, f, set.ID)
	p, q := groups["交易"], groups["下单"]
	member := uuid.NewString()
	if err := db.Exec(`insert into users(id, username) values (?, 'case-group-member')`, member).Error; err != nil {
		t.Fatalf("member: %v", err)
	}
	memberCtx := context.WithValue(f.ctx, ctxkey.UserIDKey, member)
	if _, cerr := CaseDraftPut(memberCtx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID, Patch: types.CaseDraftPatch{
		NewGroups: []types.CaseDraftNewGroup{{TempID: "tmp-g-sub", Name: "草稿子分组", ParentID: strPtr(q.ID)}},
		Ops: map[string]types.CaseDraftOp{
			"tmp-c-a": caseGroupCaseOp("草稿用例", q.ID),
			"tmp-c-b": caseGroupCaseOp("草稿子分组用例", "tmp-g-sub"),
		},
	}}, 0); cerr != nil {
		t.Fatalf("member draft: %v", cerr)
	}
	if _, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: q.ID, Mode: "LIFT"}); cerr != nil {
		t.Fatalf("delete 下单: %v", cerr)
	}
	if resp, cerr := CaseDraftCommit(memberCtx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID}); cerr != nil || len(resp.Conflicts) > 0 {
		t.Fatalf("member commit = %+v err %v", resp, cerr)
	}
	groups, cases := caseGroupView(t, f, set.ID)
	if cases["草稿用例"].GroupID != p.ID || groups["草稿子分组"].ParentID != p.ID ||
		cases["草稿子分组用例"].GroupID != groups["草稿子分组"].ID || cases["下单一"].GroupID != p.ID {
		t.Fatalf("fallback to nearest live ancestor: groups %+v cases %+v", groups, cases)
	}

	if _, cerr := CaseDraftPut(memberCtx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID, Patch: types.CaseDraftPatch{
		Ops: map[string]types.CaseDraftOp{"tmp-c-c": caseGroupCaseOp("草稿用例二", p.ID)},
	}}, 0); cerr != nil {
		t.Fatalf("member draft 2: %v", cerr)
	}
	if _, cerr := CaseGroupDelete(f.ctx, f.svcCtx, &types.CaseGroupDeleteReq{ID: p.ID, Mode: "LIFT"}); cerr != nil {
		t.Fatalf("delete 交易: %v", cerr)
	}
	if resp, cerr := CaseDraftCommit(memberCtx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID}); cerr != nil || len(resp.Conflicts) > 0 {
		t.Fatalf("member commit 2 = %+v err %v", resp, cerr)
	}
	if _, cases = caseGroupView(t, f, set.ID); cases["草稿用例二"].GroupID != "" {
		t.Fatalf("whole chain deleted should land at root, got %q", cases["草稿用例二"].GroupID)
	}
}
