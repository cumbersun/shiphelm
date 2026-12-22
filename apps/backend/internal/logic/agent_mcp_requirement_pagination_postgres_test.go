// @owner Jory — REQ-6943: cursor pages must preserve database timestamp precision.
package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRequirementPaginationPostgresSubsecondTies(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated req6943_test")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	var name string
	if err := db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || name != "req6943_test" {
		t.Fatal("isolated database required", err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec(`CREATE TEMP TABLE requirements (
	 id uuid PRIMARY KEY, requirement_no text, title text, status text, priority text,
	 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL, deleted_at timestamptz,
	 extra jsonb DEFAULT '{}', template_id uuid, current_visible_node_id uuid) ON COMMIT DROP`).Error; err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	creationZone := time.FixedZone("fixture UTC+8", 8*60*60)
	rows := make([]*model.Requirements, 0, 28)
	for i := 1; i <= 28; i++ {
		// Two rows share each update time; all creation times are distinct within one second.
		at := base.Add(time.Duration((i-1)/2) * 27000 * time.Microsecond)
		created := base.Add(-24 * time.Hour).Add(time.Duration(i) * 27001 * time.Microsecond).In(creationZone)
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		no := fmt.Sprintf("REQ-%d", 200-i) // Smaller numbers were created later in this fixture.
		if err := tx.Exec(`INSERT INTO requirements(id,requirement_no,title,status,priority,created_at,updated_at,deleted_at)
		 VALUES(?,?,?,'ACTIVE','P2',?,?,NULL)`, id, no, fmt.Sprint(i), created, at).Error; err != nil {
			t.Fatal(err)
		}
		rows = append(rows, &model.Requirements{Id: id, RequirementNo: no, Title: fmt.Sprint(i), Status: "ACTIVE", Priority: "P2", CreatedAt: created, UpdatedAt: at})
	}
	type wireRequirement struct {
		ID            string    `json:"id"`
		RequirementNo string    `json:"requirement_no"`
		CreatedAt     time.Time `json:"created_at"`
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, uuid.NewString())
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	service := &svc.ServiceContext{DefaultDB: tx}
	service.RequirementsModel = &requirementListRequirementsModel{}
	for _, mode := range []string{"postgres", "memory"} {
		t.Run(mode, func(t *testing.T) {
			l := NewAgentMCPLogic(ctx, service)
			if mode == "memory" {
				l = newDateFilterLogic(rows)
			}
			for _, size := range []int{1, 3, 10, 27, 100} {
				t.Run(fmt.Sprint(size), func(t *testing.T) {
					seen := map[string]bool{}
					var published []wireRequirement
					cursor := ""
					var previous *model.Requirements
					byID := map[string]*model.Requirements{}
					for _, row := range rows {
						byID[row.Id] = row
					}
					for page := 0; page < 40; page++ {
						req := &types.AgentRequirementListRequest{Limit: &size}
						if cursor != "" {
							req.Cursor = &cursor
						}
						got, err := l.SearchRequirements(req)
						if err != nil {
							t.Fatal(err)
						}
						if got.Total != 28 || len(got.Requirements) > size || got.Truncated != (got.NextCursor != "") {
							t.Fatalf("inconsistent page: total=%d rows=%d limit=%d truncated=%v cursor=%q",
								got.Total, len(got.Requirements), size, got.Truncated, got.NextCursor)
						}
						payload, err := json.Marshal(got)
						if err != nil {
							t.Fatal(err)
						}
						var wirePage struct {
							Requirements []wireRequirement `json:"requirements"`
						}
						if err := json.Unmarshal(payload, &wirePage); err != nil {
							t.Fatal(err)
						}
						for _, item := range wirePage.Requirements {
							if seen[item.ID] {
								t.Fatalf("duplicate %s", item.ID)
							}
							row := byID[item.ID]
							if row == nil || item.RequirementNo != row.RequirementNo {
								t.Fatalf("unexpected requirement %s %s", item.ID, item.RequirementNo)
							}
							if !item.CreatedAt.Equal(row.CreatedAt) || item.CreatedAt.Location() != time.UTC {
								t.Fatalf("%s created_at=%s, want %s", item.RequirementNo, item.CreatedAt, row.CreatedAt.UTC())
							}
							if previous != nil && (row.UpdatedAt.After(previous.UpdatedAt) || (row.UpdatedAt.Equal(previous.UpdatedAt) && row.Id <= previous.Id)) {
								t.Fatal("page order differs from database order")
							}
							seen[item.ID] = true
							previous = row
							published = append(published, item)
						}
						cursor = got.NextCursor
						if cursor == "" {
							break
						}
						if page == 39 {
							t.Fatal("cursor did not terminate")
						}
					}
					if len(seen) != 28 {
						t.Fatalf("cursor ended with %d/28 rows", len(seen))
					}
					sort.Slice(published, func(i, j int) bool { return published[i].CreatedAt.Before(published[j].CreatedAt) })
					for i, want := range []string{"REQ-199", "REQ-198", "REQ-197"} {
						if published[i].RequirementNo != want {
							t.Fatalf("creation rank %d: got %s, want %s", i+1, published[i].RequirementNo, want)
						}
					}
				})
			}
		})
	}
	t.Run("opt in workflow projection matches native terminal and unassigned statuses", func(t *testing.T) {
		fixture, readErr := os.ReadFile("testdata/agent_requirement_statistics.sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		// Reuse the native resolver fixture definitions, excluding its separate
		// requirements table and the second ALTER/visibility fixture section.
		parts := strings.Split(string(fixture), "ALTER TABLE requirements")
		ddl := parts[0]
		ddl = ddl[strings.Index(ddl, "CREATE TEMP TABLE roles"):]
		if err := tx.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
		for i, row := range rows {
			status := []string{"DONE", "TERMINATED", "ACTIVE"}[i%3]
			if err := tx.Exec("UPDATE requirements SET status=? WHERE id=?", status, row.Id).Error; err != nil {
				t.Fatal(err)
			}
		}
		activeID := rows[2].Id
		template, phase, node, templatePhase := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		for _, step := range []struct {
			sql  string
			args []any
		}{
			{"UPDATE requirements SET template_id=? WHERE id=?", []any{template, activeID}},
			{"INSERT INTO requirement_phases(id,phase_code,phase_order) VALUES(?,'qa',1)", []any{phase}},
			{"INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,node_code,status,sort_order,skip_task_generation) VALUES(?,?,?,'qa','pending',1,true)", []any{node, activeID, phase}},
			{"INSERT INTO requirement_template_phases(id,template_id,phase_code) VALUES(?,?,'qa')", []any{templatePhase, template}},
			{"INSERT INTO requirement_template_nodes(template_phase_id,node_code,status_text) VALUES(?,'qa','测试中')", []any{templatePhase}},
		} {
			if err := tx.Exec(step.sql, step.args...).Error; err != nil {
				t.Fatal(err)
			}
		}
		l := NewAgentMCPLogic(ctx, service)
		size := 3
		cursor := ""
		seen := map[string]bool{}
		for page := 0; page < 20; page++ {
			req := &types.AgentRequirementListRequest{Limit: &size, IncludeWorkflowStatus: true}
			if cursor != "" {
				req.Cursor = &cursor
			}
			got, err := l.SearchRequirements(req)
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range got.Requirements {
				if item.WorkflowStatus == nil {
					t.Fatal("requested workflow status omitted")
				}
				want := map[string]string{"completed": "completed", "terminated": "terminated", "in_progress": ""}[item.Status]
				if item.ID == activeID {
					want = "测试中"
				}
				if *item.WorkflowStatus != want {
					t.Fatalf("same-dimension workflow status=%q want=%q", *item.WorkflowStatus, want)
				}
				if seen[item.ID] {
					t.Fatal("duplicate while projecting statuses")
				}
				seen[item.ID] = true
			}
			cursor = got.NextCursor
			if cursor == "" {
				break
			}
		}
		if len(seen) != 28 {
			t.Fatalf("projected %d of28", len(seen))
		}
	})

}
