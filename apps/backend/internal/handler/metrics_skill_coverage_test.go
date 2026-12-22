package handler

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestSkillCoveragePostgres(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("METRICS_TEST_DSN required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	tx := db.Begin()
	defer tx.Rollback()
	for _, q := range []string{
		`create temp table requirements(id text,status text,completed_at timestamptz,deleted_at timestamptz)`,
		`create temp table requirement_nodes(id text,requirement_id text,node_code text,title text,deleted_at timestamptz)`,
		`create temp table work_items(id text,requirement_id text,requirement_node_id text,deleted_at timestamptz)`,
		`create temp table requirement_tasks(id text,work_item_id text,requirement_id text,requirement_node_id text,task_type text,status text,started_at timestamptz,deleted_at timestamptz)`,
		`create temp table task_artifacts(id text,task_id text,artifact_type text,status text,deleted_at timestamptz)`,
		`insert into requirements values ('r','DONE','2026-09-10',null),('open','ACTIVE',null,null),('prev','DONE','2026-08-10',null)`,
		`insert into requirement_nodes values ('n1','r','research_1','需求方案设计',null),('n2','r','design_1','UI设计',null),('n3','r','design_2','需求开发',null),('n4','r','design_3','需求测试1',null),('out','r','acceptance_1','需求发布',null),('open','open','research_1','需求方案设计',null),('prev','prev','research_1','需求方案设计',null)`,
		`insert into work_items values ('w1','r','n1',null),('w2','r','n2',null),('w3','r','n3',null),('w4','r','n4',null),('out','r','out',null),('open','open','open',null),('deleted','r','n1',now()),('prev','prev','prev',null)`,
		`insert into requirement_tasks values ('t1','w1','r','n1','EXECUTE_SKILL','success',now(),null),('t2','w1','r','n1','EXECUTE_SKILL','failed',now(),null),('t3','w3','r','n3','EXECUTE_SKILL','success',now(),null),('running','w4','r','n4','EXECUTE_SKILL','running',now(),null),('pending','w4','r','n4','EXECUTE_SKILL','pending',null,null),('out','out','r','out','EXECUTE_SKILL','success',now(),null),('open','open','open','open','EXECUTE_SKILL','success',now(),null)`,
		`insert into task_artifacts values ('a1','t1','FINAL','ACTIVE',null),('a2','t1','FINAL','ACTIVE',null),('a3','t2','DRAFT','ACTIVE',null),('a4','t3','DRAFT','ACTIVE',null),('a5','pending','FINAL','ACTIVE',null),('a6','out','FINAL','ACTIVE',null)`,
	} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`alter table requirements add column title text, add column requirement_no text`,
		`alter table work_items add column title text`,
	} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		scope string
		total int64
	}{{"all", 4}, {"covered", 2}, {"uncovered", 2}} {
		var details []skillCoverageDetailRow
		query := skillCoverageDetailsQuery("r.deleted_at is null and r.completed_at >= '2026-09-01'", c.scope, metricsPage{Limit: 1, Offset: 0})
		if err := tx.Raw(query).Scan(&details).Error; err != nil {
			t.Fatal(err)
		}
		if len(details) != 1 || details[0].TotalCount != c.total {
			t.Fatalf("%s details: %+v", c.scope, details)
		}
		if c.scope == "covered" && !details[0].Covered {
			t.Fatal("covered filter failed")
		}
		if c.scope == "uncovered" && details[0].Covered {
			t.Fatal("uncovered filter failed")
		}
		var page2 []skillCoverageDetailRow
		if err := tx.Raw(skillCoverageDetailsQuery("r.deleted_at is null and r.completed_at >= '2026-09-01'", c.scope, metricsPage{Limit: 1, Offset: 1})).Scan(&page2).Error; err != nil {
			t.Fatal(err)
		}
		if len(page2) != 1 || page2[0].WorkItemID == details[0].WorkItemID || page2[0].TotalCount != c.total {
			t.Fatalf("pagination: %+v", page2)
		}
	}
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)
	var rows []skillCoverageAggregateRow
	args := []any{from, to, from, to, from.AddDate(0, -1, 0)}
	if err := tx.Raw(skillCoverageQuery("r.deleted_at is null", 1), args...).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"summary", "current", "trend"} {
		found := false
		for _, row := range rows {
			if row.Scope == scope {
				found = true
				if row.TotalTasks != 4 || row.CoveredTasks != 2 || row.Runs != 4 || row.SuccessfulRuns != 1 || row.InProgressRuns != 1 {
					t.Fatalf("%s = %+v", scope, row)
				}
			}
		}
		if !found {
			t.Fatalf("missing %s", scope)
		}
	}

	t.Run("batch aggregation keeps task eligibility and artifact deduplication", func(t *testing.T) {
		tx.Exec("savepoint coverage_batch")
		defer tx.Exec("rollback to savepoint coverage_batch")
		for _, q := range []string{
			`insert into work_items(id,requirement_id,requirement_node_id) values ('null-node','r','n1'),('started-pending','r','n1'),('cancelled','r','n1'),('invalid','r','n1'),('artifact-edges','r','n1')`,
			`insert into requirement_tasks values
    ('null-node','null-node','r',null,'EXECUTE_SKILL','success',null,null),
    ('started-pending','started-pending','r','n1','EXECUTE_SKILL','pending',now(),null),
    ('cancelled','cancelled','r','n1','EXECUTE_SKILL','cancelled',now(),null),
    ('bad-requirement','invalid','other','n1','EXECUTE_SKILL','success',now(),null),
    ('bad-node','invalid','r','other','EXECUTE_SKILL','success',now(),null),
    ('deleted','invalid','r','n1','EXECUTE_SKILL','success',now(),now()),
    ('other-type','invalid','r','n1','OTHER','success',now(),null),
    ('not-started','invalid','r','n1','EXECUTE_SKILL','pending',null,null),
    ('cancelled-unstarted','invalid','r','n1','EXECUTE_SKILL','cancelled',null,null),
    ('draft-only','artifact-edges','r','n1','EXECUTE_SKILL','success',null,null),
    ('deleted-final','artifact-edges','r','n1','EXECUTE_SKILL','success',null,null),
    ('inactive-final','artifact-edges','r','n1','EXECUTE_SKILL','success',null,null),
    ('other-artifact','artifact-edges','r','n1','EXECUTE_SKILL','success',null,null)`,
			`insert into task_artifacts values
    ('edge1','null-node','FINAL','ACTIVE',null),('edge2','null-node','FINAL','ACTIVE',null),
    ('edge3','started-pending','FINAL','ACTIVE',null),('edge4','cancelled','DRAFT','ACTIVE',null),
    ('edge5','draft-only','DRAFT','ACTIVE',null),('edge6','deleted-final','FINAL','ACTIVE',now()),
    ('edge7','inactive-final','FINAL','INACTIVE',null),('edge8','other-artifact','OTHER','ACTIVE',null)`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				t.Fatal(err)
			}
		}
		var counts []struct {
			ID                                   string
			Runs, SuccessfulRuns, InProgressRuns int64
			Covered                              bool
		}
		if err := tx.Raw(skillCoverageTaskCTEs("r.deleted_at is null") + ` select id, runs, successful_runs, in_progress_runs, covered from task_counts where id in ('null-node','started-pending','cancelled','invalid','artifact-edges')`).Scan(&counts).Error; err != nil {
			t.Fatal(err)
		}
		if len(counts) != 5 {
			t.Fatalf("missing work items: %+v", counts)
		}
		for _, row := range counts {
			runs, success, progress, covered := int64(1), int64(0), int64(0), true
			switch row.ID {
			case "null-node":
				success = 1
			case "started-pending":
				progress = 1
			case "invalid":
				runs, covered = 0, false
			case "artifact-edges":
				runs = 4
			}
			if row.Runs != runs || row.SuccessfulRuns != success || row.InProgressRuns != progress || row.Covered != covered {
				t.Fatalf("%+v want runs=%d success=%d progress=%d covered=%v", row, runs, success, progress, covered)
			}
		}
	})

	t.Run("early cohort restriction preserves selected range and full month comparisons", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			from, to any
			want     int64
		}{
			{"disjoint range", "2026-01-01", "2026-02-01", 0},
			{"open upper bound", "2026-09-01", nil, 4},
			{"open lower bound", nil, "2026-09-01", 1},
			{"all history", nil, nil, 5},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var result []skillCoverageAggregateRow
				if err := tx.Raw(skillCoverageQuery("r.deleted_at is null", 1), tc.from, tc.to, "2026-09-01", "2026-10-01", "2026-08-01").Scan(&result).Error; err != nil {
					t.Fatal(err)
				}
				counts := map[string]int64{}
				for _, row := range result {
					counts[row.Scope] += row.TotalTasks
				}
				if counts["summary"] != tc.want || counts["current"] != 4 || counts["previous"] != 1 {
					t.Fatalf("counts=%+v selected want %d current=4 previous=1", counts, tc.want)
				}
			})
		}
	})

	t.Run("coverage summary and natural month share Shanghai boundaries", func(t *testing.T) {
		tx.Exec("savepoint coverage_edges")
		defer tx.Exec("rollback to savepoint coverage_edges")
		from, _ := parseMetricsTime("2026-09-01", false)
		to, _ := parseMetricsTime("2026-09-30", true)
		for _, tc := range []struct {
			at   string
			want int64
		}{
			{"2026-08-31T23:59:59+08:00", 0}, {"2026-09-01T00:00:00+08:00", 4},
			{"2026-09-30T23:59:59+08:00", 4}, {"2026-10-01T00:00:00+08:00", 0},
		} {
			if err := tx.Exec(`update requirements set completed_at=? where id='r'`, tc.at).Error; err != nil {
				t.Fatal(err)
			}
			var result []skillCoverageAggregateRow
			if err := tx.Raw(skillCoverageQuery("r.deleted_at is null", 1), from, to, from, to, from.AddDate(0, -1, 0)).Scan(&result).Error; err != nil {
				t.Fatal(err)
			}
			var summary, current int64
			for _, r := range result {
				if r.Scope == "summary" {
					summary = r.TotalTasks
				}
				if r.Scope == "current" {
					current = r.TotalTasks
				}
			}
			if summary != tc.want || current != tc.want {
				t.Fatalf("%s summary=%d current=%d", tc.at, summary, current)
			}
			var details []skillCoverageDetailRow
			if err := tx.Raw(skillCoverageDetailsQuery("r.deleted_at is null and r.completed_at >= $1 and r.completed_at < $2", "all", metricsPage{Limit: 10}), from, to).Scan(&details).Error; err != nil {
				t.Fatal(err)
			}
			if int64(len(details)) != tc.want {
				t.Fatalf("%s details=%d", tc.at, len(details))
			}
		}
	})
	t.Run("template-local code uses title for coverage role", func(t *testing.T) {
		tx.Exec("savepoint coverage_role")
		defer tx.Exec("rollback to savepoint coverage_role")
		if err := tx.Exec(`update requirement_nodes set node_code='research_1',title='需求开发' where id='n3'`).Error; err != nil {
			t.Fatal(err)
		}
		var details []skillCoverageDetailRow
		if err := tx.Raw(skillCoverageDetailsQuery("r.deleted_at is null", "covered", metricsPage{Limit: 10})).Scan(&details).Error; err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range details {
			if r.WorkItemID == "w3" {
				found = true
				if r.NodeCode != "development" {
					t.Fatalf("wrong role %s", r.NodeCode)
				}
			}
		}
		if !found {
			t.Fatal("development task missing")
		}
	})
	roles := map[string]skillCoverageAggregateRow{}
	for _, row := range rows {
		if row.Scope == "role" {
			roles[row.Month] = row
		}
	}
	if len(roles) != 4 || roles["solution_design"].CoveredTasks != 1 || roles["solution_design"].Runs != 2 || roles["testing"].InProgressRuns != 1 || roles["ui_design"].CoveredTasks != 0 {
		t.Fatalf("role scope or task/run deduplication incorrect: %+v", roles)
	}
	for _, row := range rows {
		if row.Scope == "previous" && row.TotalTasks != 1 {
			t.Fatalf("previous=%+v", row)
		}
	}
}
