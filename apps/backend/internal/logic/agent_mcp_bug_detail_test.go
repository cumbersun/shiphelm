package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

// bugRefResolveModel 只实现解析路径需要的 FindList，用来断言"查了什么、挑了哪条"。
type bugRefResolveModel struct {
	model.BugsModel
	rows      []*model.Bugs
	calls     int
	lastQuery string
	err       error
}

func (m *bugRefResolveModel) FindList(_ context.Context, filter model.BugsFilter, _, _ int) ([]*model.Bugs, int64, error) {
	m.calls++
	m.lastQuery = filter.ResolveQuery
	if m.err != nil {
		return nil, 0, m.err
	}
	return m.rows, int64(len(m.rows)), nil
}

func newBugRefLogic(rows ...*model.Bugs) (*AgentMCPLogic, *bugRefResolveModel) {
	bugs := &bugRefResolveModel{rows: rows}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: bugs}}
	return NewAgentMCPLogic(context.Background(), svcCtx), bugs
}

func TestResolveAgentBugRefKeepsUUIDUntouched(t *testing.T) {
	const bugUUID = "3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa"
	l, bugs := newBugRefLogic()

	resolved, err := l.resolveAgentBugRef(bugUUID)
	if err != nil || resolved != bugUUID {
		t.Fatalf("resolved=%q err=%v want %q", resolved, err, bugUUID)
	}
	if bugs.calls != 0 {
		t.Fatalf("uuid input must not hit the database, calls=%d", bugs.calls)
	}
}

func TestResolveAgentBugRefAcceptsBugNo(t *testing.T) {
	l, bugs := newBugRefLogic(
		&model.Bugs{Id: "bug-other", BugNo: "BUG-1010", Title: "近似标题"},
		&model.Bugs{Id: "bug-1", BugNo: "BUG-101", Title: "登录失败"},
	)

	resolved, err := l.resolveAgentBugRef("BUG-101")
	if err != nil || resolved != "bug-1" {
		t.Fatalf("resolved=%q err=%v want bug-1", resolved, err)
	}
	if bugs.lastQuery != "BUG-101" {
		t.Fatalf("resolve query=%q", bugs.lastQuery)
	}
}

// ResolveQuery 是模糊匹配，排在前面的未必是精确命中；顺手取第一行就会串号。
func TestResolveAgentBugRefRejectsFuzzyNeighbours(t *testing.T) {
	l, _ := newBugRefLogic(
		&model.Bugs{Id: "bug-1010", BugNo: "BUG-1010"},
		&model.Bugs{Id: "bug-1011", BugNo: "BUG-1011"},
	)

	// 没有精确命中就必须报错，不能透传给下游的 uuid 列。
	if _, err := l.resolveAgentBugRef("BUG-101"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("no exact bug_no match must fail cleanly, err=%v", err)
	}
}

func TestResolveAgentBugRefIsCaseInsensitive(t *testing.T) {
	l, _ := newBugRefLogic(&model.Bugs{Id: "bug-1", BugNo: "BUG-101"})

	resolved, err := l.resolveAgentBugRef("bug-101")
	if err != nil || resolved != "bug-1" {
		t.Fatalf("resolved=%q err=%v want bug-1", resolved, err)
	}
}

func TestResolveAgentBugRefRejectsUnresolvableInput(t *testing.T) {
	l, bugs := newBugRefLogic()

	_, err := l.resolveAgentBugRef("登录失败")
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("unresolvable input must be rejected, err=%v", err)
	}
	if bugs.calls != 0 {
		t.Fatalf("unrelated input must not hit the database, calls=%d", bugs.calls)
	}
}

func TestResolveAgentBugRefPassesThroughOnLookupFailure(t *testing.T) {
	bugs := &bugRefResolveModel{err: context.DeadlineExceeded}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: bugs}}
	l := NewAgentMCPLogic(context.Background(), svcCtx)

	// 查询本身失败（超时等）时保持透传：这不是"确定不存在"，不该武断报未找到。
	resolved, err := l.resolveAgentBugRef("BUG-101")
	if err != nil || resolved != "BUG-101" {
		t.Fatalf("lookup failure must pass through, got %q err=%v", resolved, err)
	}
}

