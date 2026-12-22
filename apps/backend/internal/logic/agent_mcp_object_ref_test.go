package logic

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// REQ-3774 子需求 A 的验收（PRD §12 #5/#6/#7）：
// #5 同一个对象用 uuid 与 WI-/ART- 编号调用，结果一致；
// #6 种类不符（把 REQ-/BUG- 编号传给工作项参数）返回 VALIDATION_FAILED，并指出期望的种类；
// #7 返回体同时给稳定 ID 与可读编号。
//
// 这里测的是解析器本身。它是所有入口共用的一层，
// 逐个入口再测一遍只是把同一件事抄很多遍，真正会漂的是"哪些入口接了它"——
// 那件事由 agent_mcp_object_ref_wired_test.go 用源码扫描守。

func newAgentObjectRefTestLogic(t *testing.T) (*AgentMCPLogic, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{DefaultDB: gormDB})
	return logic, mock, func() { _ = db.Close() }
}

const agentRefTestWorkItemID = "0f0a2f2e-6f1c-4f9a-9a0a-1a2b3c4d5e6f"

// 验收 #5：uuid 与 WI-123 指向同一条时，解析结果逐字相同。
// uuid 那一路刻意不许查库——多一次查询就是每个读接口都白付一次往返。
func TestAgentWorkItemRefAcceptsBothStableIDAndNumber(t *testing.T) {
	logic, mock, done := newAgentObjectRefTestLogic(t)
	defer done()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM "work_items" WHERE work_item_no = $1 AND deleted_at IS NULL LIMIT $2`)).
		WithArgs("WI-123", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(agentRefTestWorkItemID))

	byNumber, err := logic.resolveAgentWorkItemRef("WI-123")
	if err != nil {
		t.Fatalf("resolve by number: %v", err)
	}
	byID, err := logic.resolveAgentWorkItemRef(agentRefTestWorkItemID)
	if err != nil {
		t.Fatalf("resolve by uuid: %v", err)
	}
	if byNumber != byID {
		t.Fatalf("two ways of naming the same work item disagreed: %q vs %q", byNumber, byID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		// 期望没被满足，说明 uuid 那一路也去查了库。
		t.Fatalf("unexpected database traffic: %v", err)
	}
}

// 小写与"只给数字"都是人类口语里的常见写法，补齐前缀后按同一条编号查。
func TestAgentWorkItemRefNormalizesLowercaseAndBareNumber(t *testing.T) {
	for _, raw := range []string{"wi-123", "123", " WI-123 "} {
		logic, mock, done := newAgentObjectRefTestLogic(t)
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM "work_items" WHERE work_item_no = $1 AND deleted_at IS NULL LIMIT $2`)).
			WithArgs("WI-123", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(agentRefTestWorkItemID))
		got, err := logic.resolveAgentWorkItemRef(raw)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if got != agentRefTestWorkItemID {
			t.Fatalf("%q resolved to %q", raw, got)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		done()
	}
}

// 验收 #6：种类不符必须当场说清"期望哪一种、收到了哪一种"。
//
// 这条是本子需求真正要解决的问题。此前把 REQ-1234 传给工作项参数只会换来
// OBJECT_NOT_FOUND——模型读成"这条不存在"，于是换个 ID 再试一次，
// 而真正的错误是它拿错了对象种类，怎么换都不会对。
func TestAgentRefWrongKindNamesBothExpectedAndReceived(t *testing.T) {
	cases := []struct {
		name     string
		resolve  func(*AgentMCPLogic, string) (string, error)
		value    string
		expected string // 错误里必须说出的"期望种类"
		received string // 错误里必须说出的"收到的种类"
	}{
		{"requirement number into work_item", (*AgentMCPLogic).resolveAgentWorkItemRef, "REQ-1234", "work item", "requirement"},
		{"bug number into work_item", (*AgentMCPLogic).resolveAgentWorkItemRef, "BUG-7", "work item", "bug"},
		{"artifact number into work_item", (*AgentMCPLogic).resolveAgentWorkItemRef, "ART-9", "work item", "artifact"},
		{"work item number into artifact", (*AgentMCPLogic).resolveAgentArtifactRef, "WI-123", "artifact", "work item"},
		{"requirement number into artifact", (*AgentMCPLogic).resolveAgentArtifactRef, "REQ-1234", "artifact", "requirement"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			logic, mock, done := newAgentObjectRefTestLogic(t)
			defer done()

			_, err := testCase.resolve(logic, testCase.value)
			if err == nil {
				t.Fatal("wrong-kind reference was accepted")
			}
			if !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("want VALIDATION_FAILED, got %v", err)
			}
			if errors.Is(err, ErrAgentRefNotFound) {
				t.Fatal("wrong kind must not be reported as not-found: the caller would just retry another id")
			}
			message := err.Error()
			for _, want := range []string{testCase.expected, testCase.received, testCase.value} {
				if !strings.Contains(message, want) {
					t.Fatalf("error message %q does not mention %q", message, want)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				// 种类不符要在查库之前就拦下，不该白打一次数据库。
				t.Fatalf("wrong-kind reference reached the database: %v", err)
			}
		})
	}
}

