package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestV4ExternalPostgresIntentBeforeWriteAndUnknownReplay(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires req6943_test")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	var name string
	db.Raw("SELECT current_database()").Scan(&name)
	if name != "req6943_test" {
		t.Fatal(name)
	}
	migration, e := os.ReadFile("../../sql/migrations/add_agent_external_operations.sql")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(string(migration)).Error; e != nil {
		t.Fatal(e)
	}
	actor := uuid.NewString()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	service := &svc.ServiceContext{DefaultDB: db}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB)), db)
	l := NewAgentMCPLogic(ctx, service)
	meta := AgentAuditMeta{ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), Tool: "codrive.topic.save", Intent: "topic.save", ActionType: "AGENT_TOPIC_SAVE", ResourceType: "TOPIC", IdempotencyKey: "key"}
	calls := 0
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.Exec(`ALTER TABLE audit_logs ADD CONSTRAINT req6943_external_audit_fail CHECK(action_type NOT IN ('AGENT_TOPIC_SAVE','AGENT_EXTERNAL_WRITE_INTENT')) NOT VALID`).Error)
	defer db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT IF EXISTS req6943_external_audit_fail")
	execute := func(op string) (agentExternalOutcome, error) {
		calls++
		return agentExternalOutcome{State: "succeeded", Result: map[string]any{"id": "top_saved", "operation_id": op}}, nil
	}
	_, e = l.agentExternalOperation(meta, actor, "rm1", "source1", "fp1", 0, execute, nil)
	if e == nil || calls != 0 {
		t.Fatal("unaudited remote write", calls, e)
	}
	must(db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT req6943_external_audit_fail").Error)
	var committed string
	response, e := l.agentExternalOperation(meta, actor, "rm1", "source1", "fp1", 0, func(op string) (agentExternalOutcome, error) {
		calls++
		committed = op
		must(db.Exec(`ALTER TABLE audit_logs ADD CONSTRAINT req6943_external_audit_fail CHECK(action_type <> 'AGENT_TOPIC_SAVE') NOT VALID`).Error)
		return executeNoCall(op), nil
	}, nil)
	if e == nil || calls != 1 {
		t.Fatal("final audit failure", response, calls, e)
	}
	must(db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT req6943_external_audit_fail").Error)
	meta.ActionID = fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString())
	response, e = l.agentExternalOperation(meta, actor, "rm1", "source1", "fp1", 0, execute, func(op string) (agentExternalOutcome, error) {
		if op != committed {
			return agentExternalOutcome{}, fmt.Errorf("wrong op")
		}
		return executeNoCall(op), nil
	})
	must(e)
	if !response.OK || calls != 1 {
		t.Fatal("reconciled operation reexecuted", response, calls)
	}
	stored, err := l.GetActionResult(meta.ActionID)
	must(err)
	if stored.Status != "succeeded" {
		t.Fatal("action.result lost final receipt", stored)
	}
	// A second caller arriving while the first is in flight cannot trigger a second remote write.
	var concurrentCalls atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	type completed struct {
		responseOK bool
		err        error
	}
	done := make(chan completed, 1)
	concurrentMeta := meta
	concurrentMeta.ActionID = fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString())
	go func() {
		r, e := l.agentExternalOperation(concurrentMeta, actor, "rm1", "concurrent", "same", 0, func(op string) (agentExternalOutcome, error) {
			concurrentCalls.Add(1)
			close(entered)
			<-release
			return executeNoCall(op), nil
		}, nil)
		done <- completed{r != nil && r.OK, e}
	}()
	<-entered
	other := meta
	other.ActionID = fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString())
	unknown, e := l.agentExternalOperation(other, actor, "rm1", "concurrent", "same", 0, func(op string) (agentExternalOutcome, error) { concurrentCalls.Add(1); return executeNoCall(op), nil }, nil)
	must(e)
	if unknown.OK {
		t.Fatal("in-flight work misreported as done")
	}
	close(release)
	first := <-done
	must(first.err)
	if !first.responseOK || concurrentCalls.Load() != 1 {
		t.Fatal(first, concurrentCalls.Load())
	}
	final, e := l.agentExternalOperation(other, actor, "rm1", "concurrent", "same", 0, execute, nil)
	must(e)
	if !final.OK {
		t.Fatal("unknown downgraded successful receipt", final)
	}

	response, e = l.agentExternalOperation(meta, actor, "rm1", "unknown", "fp2", 0, func(string) (agentExternalOutcome, error) {
		calls++
		return agentExternalOutcome{}, fmt.Errorf("transport interrupted")
	}, nil)
	must(e)
	if response.OK || response.Error.Code != "DELIVERY_STATUS_UNKNOWN" {
		t.Fatal(response)
	}
	before := calls
	response, e = l.agentExternalOperation(meta, actor, "rm1", "unknown", "fp2", 0, execute, nil)
	must(e)
	if response.OK || calls != before {
		t.Fatal("unknown retried", calls)
	}
}
func executeNoCall(op string) agentExternalOutcome {
	return agentExternalOutcome{State: "succeeded", Result: map[string]any{"id": "top_saved", "operation_id": op}}
}
