package logic

import (
	"context"
	"database/sql"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRequirementCollaborationBusinessReadContract(t *testing.T) {
	for _, tc := range []struct {
		name      string
		initiator string
		lead      string
		selected  []string
		want      []string
	}{
		{"initiator can collaborate", "business-a", "business-b", []string{"business-a", "other", "business-a"}, []string{"business-a", "other"}},
		{"another initiator can collaborate", "business-c", "business-d", []string{"business-c"}, []string{"business-c"}},
		{"clearing does not restore initiator", "business-a", "business-b", []string{}, []string{}},
		{"lead is still excluded", "business-a", "business-a", []string{"business-a", "other"}, []string{"other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &model.Requirements{Id: "req-collaboration", Title: "业务线回归", Extra: "{}",
				BusinessId:     sql.NullString{String: tc.initiator, Valid: true},
				LeadBusinessId: sql.NullString{String: tc.lead, Valid: true}}
			// Use the write-path merge, then fake only the persistence boundary.
			stored := mergeRequirementBusinessLinePatchLinks([]string{"old"}, tc.initiator, tc.lead, tc.initiator, tc.lead, &tc.selected)
			links := map[string][]string{row.Id: stored}
			l := &LifecycleAPILogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{
				BusinessLinkRepo: &fakeWebhookBusinessLinkRepo{requirementIDs: links},
			}}
			builders := sidebarBuilders(l)
			builders["lifecycle list"] = func(row *model.Requirements) (*types.LifecycleRequirement, error) {
				return l.buildRequirementListItem(row, &lifecycleRequirementBatchData{businessIDsByRequirement: links})
			}
			builders["batch list"] = func(row *model.Requirements) (*types.LifecycleRequirement, error) {
				item := (&BatchAPILogic{}).assembleRequirementList(row, nil, nil, nil, nil, links, nil, nil, nil, nil)
				return &item.LifecycleRequirement, nil
			}
			for _, source := range []string{config.RequirementBusinessReadFromOldTable, config.RequirementBusinessReadFromNewTable} {
				t.Run(source, func(t *testing.T) {
					l.svcCtx.Config.RequirementBusinessReadFromTable = source
					if source == config.RequirementBusinessReadFromNewTable {
						db := openTerminateBusinessLineDB(t, true)
						l.svcCtx.DefaultDB = db
						if err := model.ReplaceRequirementBusinessLines(l.ctx, db, row.Id, tc.initiator, tc.lead, tc.selected); err != nil {
							t.Fatal(err)
						}
						lines, err := model.LoadRequirementBusinessLinesByRequirementIDs(l.ctx, db, []string{row.Id})
						if err != nil {
							t.Fatal(err)
						}
						builders["lifecycle list"] = func(row *model.Requirements) (*types.LifecycleRequirement, error) {
							return l.buildRequirementListItem(row, &lifecycleRequirementBatchData{businessLinesByRequirement: lines})
						}
						// The separate batch endpoint has no new-table switch; it is covered above.
						delete(builders, "batch list")
					}
					for name, build := range builders {
						t.Run(name, func(t *testing.T) {
							if source == config.RequirementBusinessReadFromNewTable && name != "lifecycle list" {
								sqlDB, mock, err := sqlmock.New()
								if err != nil {
									t.Fatal(err)
								}
								defer sqlDB.Close()
								db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
								if err != nil {
									t.Fatal(err)
								}
								l.svcCtx.DefaultDB = db
								rows := sqlmock.NewRows([]string{"business_id", "business_type"}).AddRow(tc.initiator, "INITIATOR").AddRow(tc.lead, "LEAD")
								for _, id := range tc.want {
									rows.AddRow(id, "COLLABORATION")
								}
								mock.ExpectQuery(`FROM "requirement_business_line"`).WithArgs(row.Id).WillReturnRows(rows)
								mock.ExpectQuery(`SELECT r.id,`).WithArgs(row.Id).WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}))
								defer func() {
									if err := mock.ExpectationsWereMet(); err != nil {
										t.Error(err)
									}
								}()
							}
							got, err := build(row)
							if err != nil {
								t.Fatal(err)
							}
							if !reflect.DeepEqual(got.BusinessIDs, tc.want) {
								t.Fatalf("businessIds = %v, want %v", got.BusinessIDs, tc.want)
							}
							if got.BusinessID != tc.initiator || got.LeadBusinessID != tc.lead {
								t.Fatal("business identities changed")
							}
							body := sidebarJSON(t, got)
							wantJSON := make([]any, len(tc.want))
							for i, id := range tc.want {
								wantJSON[i] = id
							}
							// The existing API omits empty collaboration arrays.
							if len(tc.want) == 0 && body["businessIds"] == nil {
								return
							}
							if !reflect.DeepEqual(body["businessIds"], wantJSON) {
								t.Fatalf("serialized businessIds = %#v, want %#v", body["businessIds"], wantJSON)
							}
						})
					}
				})
			}
		})
	}
}
