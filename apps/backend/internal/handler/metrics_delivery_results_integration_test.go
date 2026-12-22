package handler

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"

	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Transaction-local tables isolate the test from application data.
func TestDeliveryResultsPostgres(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("set METRICS_TEST_DSN for PostgreSQL integration tests")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	tx := db.Begin()
	defer tx.Rollback()
	for _, q := range []string{
		`create temp table requirements (id uuid, requirement_type text, template_name_snapshot text, status text, created_at timestamptz, completed_at timestamptz, deleted_at timestamptz, priority text, info_review_complexity text, requirement_no text, title text, project_id uuid, business_id uuid, lead_business_id uuid)`,
		`create temp table requirement_nodes (id uuid, requirement_id uuid, node_code text, title text, started_at timestamptz, completed_at timestamptz, deleted_at timestamptz, requirement_phase_id uuid, sort_order int, status text)`,
		`create temp table projects (id uuid, space_id uuid, name text, lead_business_id uuid, deleted_at timestamptz)`,
		`create temp table space_business (business_id uuid, space_id uuid, deleted_at timestamptz)`,
		`create temp table business (id uuid, name text, parent_id uuid, deleted_at timestamptz, status text default 'ACTIVE')`,
		`create temp table requirement_business (requirement_id uuid, business_id uuid)`,
		`create temp table work_items (id uuid, requirement_id text, requirement_node_id text, assignee_user_id uuid, planned_start_at timestamptz, planned_end_at timestamptz, deleted_at timestamptz)`,
		`create temp table user_roles (user_id uuid, role_id uuid, deleted_at timestamptz)`,
		`create temp table roles (id uuid, role_key text, status text, deleted_at timestamptz)`,
		`create temp table requirement_phases (id uuid, phase_order bigint, deleted_at timestamptz)`,
	} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	fixtures := []struct{ id, kind, template, status, end, design, dev string }{
		{"00000000-0000-0000-0000-000000000001", "PRODUCT", "产品需求", "DONE", "2026-01-21", "2026-01-11", "2026-01-16"},
		{"00000000-0000-0000-0000-000000000002", "PRODUCT", "快速优化", "DONE", "2026-01-21", "2026-01-11", "2026-01-16"},
		{"00000000-0000-0000-0000-000000000003", "PRODUCT", "快速需求", "DONE", "2026-01-21", "", "2026-01-19"},
		{"00000000-0000-0000-0000-000000000004", "PRODUCT", "产品需求", "DONE", "2026-01-21", "", "2026-01-16"},
		{"00000000-0000-0000-0000-000000000005", "PRODUCT", "产品需求", "ACTIVE", "", "2026-01-11", ""},
		{"00000000-0000-0000-0000-000000000006", "PRODUCT", "产品需求", "DONE", "2026-01-10", "2026-01-11", ""},
	}
	for _, f := range fixtures {
		if err := tx.Exec(`insert into requirements (id,requirement_type,template_name_snapshot,status,created_at,completed_at,deleted_at,priority,info_review_complexity) values (?, ?, ?, ?, '2026-01-01', nullif(?, '')::timestamptz, null, 'P1','L1')`, f.id, f.kind, f.template, f.status, f.end).Error; err != nil {
			t.Fatal(err)
		}
		for node, start := range map[string]string{"research_1": f.design, "design_2": f.dev} {
			title := "需求方案设计"
			if node == "design_2" {
				title = "需求开发"
				if f.template == "快速优化" {
					node = "research_1"
				}
				if f.template == "快速需求" {
					node, title = "V3", "代码实现与审查"
				}
			}
			if f.id == "00000000-0000-0000-0000-000000000001" && node == "research_1" {
				node, title = "P3", "需求文档生成"
			}
			if err := tx.Exec(`insert into requirement_nodes (requirement_id,node_code,title,started_at,completed_at) values (?,?,?,nullif(?,'')::timestamptz,'2026-01-20')`, f.id, node, title, start).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	// A later node completion and a deleted earlier start must not change the result.
	for _, q := range []string{
		`insert into requirement_nodes (requirement_id,node_code,started_at,completed_at) values ('00000000-0000-0000-0000-000000000001','release_1','2026-01-21','2026-01-25')`,
		`insert into requirement_nodes (requirement_id,node_code,started_at,deleted_at) values ('00000000-0000-0000-0000-000000000001','research_1','2026-01-02','2026-01-04')`,
	} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Run("configured delivery bounds include edges and agree across outputs", func(t *testing.T) {
		tx.Exec("savepoint configurable_bounds")
		defer tx.Exec("rollback to savepoint configurable_bounds")
		id := "00000000-0000-0000-0000-000000000001"
		if err := tx.Exec(`delete from requirement_nodes where requirement_id=?`, id).Error; err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec(`insert into requirement_nodes(id,requirement_id,node_code,title,started_at,completed_at,status) values ('00000000-0000-0000-0000-000000009099',?,'P3','需求设计','2026-01-01','2026-01-01','done')`, id).Error; err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name    string
			seconds float64
			maxDays float64
			enabled bool
			want    int
		}{
			{"below minimum", 8639, 31, true, 0},
			{"minimum included", 8640, 31, true, 1},
			{"maximum included", 31 * 86400, 31, true, 1},
			{"above maximum", 31*86400 + 1, 31, true, 0},
			{"custom forty days included", 40 * 86400, 40, true, 1},
			{"custom forty days exceeded", 40*86400 + 1, 40, true, 0},
			{"disabled ignores upper limit", 40*86400 + 1, 31, false, 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := tx.Exec(`update requirements set completed_at='2026-01-01'::timestamptz + (? * interval '1 second') where id=?`, tc.seconds, id).Error; err != nil {
					t.Fatal(err)
				}
				rules := deliveryOutlierRules{MinDays: 0.1, MaxDays: tc.maxDays, StageWaitDays: 31}
				where := "r.id='" + id + "'"
				var result struct {
					Cnt        int
					AvgSeconds float64
				}
				if err := tx.Raw(deliveryCycleOverviewQuery(where, tc.enabled, rules)).Scan(&result).Error; err != nil {
					t.Fatal(err)
				}
				if result.Cnt != tc.want {
					t.Fatalf("count=%d want %d", result.Cnt, tc.want)
				}
				if tc.want == 1 && math.Abs(result.AvgSeconds-tc.seconds) > 0.001 {
					t.Fatalf("average=%g want %g", result.AvgSeconds, tc.seconds)
				}
				var details []struct{ RequirementID string }
				if err := tx.Raw(deliveryCycleDetailsQuery(where, "", 1, tc.enabled, metricsPage{Limit: 10}, rules)).Scan(&details).Error; err != nil {
					t.Fatal(err)
				}
				if len(details) != tc.want {
					t.Fatalf("details=%+v", details)
				}
				var excluded []struct{ RequirementID, ReasonCode string }
				if err := tx.Raw(deliveryCycleExclusionsQuery(where, tc.enabled, metricsPage{Limit: 10}, rules)).Scan(&excluded).Error; err != nil {
					t.Fatal(err)
				}
				if len(excluded) != 1-tc.want {
					t.Fatalf("exclusions=%+v", excluded)
				}
				var points []deliveryCycleTrendDTO
				if err := tx.Raw(deliveryCycleTrendQuery(where, tc.enabled, rules)).Scan(&points).Error; err != nil {
					t.Fatal(err)
				}
				if len(points) != tc.want*2 {
					t.Fatalf("trend=%+v", points)
				}
				var businesses []businessDeliveryAggRow
				if err := tx.Raw(businessDeliveryAggregateQuery(where, where, "true", tc.enabled, rules)).Scan(&businesses).Error; err != nil {
					t.Fatal(err)
				}
				var count int64
				for _, row := range businesses {
					count += row.SampleCount
				}
				if count != int64(tc.want) {
					t.Fatalf("business count=%d want %d", count, tc.want)
				}
			})
		}
	})
	t.Run("HTTP summary and drilldowns honor the same configured bounds", func(t *testing.T) {
		tx.Exec("savepoint configurable_http")
		defer tx.Exec("rollback to savepoint configurable_http")
		id := "00000000-0000-0000-0000-000000000001"
		projectID := "00000000-0000-0000-0000-000000007099"
		for _, query := range []string{
			`insert into projects(id,name) values ('` + projectID + `','threshold contract')`,
			`update requirements set project_id='` + projectID + `',completed_at='2026-02-10' where id='` + id + `'`,
			`delete from requirement_nodes where requirement_id='` + id + `'`,
			`insert into requirement_nodes(requirement_id,node_code,title,started_at,completed_at,status) values ('` + id + `','P3','需求设计','2026-01-01','2026-01-01','done')`,
		} {
			if err := tx.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
		}
		ctx := &svc.ServiceContext{DefaultDB: tx}
		ctx.Config.Auth.DisableMiddleware = true
		for _, max := range []string{"31", "40", "31"} {
			params := "?projectId=" + projectID + "&deliveryCycleMinDays=0.1&deliveryCycleMaxDays=" + max + "&deliveryStageWaitMaxDays=31"
			expected := 0
			if max == "40" {
				expected = 1
			}
			recorder := httptest.NewRecorder()
			GetMetricsOverviewHandler(ctx)(recorder, httptest.NewRequest("GET", "/api/metrics/overview/summary"+params, nil))
			if recorder.Code != 200 {
				t.Fatalf("summary: %s", recorder.Body.String())
			}
			var summary struct {
				Data metricsOverviewResp `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &summary); err != nil {
				t.Fatal(err)
			}
			if summary.Data.DeliveryCycle.Count != int64(expected) {
				t.Fatalf("summary count=%d want %d", summary.Data.DeliveryCycle.Count, expected)
			}
			if summary.Data.Filter.DeliveryCycleMinDays != 0.1 || summary.Data.Filter.DeliveryStageWaitMaxDays != 31 {
				t.Fatalf("missing effective rules: %+v", summary.Data.Filter)
			}
			for name, handler := range map[string]http.HandlerFunc{
				"details":    GetDeliveryCycleDetailsHandler(ctx),
				"exclusions": GetDeliveryCycleExclusionsHandler(ctx),
			} {
				recorder := httptest.NewRecorder()
				handler(recorder, httptest.NewRequest("GET", "/api/metrics/delivery-cycle/"+name+params, nil))
				if recorder.Code != 200 {
					t.Fatalf("%s: %s", name, recorder.Body.String())
				}
				var response struct {
					Data deliveryCycleDetailsResp `json:"data"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				want := expected
				if name == "exclusions" {
					want = 1 - expected
				}
				if response.Data.Total != want {
					t.Fatalf("%s total=%d want %d", name, response.Data.Total, want)
				}
				if want == 1 && name == "exclusions" && !strings.Contains(response.Data.Items[0].Reason, "31 天") {
					t.Fatalf("unexpected reason: %+v", response.Data.Items[0])
				}
			}
		}
	})
	t.Run("configured stage waiting limit keeps its boundary", func(t *testing.T) {
		tx.Exec("savepoint configurable_stage")
		defer tx.Exec("rollback to savepoint configurable_stage")
		id := "00000000-0000-0000-0000-000000000001"
		if err := tx.Exec(`delete from requirement_nodes where requirement_id=?`, id).Error; err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec(`insert into requirement_nodes(id,requirement_id,node_code,title,started_at,completed_at,status,sort_order) values
            ('00000000-0000-0000-0000-000000009001',?,'P3','需求设计','2026-01-01','2026-01-01','done',1),
            ('00000000-0000-0000-0000-000000009002',?,'V3','需求开发','2026-01-11','2026-01-20','done',2)`, id, id).Error; err != nil {
			t.Fatal(err)
		}
		where := "r.id='" + id + "'"
		for _, tc := range []struct {
			limit float64
			want  int
		}{{31, 1}, {10, 1}, {9.5, 0}, {31, 1}} {
			rules := deliveryOutlierRules{MinDays: 0.1, MaxDays: 31, StageWaitDays: tc.limit}
			var row struct{ Cnt int }
			if err := tx.Raw(deliveryCycleOverviewQuery(where, true, rules)).Scan(&row).Error; err != nil {
				t.Fatal(err)
			}
			if row.Cnt != tc.want {
				t.Fatalf("stage limit=%g: count=%d want %d", tc.limit, row.Cnt, tc.want)
			}
			var excluded []struct{ ReasonCode string }
			if err := tx.Raw(deliveryCycleExclusionsQuery(where, true, metricsPage{Limit: 10}, rules)).Scan(&excluded).Error; err != nil {
				t.Fatal(err)
			}
			if len(excluded) != 1-tc.want {
				t.Fatalf("stage exclusions=%+v", excluded)
			}
			if len(excluded) == 1 && excluded[0].ReasonCode != "stage_wait_too_long" {
				t.Fatalf("unexpected reason=%+v", excluded)
			}
		}
	})
	t.Run("date-only filters use Shanghai midnight", func(t *testing.T) {
		from, _ := parseMetricsTime("2026-09-01", false)
		to, _ := parseMetricsTime("2026-09-30", true)
		z := time.FixedZone("Shanghai", 8*3600)
		t.Logf("selected September actual interval: [%s,%s)", from.In(z).Format(time.RFC3339), to.In(z).Format(time.RFC3339))
		if from.In(z).Hour() != 0 || to.In(z).Hour() != 0 {
			t.Fatal("regression: incorrect calculation")
		}
		tx.Exec("savepoint date_edges")
		defer tx.Exec("rollback to savepoint date_edges")
		f := metricsFilter{From: &from, To: &to}
		where, args := f.where(1)
		where += " and r.id='00000000-0000-0000-0000-000000000001'"
		for _, tc := range []struct {
			at   string
			want int
		}{
			{"2026-08-31T23:59:59+08:00", 0}, {"2026-09-01T00:00:00+08:00", 1},
			{"2026-09-30T23:59:59+08:00", 1}, {"2026-10-01T00:00:00+08:00", 0},
		} {
			if err := tx.Exec(`update requirements set completed_at=? where id='00000000-0000-0000-0000-000000000001'`, tc.at).Error; err != nil {
				t.Fatal(err)
			}
			var rows []struct{ Cnt int }
			if err := tx.Raw(deliveryCycleOverviewQuery(where, false), args...).Scan(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if rows[0].Cnt != tc.want {
				t.Fatalf("%s: count=%d", tc.at, rows[0].Cnt)
			}
			var details []struct{ RequirementID string }
			if err := tx.Raw(deliveryCycleDetailsQuery(where, "", len(args)+1, false, metricsPage{Limit: 10}), args...).Scan(&details).Error; err != nil {
				t.Fatal(err)
			}
			if len(details) != tc.want {
				t.Fatalf("%s details=%+v", tc.at, details)
			}
		}
	})
	t.Run("quick delivery stays valid outside the product stage cohort", func(t *testing.T) {
		tx.Exec("savepoint audit_stage")
		defer tx.Exec("rollback to savepoint audit_stage")
		id := "00000000-0000-0000-0000-000000000002"
		if err := tx.Exec(`delete from requirement_nodes where requirement_id=?`, id).Error; err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec(`insert into requirement_nodes(id,requirement_id,node_code,title,started_at,completed_at,status,sort_order) values
            ('00000000-0000-0000-0000-000000009001',?,'X','前置','2026-01-11','2026-01-12','done',1),
            ('00000000-0000-0000-0000-000000009002',?,'research_1','需求开发','2026-01-16','2026-01-20','done',2)`, id, id).Error; err != nil {
			t.Fatal(err)
		}
		where := "r.id='" + id + "'"
		for _, exclude := range []bool{false, true} {
			// The template snapshot wins over requirement_type=PRODUCT. The
			// research_1 title is development here, so delivery Jan 16–21 is valid.
			var delivery struct {
				Cnt        int
				AvgSeconds float64
			}
			if err := tx.Raw(deliveryCycleOverviewQuery(where, exclude)).Scan(&delivery).Error; err != nil {
				t.Fatal(err)
			}
			if delivery.Cnt != 1 || math.Abs(delivery.AvgSeconds-5*86400) > 0.001 {
				t.Fatalf("quick delivery must remain a five-day sample: %+v", delivery)
			}
			var deliveryDetails []struct{ RequirementID string }
			if err := tx.Raw(deliveryCycleDetailsQuery(where, "", 1, exclude, metricsPage{Limit: 10})).Scan(&deliveryDetails).Error; err != nil {
				t.Fatal(err)
			}
			if len(deliveryDetails) != 1 || deliveryDetails[0].RequirementID != id {
				t.Fatalf("quick delivery details=%+v", deliveryDetails)
			}
			var stages []nodeDwellAggregateRow
			if err := tx.Raw(nodeDwellAggregateQuery(where, exclude)).Scan(&stages).Error; err != nil {
				t.Fatal(err)
			}
			if len(stages) != 0 {
				t.Fatalf("quick delivery must not enter product-only stages: %+v", stages)
			}
			var trend []waitingTrendDTO
			if err := tx.Raw(waitingTrendQuery(where, exclude)).Scan(&trend).Error; err != nil {
				t.Fatal(err)
			}
			if len(trend) != 0 {
				t.Fatalf("quick delivery must not enter product waiting trends: %+v", trend)
			}
			var stageDetails []struct{ RequirementID string }
			if err := tx.Raw(nodeDwellAdditiveDetailsQuery(where, "development", 1, exclude, metricsPage{Limit: 10}), "development").Scan(&stageDetails).Error; err != nil {
				t.Fatal(err)
			}
			if len(stageDetails) != 0 {
				t.Fatalf("product stage drilldown must match the empty aggregate: %+v", stageDetails)
			}
		}
	})
	t.Run("long execution with no waiting remains valid", func(t *testing.T) {
		longCycleRules := deliveryOutlierRules{MinDays: 0.1, MaxDays: 90, StageWaitDays: 31}
		tx.Exec("savepoint audit_wait")
		defer tx.Exec("rollback to savepoint audit_wait")
		id := "00000000-0000-0000-0000-000000000001"
		for _, q := range []string{
			`delete from requirement_nodes where requirement_id='` + id + `'`,
			`update requirements set completed_at='2026-02-20' where id='` + id + `'`,
			`insert into requirement_nodes(id,requirement_id,node_code,title,started_at,completed_at,status,sort_order) values
   ('00000000-0000-0000-0000-000000009001','` + id + `','P3','需求方案设计','2026-01-01','2026-01-01','done',1),
   ('00000000-0000-0000-0000-000000009002','` + id + `','V3','需求开发','2026-01-01','2026-02-10','done',2)`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				t.Fatal(err)
			}
		}
		var waits []struct {
			NodeCode                               string
			AvgWaitingSeconds, AvgExecutionSeconds float64
		}
		if err := tx.Raw(nodeDwellAggregateQuery("r.id='"+id+"'", false)).Scan(&waits).Error; err != nil {
			t.Fatal(err)
		}
		for _, r := range waits {
			if r.NodeCode == "development" {
				t.Logf("development wait=%.1f execute=%.1f days", r.AvgWaitingSeconds/86400, r.AvgExecutionSeconds/86400)
			}
		}
		var rows []struct{ Cnt int }
		if err := tx.Raw(deliveryCycleOverviewQuery("r.id='"+id+"'", true, longCycleRules)).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		t.Logf("50-day delivery valid count with outliers excluded = %d", rows[0].Cnt)
		if rows[0].Cnt != 1 {
			t.Fatal("regression: incorrect calculation")
		}
		for _, tc := range []struct {
			name, start string
			want        int
		}{
			{"zero waiting", "2026-01-01", 1},
			{"exactly 31 days", "2026-02-01", 1},
			{"31 days plus one second", "2026-02-01 00:00:01+00", 0},
			{"missing start means all waiting", "", 0},
			{"start before predecessor is clipped", "2025-12-31", 1},
			{"start after completion is clipped", "2026-02-11", 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := tx.Exec(`update requirement_nodes set started_at=nullif(?,'')::timestamptz where requirement_id=? and node_code='V3'`, tc.start, id).Error; err != nil {
					t.Fatal(err)
				}
				where := "r.id='" + id + "'"
				for name, q := range map[string]string{"overview": deliveryCycleOverviewQuery(where, true, longCycleRules), "complexity": deliveryCycleComplexitySegmentsQuery(where, true, longCycleRules), "form": deliveryCycleFormSegmentsQuery(where, true, longCycleRules)} {
					var result []struct{ Cnt int }
					if err := tx.Raw(q).Scan(&result).Error; err != nil {
						t.Fatal(err)
					}
					total := 0
					for _, r := range result {
						total += r.Cnt
					}
					if total != tc.want {
						t.Fatalf("%s count=%d want %d", name, total, tc.want)
					}
				}
				var details []struct{ RequirementID string }
				if err := tx.Raw(deliveryCycleDetailsQuery(where, "", 1, true, metricsPage{Limit: 10}, longCycleRules)).Scan(&details).Error; err != nil {
					t.Fatal(err)
				}
				if len(details) != tc.want {
					t.Fatalf("detail count %d", len(details))
				}
				var trend []deliveryCycleTrendDTO
				if err := tx.Raw(deliveryCycleTrendQuery(where, true, longCycleRules)).Scan(&trend).Error; err != nil {
					t.Fatal(err)
				}
				if len(trend) != tc.want*2 {
					t.Fatalf("trend=%+v", trend)
				}
				var stage []struct {
					NodeCode                                           string
					Cnt                                                int
					AvgWaitingSeconds, AvgExecutionSeconds, AvgSeconds float64
				}
				if err := tx.Raw(nodeDwellAggregateQuery(where, true, longCycleRules)).Scan(&stage).Error; err != nil {
					t.Fatal(err)
				}
				count := 0
				for _, r := range stage {
					if r.NodeCode == "development" {
						count = r.Cnt
						if math.Abs(r.AvgWaitingSeconds+r.AvgExecutionSeconds-r.AvgSeconds) > .01 {
							t.Fatal("decomposition mismatch")
						}
					}
				}
				if count != tc.want {
					t.Fatalf("stage count %d", count)
				}
				if err := tx.Raw(nodeDwellDetailsQuery(where, "development", "included", "latest", 1, true, metricsPage{Limit: 10}, longCycleRules), "development").Scan(&details).Error; err != nil {
					t.Fatal(err)
				}
				if len(details) != tc.want {
					t.Fatalf("stage detail count %d", len(details))
				}
				var waiting []waitingTrendDTO
				if err := tx.Raw(waitingTrendQuery(where, true, longCycleRules)).Scan(&waiting).Error; err != nil {
					t.Fatal(err)
				}
				if len(waiting) != tc.want*2 {
					t.Fatalf("waiting trend=%+v", waiting)
				}
				var biz []businessDeliveryAggRow
				if err := tx.Raw(businessDeliveryAggregateQuery(where, where, "true", true, longCycleRules)).Scan(&biz).Error; err != nil {
					t.Fatal(err)
				}
				var samples int64
				for _, r := range biz {
					samples += r.SampleCount
				}
				if samples != int64(tc.want) {
					t.Fatalf("business samples=%d", samples)
				}
			})
		}
	})
	t.Run("business directory respects selected space", func(t *testing.T) {
		tx.Exec("savepoint audit_space")
		defer tx.Exec("rollback to savepoint audit_space")
		if err := tx.Exec(`insert into business(id,name) values ('00000000-0000-0000-0000-000000008001','space A business'),('00000000-0000-0000-0000-000000008002','space B business')`).Error; err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec(`insert into space_business(business_id,space_id) values ('00000000-0000-0000-0000-000000008001','00000000-0000-0000-0000-000000007001'),('00000000-0000-0000-0000-000000008002','00000000-0000-0000-0000-000000007002')`).Error; err != nil {
			t.Fatal(err)
		}
		ctx := &svc.ServiceContext{DefaultDB: tx}
		ctx.Config.Auth.DisableMiddleware = true
		response := httptest.NewRecorder()
		GetMetricsBusinessDeliveryHandler(ctx)(response, httptest.NewRequest("GET", "/api/metrics/business-delivery?spaceId=00000000-0000-0000-0000-000000007001", nil))
		if response.Code != 200 {
			t.Fatal(response.Body.String())
		}
		var body struct {
			Data businessDeliveryResp `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		rows := body.Data.Items
		leaked := false
		for _, r := range rows {
			t.Logf("space A visible business: %s", r.BusinessName)
			if r.BusinessName == "space B business" {
				leaked = true
			}
		}
		if leaked {
			t.Fatal("regression: incorrect calculation")
		}
		for _, tc := range []struct {
			query string
			want  int
		}{
			{"", 2}, {"?spaceId=00000000-0000-0000-0000-000000007001&businessId=00000000-0000-0000-0000-000000008001", 1},
		} {
			response = httptest.NewRecorder()
			GetMetricsBusinessDeliveryHandler(ctx)(response, httptest.NewRequest("GET", "/api/metrics/business-delivery"+tc.query, nil))
			if response.Code != 200 {
				t.Fatal(response.Body.String())
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, r := range body.Data.Items {
				if r.BusinessID != metricsUnassignedBusinessID {
					count++
				}
			}
			if count != tc.want {
				t.Fatalf("directory %s count=%d", tc.query, count)
			}
		}
	})
	t.Run("product stages partition the full delivery without assigning time to missing stages", func(t *testing.T) {
		for _, tc := range []struct {
			name                                  string
			uiCompletion                          string
			designCompletion                      string
			onlineCompletion                      string
			cycleDays, executionDays, waitingDays map[string]float64
		}{
			{
				name: "missing UI", designCompletion: "2026-01-12",
				cycleDays:     map[string]float64{"solution_design": 1, "ui_design": 0, "development": 4, "testing": 4, "acceptance": 0, "release": 0, "online_acceptance": 1},
				executionDays: map[string]float64{"solution_design": 1, "development": 2, "testing": 2},
				waitingDays:   map[string]float64{"development": 2, "testing": 2, "online_acceptance": 1},
			},
			{
				name: "UI present", designCompletion: "2026-01-12", uiCompletion: "2026-01-13",
				cycleDays:     map[string]float64{"solution_design": 1, "ui_design": 1, "development": 3, "testing": 4, "acceptance": 0, "release": 0, "online_acceptance": 1},
				executionDays: map[string]float64{"solution_design": 1, "ui_design": 1, "development": 2, "testing": 2},
				waitingDays:   map[string]float64{"development": 1, "testing": 2, "online_acceptance": 1},
			},
			{
				name: "missing first completion", uiCompletion: "2026-01-13",
				cycleDays:     map[string]float64{"solution_design": 0, "ui_design": 2, "development": 3, "testing": 4, "acceptance": 0, "release": 0, "online_acceptance": 1},
				executionDays: map[string]float64{"ui_design": 1, "development": 2, "testing": 2},
				waitingDays:   map[string]float64{"ui_design": 1, "development": 1, "testing": 2, "online_acceptance": 1},
			},
			{
				name: "final stage extends to requirement completion", designCompletion: "2026-01-12", onlineCompletion: "2026-01-20 18:00:00",
				cycleDays:     map[string]float64{"solution_design": 1, "ui_design": 0, "development": 4, "testing": 4, "acceptance": 0, "release": 0, "online_acceptance": 1},
				executionDays: map[string]float64{"solution_design": 1, "development": 2, "testing": 2, "online_acceptance": 0.25},
				waitingDays:   map[string]float64{"development": 2, "testing": 2, "online_acceptance": 0.75},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tx.Exec("savepoint stage_partition")
				defer tx.Exec("rollback to savepoint stage_partition")
				id := "00000000-0000-0000-0000-000000000001"
				if err := tx.Exec(`delete from requirement_nodes where requirement_id=?`, id).Error; err != nil {
					t.Fatal(err)
				}
				// Requirement starts Jan 11 and finishes Jan 21: exactly ten days.
				for i, node := range []struct{ code, title, start, end string }{
					{"P3", "需求设计", "2026-01-11", tc.designCompletion},
					{"D1", "UI设计", "2026-01-12", tc.uiCompletion},
					{"V3", "需求开发", "2026-01-14", "2026-01-16"},
					{"T3", "需求测试", "2026-01-18", "2026-01-20"},
					{"release_1", "线上验收", "2026-01-20 12:00:00", tc.onlineCompletion},
				} {
					if node.end == "" && node.code != "P3" {
						continue
					}
					if err := tx.Exec(`insert into requirement_nodes(requirement_id,node_code,title,started_at,completed_at,status,sort_order) values (?,?,?,?::timestamptz,nullif(?,'')::timestamptz,case when ?='' then 'active' else 'done' end,?)`, id, node.code, node.title, node.start, node.end, node.end, i).Error; err != nil {
						t.Fatal(err)
					}
				}
				where := "r.id='" + id + "'"
				for _, exclude := range []bool{false, true} {
					var rows []nodeDwellAggregateRow
					if err := tx.Raw(nodeDwellAggregateQuery(where, exclude)).Scan(&rows).Error; err != nil {
						t.Fatal(err)
					}
					if len(rows) != 7 {
						t.Fatalf("got %d stages, want seven", len(rows))
					}
					var total float64
					for _, row := range rows {
						if row.Count != 1 || row.ScopeCount != 1 || row.ExcludedCount != 0 {
							t.Fatalf("stage denominator differs from product cohort: %+v", row)
						}
						total += row.Avg
						for field, pair := range map[string][2]float64{
							"cycle":     {row.Avg, tc.cycleDays[row.NodeCode] * 86400},
							"execution": {row.AvgExecution, tc.executionDays[row.NodeCode] * 86400},
							"waiting":   {row.AvgWaiting, tc.waitingDays[row.NodeCode] * 86400},
						} {
							if math.Abs(pair[0]-pair[1]) > 0.001 {
								t.Fatalf("%s %s=%g days, want %g", row.NodeCode, field, pair[0]/86400, pair[1]/86400)
							}
						}
						if math.Abs(row.AvgWaiting+row.AvgExecution-row.Avg) > 0.001 {
							t.Fatalf("stage decomposition mismatch: %+v", row)
						}
						var details []struct{ DwellSeconds, ExecutionSeconds, WaitingSeconds float64 }
						if err := tx.Raw(nodeDwellAdditiveDetailsQuery(where, row.NodeCode, 1, exclude, metricsPage{Limit: 10}), row.NodeCode).Scan(&details).Error; err != nil {
							t.Fatal(err)
						}
						if len(details) != 1 || math.Abs(details[0].DwellSeconds-row.Avg) > 0.001 || math.Abs(details[0].ExecutionSeconds-row.AvgExecution) > 0.001 || math.Abs(details[0].WaitingSeconds-row.AvgWaiting) > 0.001 {
							t.Fatalf("stage detail differs from aggregate: %+v / %+v", row, details)
						}
					}
					var cycle struct{ AvgSeconds float64 }
					if err := tx.Raw(deliveryCycleOverviewQuery(where, exclude)).Scan(&cycle).Error; err != nil {
						t.Fatal(err)
					}
					if math.Abs(total-10*86400) > 0.001 || math.Abs(total-cycle.AvgSeconds) > 0.001 {
						t.Fatalf("stage sum %g does not restore ten-day delivery %g", total, cycle.AvgSeconds)
					}
				}
			})
		}
	})
	t.Run("waiting trend reuses stage samples and completion buckets", func(t *testing.T) {
		tx.Exec("savepoint waiting_trend")
		defer tx.Exec("rollback to savepoint waiting_trend")
		if err := tx.Exec(`delete from requirement_nodes where requirement_id = '00000000-0000-0000-0000-000000000001'`).Error; err != nil {
			t.Fatal(err)
		}
		for i, node := range []struct{ code, start, end string }{
			{"P3", "2026-01-11", "2026-01-12"}, {"V3", "2026-01-14", "2026-01-16"}, {"T3", "2026-01-18", "2026-01-20"},
		} {
			if err := tx.Exec(`insert into requirement_nodes (requirement_id,node_code,started_at,completed_at,status,sort_order) values ('00000000-0000-0000-0000-000000000001',?,?,?,'done',?)`, node.code, node.start, node.end, i).Error; err != nil {
				t.Fatal(err)
			}
		}
		for _, exclude := range []bool{false, true} {
			var points []waitingTrendDTO
			if err := tx.Raw(waitingTrendQuery("r.id = '00000000-0000-0000-0000-000000000001'", exclude)).Scan(&points).Error; err != nil {
				t.Fatal(err)
			}
			if len(points) != 4 {
				t.Fatalf("waiting points = %+v", points)
			}
			for _, point := range points {
				if point.Count != 1 || math.Abs(point.AvgWaitingDays-2) > .001 {
					t.Fatalf("waiting sample = %+v", point)
				}
				if point.Period == "month" && point.Bucket != "2026-01-01" || point.Period == "week" && point.Bucket != "2026-01-19" {
					t.Fatalf("waiting bucket = %+v", point)
				}
			}
		}
	})
	t.Run("trend uses Shanghai completion date across month and week boundaries", func(t *testing.T) {
		tx.Exec("savepoint trend_boundary")
		defer tx.Exec("rollback to savepoint trend_boundary")
		if err := tx.Exec(`update requirements set completed_at = '2026-02-01 17:00:00+00' where id = '00000000-0000-0000-0000-000000000001'`).Error; err != nil {
			t.Fatal(err)
		}
		var points []deliveryCycleTrendDTO
		if err := tx.Raw(deliveryCycleTrendQuery("r.id = '00000000-0000-0000-0000-000000000001'", false)).Scan(&points).Error; err != nil {
			t.Fatal(err)
		}
		if len(points) != 2 || points[0].Bucket != "2026-02-01" || points[1].Bucket != "2026-02-02" {
			t.Fatalf("boundary buckets = %+v", points)
		}
	})
	t.Run("forms follow template snapshots and drilldown matches aggregates", func(t *testing.T) {
		var rows []struct {
			Segment    string
			Cnt        int
			AvgSeconds float64
		}
		if err := tx.Raw(deliveryCycleFormSegmentsQuery("r.deleted_at is null", true)).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 {
			t.Fatalf("forms = %+v", rows)
		}
		for _, row := range rows {
			wantCount, wantDays := 1, 10.0
			if row.Segment == "quick_opt" {
				wantCount, wantDays = 2, 3.5
			}
			if row.Cnt != wantCount || math.Abs(row.AvgSeconds/86400-wantDays) > .001 {
				t.Fatalf("form = %+v", row)
			}
			if normalizeDeliveryCycleSegment(row.Segment) != row.Segment {
				t.Fatalf("unsupported segment %s", row.Segment)
			}
			var details []struct{ RequirementID string }
			if err := tx.Raw(deliveryCycleDetailsQuery("r.deleted_at is null", row.Segment, 1, true, metricsPage{Limit: 10}), row.Segment).Scan(&details).Error; err != nil {
				t.Fatal(err)
			}
			if len(details) != wantCount {
				t.Fatalf("form drilldown count = %d", len(details))
			}
		}
	})
	for _, exclude := range []bool{false, true} {
		var points []deliveryCycleTrendDTO
		if err := tx.Raw(deliveryCycleTrendQuery("r.deleted_at is null", exclude)).Scan(&points).Error; err != nil {
			t.Fatal(err)
		}
		if len(points) != 2 {
			t.Fatalf("trend points = %+v", points)
		}
		for _, point := range points {
			if point.Count != 3 || math.Abs(point.AvgDays-17.0/3) > 0.001 {
				t.Fatalf("trend cohort = %+v", point)
			}
			if (point.Period == "month" && point.Bucket != "2026-01-01") || (point.Period == "week" && point.Bucket != "2026-01-19") {
				t.Fatalf("completion bucket = %+v", point)
			}
		}
	}
	for _, exclude := range []bool{false, true} {
		for name, q := range map[string]string{"overview": deliveryCycleOverviewQuery("r.deleted_at is null", exclude), "segments": deliveryCycleSegmentsQuery("r.deleted_at is null", exclude), "roles": deliveryCycleRoleSegmentsQuery("r.deleted_at is null", exclude), "priority": deliveryCyclePrioritySegmentsQuery("r.deleted_at is null", exclude), "complexity": deliveryCycleComplexitySegmentsQuery("r.deleted_at is null", exclude)} {
			var rows []struct {
				Cnt                                            int
				AvgSeconds, P50Seconds, P80Seconds, P90Seconds float64
			}
			if err := tx.Raw(q).Scan(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].Cnt != 3 {
				t.Fatalf("%s exclude=%v: expected 3 valid samples, got %+v", name, exclude, rows)
			}
			for field, pair := range map[string][2]float64{"avg": {rows[0].AvgSeconds, 17.0 / 3 * 86400}, "p50": {rows[0].P50Seconds, 5 * 86400}, "p80": {rows[0].P80Seconds, 8 * 86400}, "p90": {rows[0].P90Seconds, 9 * 86400}} {
				if math.Abs(pair[0]-pair[1]) > .001 {
					t.Errorf("%s %s: got %v want %v", name, field, pair[0], pair[1])
				}
			}
		}
		var details []struct {
			RequirementID                  string
			DeliveryDays                   float64
			DeliveryStartedAt, CompletedAt time.Time
		}
		if err := tx.Raw(deliveryCycleDetailsQuery("r.deleted_at is null", "", 1, exclude, metricsPage{Limit: 10})).Scan(&details).Error; err != nil {
			t.Fatal(err)
		}
		if len(details) != 3 {
			t.Fatalf("details count = %d", len(details))
		}
		for _, row := range details {
			if row.CompletedAt.Sub(row.DeliveryStartedAt).Hours()/24 != row.DeliveryDays {
				t.Fatalf("inconsistent drilldown: %+v", row)
			}
		}
		var excluded []struct{ ReasonCode string }
		if err := tx.Raw(deliveryCycleExclusionsQuery("r.deleted_at is null", exclude, metricsPage{Limit: 10})).Scan(&excluded).Error; err != nil {
			t.Fatal(err)
		}
		reasons := map[string]bool{}
		for _, row := range excluded {
			reasons[row.ReasonCode] = true
		}
		if len(excluded) != 3 || !reasons["delivery_start_missing"] || !reasons["negative_delivery_cycle"] || !reasons["requirement_not_completed"] {
			t.Fatalf("exclusions: %+v", excluded)
		}
		var business []struct {
			SampleCount, ExcludedCount int
			AvgSeconds                 float64
		}
		if err := tx.Raw(businessDeliveryAggregateQuery("r.deleted_at is null", "r.deleted_at is null", "true", exclude)).Scan(&business).Error; err != nil {
			t.Fatal(err)
		}
		if len(business) != 1 || business[0].SampleCount != 3 || business[0].ExcludedCount != 2 || math.Abs(business[0].AvgSeconds-17.0/3*86400) > .001 {
			t.Fatalf("business cohort: %+v", business)
		}

	}
	// Exercise the public response mapping, including exclusions with the switch off.
	ctx := &svc.ServiceContext{DefaultDB: tx}
	ctx.Config.Auth.DisableMiddleware = true
	for name, handler := range map[string]http.HandlerFunc{
		"details":    GetDeliveryCycleDetailsHandler(ctx),
		"exclusions": GetDeliveryCycleExclusionsHandler(ctx),
	} {
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(http.MethodGet, "/api/metrics/delivery-cycle/"+name+"?excludeDeliveryOutliers=false", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: %s", name, recorder.Body.String())
		}
		var response struct {
			Data deliveryCycleDetailsResp `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if name == "details" {
			if response.Data.Total != 3 || len(response.Data.Items) != 3 {
				t.Fatalf("details response: %+v", response)
			}
			for _, row := range response.Data.Items {
				start, err := time.Parse(time.RFC3339, row.DeliveryStartedAt)
				if err != nil {
					t.Fatal(err)
				}
				end, err := time.Parse(time.RFC3339, row.FinishTime)
				if err != nil {
					t.Fatal(err)
				}
				if row.DeliveryDays == nil || end.Sub(start).Hours()/24 != *row.DeliveryDays {
					t.Fatalf("response mapping: %+v", row)
				}
			}
		} else if response.Data.Total != 2 {
			t.Fatalf("missing/invalid start must remain excluded with switch off: %+v", response)
		}
	}

	t.Run("paged enrichment preserves totals and every sample", func(t *testing.T) {
		for _, exclude := range []bool{false, true} {
			seen := map[string]bool{}
			for offset := 0; offset < 3; offset++ {
				var rows []struct {
					RequirementID string
					TotalCount    int
					DeliveryDays  float64
				}
				if err := tx.Raw(deliveryCycleDetailsQuery("r.deleted_at is null", "", 1, exclude, metricsPage{Limit: 1, Offset: offset})).Scan(&rows).Error; err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 || rows[0].TotalCount != 3 || seen[rows[0].RequirementID] {
					t.Fatalf("page %d: %+v", offset, rows)
				}
				seen[rows[0].RequirementID] = true
				if rows[0].DeliveryDays != []float64{10, 5, 2}[offset] {
					t.Fatalf("incorrect cycle order: %+v", rows)
				}
			}
		}
	})

	t.Run("trend drilldown follows Shanghai completion bucket", func(t *testing.T) {
		// Sunday UTC is already Monday in Shanghai.
		if err := tx.Exec(`update requirements set completed_at='2026-01-18 16:30:00+00' where id='00000000-0000-0000-0000-000000000001'`).Error; err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := tx.Exec(`update requirements set completed_at='2026-01-21' where id='00000000-0000-0000-0000-000000000001'`).Error; err != nil {
				t.Fatal(err)
			}
		}()

		for _, tc := range []struct {
			params      string
			code, total int
		}{
			{"trendPeriod=month&trendBucket=2026-01-01", 200, 3},
			{"trendPeriod=week&trendBucket=2026-01-19", 200, 3},
			{"trendPeriod=week&trendBucket=2026-01-19&from=2026-01-22&to=2026-01-22", 200, 3},
			{"trendPeriod=week&trendBucket=2026-01-26", 200, 0},
			{"trendPeriod=month&trendBucket=2026-01-01&requirementStatus=all&from=2026-02-01", 200, 0},
			{"trendPeriod=year&trendBucket=2026-01-01", 400, 0},
			{"trendPeriod=month&trendBucket=invalid", 400, 0},
		} {
			recorder := httptest.NewRecorder()
			GetDeliveryCycleDetailsHandler(ctx)(recorder, httptest.NewRequest(http.MethodGet, "/api/metrics/delivery-cycle/details?excludeDeliveryOutliers=false&"+tc.params, nil))
			if recorder.Code != tc.code {
				t.Fatalf("%s: %d %s", tc.params, recorder.Code, recorder.Body.String())
			}
			if tc.code == 200 {
				var response struct {
					Data deliveryCycleDetailsResp `json:"data"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if int(response.Data.Total) != tc.total {
					t.Fatalf("%s: total %d want %d", tc.params, response.Data.Total, tc.total)
				}
			}
		}
	})

	t.Run("other complexity reconciles all valid samples and drilldown", func(t *testing.T) {
		for _, value := range []any{nil, "", "   ", "unknown"} {
			if err := tx.Exec(`update requirements set info_review_complexity=? where id='00000000-0000-0000-0000-000000000001'`, value).Error; err != nil {
				t.Fatal(err)
			}
			for _, exclude := range []bool{false, true} {
				var rows []struct {
					Segment                string
					Cnt                    int
					AvgSeconds, P80Seconds float64
				}
				if err := tx.Raw(deliveryCycleComplexitySegmentsQuery("r.deleted_at is null", exclude)).Scan(&rows).Error; err != nil {
					t.Fatal(err)
				}
				total, other := 0, 0
				for _, row := range rows {
					total += row.Cnt
					if row.Segment == "complexity_other" {
						other = row.Cnt
						if row.AvgSeconds != 10*86400 || row.P80Seconds != 10*86400 {
							t.Fatalf("other stats: %+v", row)
						}
					}
				}
				if total != 3 || other != 1 {
					t.Fatalf("groups do not reconcile: %+v", rows)
				}
				var details []struct{ RequirementID string }
				if err := tx.Raw(deliveryCycleDetailsQuery("r.deleted_at is null", "complexity_other", 1, exclude, metricsPage{Limit: 10}), "complexity_other").Scan(&details).Error; err != nil {
					t.Fatal(err)
				}
				if len(details) != 1 || details[0].RequirementID != "00000000-0000-0000-0000-000000000001" {
					t.Fatalf("other drilldown: %+v", details)
				}
			}
		}
		if err := tx.Exec(`update requirements set info_review_complexity='L1'`).Error; err != nil {
			t.Fatal(err)
		}
	})

	t.Run("inactive businesses are hidden from hierarchy", func(t *testing.T) {
		tx.Exec("savepoint inactive_business")
		defer tx.Exec("rollback to savepoint inactive_business")
		for _, q := range []string{
			`insert into business(id,name,parent_id,status) values
			('00000000-0000-0000-0000-000000002001','active parent',null,'ACTIVE'),
			('00000000-0000-0000-0000-000000002002','inactive parent',null,'INACTIVE'),
			('00000000-0000-0000-0000-000000002003','inactive child','00000000-0000-0000-0000-000000002001','INACTIVE'),
			('00000000-0000-0000-0000-000000002004','active child','00000000-0000-0000-0000-000000002001','ACTIVE'),
			('00000000-0000-0000-0000-000000002005','hidden descendant','00000000-0000-0000-0000-000000002002','ACTIVE'),
			('00000000-0000-0000-0000-000000002006','inactive empty',null,'INACTIVE')`,
			`update requirements set lead_business_id='00000000-0000-0000-0000-000000002003' where id='00000000-0000-0000-0000-000000000001'`,
			`update requirements set lead_business_id='00000000-0000-0000-0000-000000002004' where id='00000000-0000-0000-0000-000000000002'`,
			`update requirements set lead_business_id='00000000-0000-0000-0000-000000002005' where id='00000000-0000-0000-0000-000000000003'`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				t.Fatal(err)
			}
		}
		var rows []businessDeliveryAggRow
		if err := tx.Raw(businessDeliveryAggregateQuery("true", "true", "true", false)).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, row := range rows {
			seen[row.BusinessName] = true
		}
		for _, name := range []string{"inactive parent", "inactive child", "hidden descendant", "inactive empty"} {
			if seen[name] {
				t.Errorf("disabled business visible: %s", name)
			}
		}
		if !seen["active parent"] || !seen["active child"] {
			t.Fatalf("active hierarchy missing: %+v", rows)
		}
		for _, parent := range mergeBusinessDeliveryAggregateRows(rows) {
			if parent.BusinessName == "active parent" && (len(parent.Children) != 1 || parent.Children[0].BusinessName != "active child") {
				t.Fatalf("expanded children must contain only active businesses: %+v", parent)
			}
		}
	})
	t.Run("test space is excluded from samples and business hierarchy", func(t *testing.T) {
		for _, query := range []string{
			`insert into projects(id, space_id, deleted_at) values ('00000000-0000-0000-0000-000000001003', '96db050c-e893-4e76-89d2-41554ed2da69', now())`,
			`insert into business(id,name,parent_id) values ('00000000-0000-0000-0000-000000001001','test parent',null), ('00000000-0000-0000-0000-000000001002','test child','00000000-0000-0000-0000-000000001001'), ('00000000-0000-0000-0000-000000001004','normal empty',null)`,
			`insert into space_business(business_id,space_id) values ('00000000-0000-0000-0000-000000001001','96db050c-e893-4e76-89d2-41554ed2da69')`,
			`update requirements set project_id='00000000-0000-0000-0000-000000001003' where id='00000000-0000-0000-0000-000000000001'`,
			`update requirements set lead_business_id='00000000-0000-0000-0000-000000001002' where id='00000000-0000-0000-0000-000000000002'`,
		} {
			if err := tx.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
		}
		for _, filter := range []metricsFilter{{}, {SpaceID: metricsExcludedTestSpaceID}, {ProjectID: "00000000-0000-0000-0000-000000001003"}, {BusinessID: "00000000-0000-0000-0000-000000001002"}} {
			where, args := filter.baseWhere(1)
			var result struct{ Cnt int }
			if err := tx.Raw(deliveryCycleOverviewQuery(where, false), args...).Scan(&result).Error; err != nil {
				t.Fatal(err)
			}
			want := 1
			if filter.SpaceID != "" || filter.ProjectID != "" || filter.BusinessID != "" {
				want = 0
			}
			if result.Cnt != want {
				t.Fatalf("space %q: got %d valid samples, want %d", filter.SpaceID, result.Cnt, want)
			}
		}
		where, args := (metricsFilter{}).baseWhere(1)
		var rows []businessDeliveryAggRow
		if err := tx.Raw(businessDeliveryAggregateQuery(where, where, "true", false), args...).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		foundNormal := false
		for _, row := range rows {
			if row.BusinessName == "test parent" || row.BusinessName == "test child" {
				t.Fatalf("test business leaked: %+v", row)
			}
			if row.BusinessName == "normal empty" {
				foundNormal = true
			}
		}
		if !foundNormal {
			t.Fatal("normal empty business should remain visible")
		}
	})

}