// 前缀不认识时仍然要说清期望的是哪一种，别退化成一句"格式不对"。
func TestAgentRefUnknownPrefixStillNamesExpectedKind(t *testing.T) {
	logic, _, done := newAgentObjectRefTestLogic(t)
	defer done()

	_, err := logic.resolveAgentWorkItemRef("TASK-3")
	if err == nil || !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("want VALIDATION_FAILED, got %v", err)
	}
	if !strings.Contains(err.Error(), "work item") || !strings.Contains(err.Error(), "TASK-3") {
		t.Fatalf("unhelpful message: %v", err)
	}
}

// 形状对、种类也对、库里没有：这是"没找到"，与"种类不符"必须是两种错。
// 单独留 ErrAgentRefNotFound 这一层是给产物直传用的——它对"不存在"与"越权"
// 统一回 OBJECT_NOT_FOUND，不能因为换了编号入口就多出一条能区分两者的旁路。
func TestAgentRefMissingNumberIsNotFoundNotWrongKind(t *testing.T) {
	logic, mock, done := newAgentObjectRefTestLogic(t)
	defer done()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM "work_items" WHERE work_item_no = $1 AND deleted_at IS NULL LIMIT $2`)).
		WithArgs("WI-999999", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	_, err := logic.resolveAgentWorkItemRef("WI-999999")
	if !errors.Is(err, ErrAgentRefNotFound) {
		t.Fatalf("want ErrAgentRefNotFound, got %v", err)
	}
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("not-found must still surface as VALIDATION_FAILED to ordinary read paths, got %v", err)
	}
}

// 空串按"没给"处理，原样透传给下游各自的必填校验——
// 在这里替它们报错会把"缺参数"说成"编号格式不对"。
func TestAgentRefEmptyPassesThrough(t *testing.T) {
	logic, _, done := newAgentObjectRefTestLogic(t)
	defer done()

	got, err := logic.resolveAgentWorkItemRef("  ")
	if err != nil || got != "  " {
		t.Fatalf("empty reference should pass through untouched, got %q / %v", got, err)
	}
}

// 验收 #7 的兜底半边：编号列还没回填时（技术方案 §3.4 允许为空），
// 读取要照常成功、只是返回体里没有编号——不能因为"编号读不到"让整条读失败。
func TestAgentObjectNoReturnsEmptyInsteadOfFailing(t *testing.T) {
	logic, mock, done := newAgentObjectRefTestLogic(t)
	defer done()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(work_item_no, '') FROM "work_items" WHERE id = $1 LIMIT $2`)).
		WithArgs(agentRefTestWorkItemID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(""))

	if no := logic.agentWorkItemNo(agentRefTestWorkItemID); no != "" {
		t.Fatalf("want empty number, got %q", no)
	}
}

// 验收 #7：写结果里 uuid 与编号同时出现，MCP 侧的关联校验才有编号可对。
func TestWithAgentWorkItemNoAddsBothKeys(t *testing.T) {
	logic, mock, done := newAgentObjectRefTestLogic(t)
	defer done()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(work_item_no, '') FROM "work_items" WHERE id = $1 LIMIT $2`)).
		WithArgs(agentRefTestWorkItemID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow("WI-123"))

	result := logic.withAgentWorkItemNo(map[string]any{"id": agentRefTestWorkItemID}, agentRefTestWorkItemID)
	if result["no"] != "WI-123" || result["work_item_no"] != "WI-123" {
		t.Fatalf("want both no and work_item_no, got %#v", result)
	}
}