func TestAgentAttachmentFileNameExtractsReadableName(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://cdn.test/bucket/a/b/screenshot.png", "screenshot.png"},
		{"https://cdn.test/bucket/a/b/screenshot.png?sign=abc&x=1", "screenshot.png"},
		{"", ""},
		{"   ", ""},
		{"https://cdn.test/", ""},
	} {
		if got := agentAttachmentFileName(tc.in); got != tc.want {
			t.Fatalf("agentAttachmentFileName(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestAgentBareNumberMatchesEntityNo(t *testing.T) {
	for _, tc := range []struct {
		query, entityNo string
		want            bool
	}{
		{"2256", "REQ-2256", true},
		{"2256", "req-2256", true},
		{"101", "BUG-101", true},
		// 整段相等才算命中：允许前缀会把精确解析退化成猜测。
		{"2256", "REQ-22560", false},
		{"2256", "REQ-12256", false},
		// 非纯数字走各自的既有档位，不进这条规则。
		{"REQ-2256", "REQ-2256", false},
		{"abc", "REQ-2256", false},
		{"", "REQ-2256", false},
		// 编号里没有分隔符时不猜。
		{"2256", "2256", false},
	} {
		if got := agentBareNumberMatchesEntityNo(tc.query, tc.entityNo); got != tc.want {
			t.Fatalf("agentBareNumberMatchesEntityNo(%q,%q)=%v want %v", tc.query, tc.entityNo, got, tc.want)
		}
	}
}

func TestResolveAgentBugRefAcceptsBareNumber(t *testing.T) {
	l, bugs := newBugRefLogic(&model.Bugs{Id: "bug-1", BugNo: "BUG-101"})

	resolved, err := l.resolveAgentBugRef("101")
	if err != nil || resolved != "bug-1" {
		t.Fatalf("bare number must resolve, got %q err=%v", resolved, err)
	}
	if bugs.lastQuery != "BUG-101" {
		t.Fatalf("bare number must be queried with the BUG- prefix, got %q", bugs.lastQuery)
	}
}

// 写路径要的是「解析出的稳定 ID **和** 编号」两样：契约侧靠编号才能认出
// "请求给的是 BUG-101、返回的是 uuid" 其实是同一条，否则一次已经落库的写入
// 会被判成响应不匹配、回 DELIVERY_STATUS_UNKNOWN（需求侧同族缺陷已犯过五次）。
func TestResolveAgentBugRefWithNoReturnsNumber(t *testing.T) {
	l, _ := newBugRefLogic(
		&model.Bugs{Id: "bug-other", BugNo: "BUG-1010", Title: "近似标题"},
		&model.Bugs{Id: "bug-1", BugNo: "BUG-101", Title: "登录失败"},
	)

	id, bugNo, err := l.resolveAgentBugRefWithNo("BUG-101")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if id != "bug-1" {
		t.Fatalf("id = %q, want bug-1", id)
	}
	if bugNo != "BUG-101" {
		t.Fatalf("bugNo = %q, want BUG-101", bugNo)
	}
}

// 传 uuid 时**不打库**（与 resolveAgentBugRef 同一不变量），编号给空串——
// 那种情况契约按 id 逐字比对本来就成立，不需要编号，不值得多一次查询。
func TestResolveAgentBugRefWithNoKeepsUUIDUntouched(t *testing.T) {
	const bugUUID = "3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa"
	l, bugs := newBugRefLogic()

	id, bugNo, err := l.resolveAgentBugRefWithNo(bugUUID)
	if err != nil || id != bugUUID {
		t.Fatalf("id=%q err=%v want %q", id, err, bugUUID)
	}
	if bugNo != "" {
		t.Fatalf("bugNo = %q, want 空串", bugNo)
	}
	if bugs.calls != 0 {
		t.Fatalf("uuid 入参不该打库, calls=%d", bugs.calls)
	}
}

// 只给数字也是编号写法，编号同样要带回来。
func TestResolveAgentBugRefWithNoAcceptsBareNumber(t *testing.T) {
	l, _ := newBugRefLogic(&model.Bugs{Id: "bug-1", BugNo: "BUG-101", Title: "登录失败"})

	id, bugNo, err := l.resolveAgentBugRefWithNo("101")
	if err != nil || id != "bug-1" || bugNo != "BUG-101" {
		t.Fatalf("id=%q bugNo=%q err=%v want bug-1/BUG-101", id, bugNo, err)
	}
}

// 老入口必须与新实现行为一致——它现在只是转调，别让两条路岔开。
func TestResolveAgentBugRefDelegatesToWithNo(t *testing.T) {
	l, _ := newBugRefLogic(&model.Bugs{Id: "bug-1", BugNo: "BUG-101", Title: "登录失败"})

	legacy, err1 := l.resolveAgentBugRef("BUG-101")
	id, _, err2 := l.resolveAgentBugRefWithNo("BUG-101")
	if err1 != nil || err2 != nil || legacy != id {
		t.Fatalf("legacy=%q(%v) withNo=%q(%v)", legacy, err1, id, err2)
	}
}

// 写路径最容易做错的是**顺序**：比对若跑在解析之前，路径给 uuid、arguments 给 BUG-101
// 这种完全合法的组合会被误判成"bug_id must match path"。下面三条把顺序钉死。
func TestResolveAgentBugWriteRefAcceptsMixedForms(t *testing.T) {
	const bugUUID = "3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa"
	cases := []struct {
		name          string
		pathID        string
		argBugID      string
		wantBugNoBack bool
	}{
		{"两侧都给编号", "BUG-101", "BUG-101", true},
		{"路径给稳定 ID、参数给编号", bugUUID, "BUG-101", true},
		{"路径给编号、参数给稳定 ID", "BUG-101", bugUUID, false},
		{"两侧都给稳定 ID", bugUUID, bugUUID, false},
		{"参数只给数字", bugUUID, "101", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, _ := newBugRefLogic(&model.Bugs{Id: bugUUID, BugNo: "BUG-101", Title: "登录失败"})

			id, bugNo, err := l.resolveAgentBugWriteRef(tc.pathID, tc.argBugID)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if id != bugUUID {
				t.Fatalf("id = %q, want %q（解析后两侧必须收敛到稳定 ID）", id, bugUUID)
			}
			// 编号只在参数侧走了编号解析时才有；给 uuid 时不打库，自然拿不到。
			if tc.wantBugNoBack && bugNo != "BUG-101" {
				t.Fatalf("bugNo = %q, want BUG-101（契约要靠它认出同一条）", bugNo)
			}
			if !tc.wantBugNoBack && bugNo != "" {
				t.Fatalf("bugNo = %q, want 空串", bugNo)
			}
		})
	}
}

// 真不是同一条时必须照旧拦下来——解析提前不能把这道校验放水。
func TestResolveAgentBugWriteRefRejectsDifferentBugs(t *testing.T) {
	l, _ := newBugRefLogic(
		&model.Bugs{Id: "bug-1", BugNo: "BUG-101", Title: "登录失败"},
		&model.Bugs{Id: "bug-2", BugNo: "BUG-102", Title: "另一条"},
	)

	if _, _, err := l.resolveAgentBugWriteRef("BUG-101", "BUG-102"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err = %v, want ErrAgentValidation", err)
	}
}

// 编号查不到时要报"没找到这条 Bug"，不能透传给下游炸成 500。
func TestResolveAgentBugWriteRefRejectsUnknownNumber(t *testing.T) {
	l, _ := newBugRefLogic(&model.Bugs{Id: "bug-1", BugNo: "BUG-101", Title: "登录失败"})

	if _, _, err := l.resolveAgentBugWriteRef("BUG-999", "BUG-999"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err = %v, want ErrAgentValidation", err)
	}
}
