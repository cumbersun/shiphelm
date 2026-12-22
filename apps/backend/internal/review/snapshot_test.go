package review

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBuildSourceSnapshotCollaborationContract(t *testing.T) {
	for _, tc := range []struct {
		name, initiator, lead string
		stored, want          []string
	}{
		{"initiator participates", "a", "b", []string{"a", "b", "c"}, []string{"a", "c"}},
		{"another initiator", "c", "b", []string{"a", "b", "c"}, []string{"a", "c"}},
		{"initiator is lead", "a", "a", []string{"a", "c"}, []string{"c"}},
		{"empty collaboration", "a", "b", nil, []string{}},
		{"initiator not selected", "a", "b", []string{"c"}, []string{"c"}},
		{"no lead", "a", "", []string{"a", "c"}, []string{"a", "c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("FROM requirements r").WithArgs("req-test").WillReturnRows(sqlmock.NewRows([]string{"id", "title", "business_id", "lead_business_id"}).AddRow("req-test", "规则回归", tc.initiator, tc.lead))
			links := sqlmock.NewRows([]string{"id", "name"})
			for _, id := range tc.stored {
				links.AddRow(id, "业务线 "+id)
			}
			mock.ExpectQuery("FROM requirement_business rb").WithArgs("req-test").WillReturnRows(links)
			mock.ExpectQuery("FROM requirement_participants rp").WithArgs("req-test").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
			snapshot, err := BuildSourceSnapshot(context.Background(), db, "req-test", nil)
			if err != nil {
				t.Fatal(err)
			}
			// Exercise persisted round BSON and the JSON form contract, not just the filter.
			stored, err := bson.Marshal(AIReviewRound{SourceSnapshot: snapshot})
			if err != nil {
				t.Fatal(err)
			}
			var round AIReviewRound
			if err := bson.Unmarshal(stored, &round); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(round.SourceSnapshot.EditableFields)
			if err != nil {
				t.Fatal(err)
			}
			var form RequirementInfoValues
			if err := json.Unmarshal(body, &form); err != nil {
				t.Fatal(err)
			}
			form = NormalizeRequirementInfoValues(form)
			if !reflect.DeepEqual(form.CollaborationBusinessIDs, tc.want) || !reflect.DeepEqual(namedValueIDs(round.SourceSnapshot.ContextFields.BusinessLines), tc.want) {
				t.Fatalf("snapshot/form collaborations = %v / %v, want %v", namedValueIDs(round.SourceSnapshot.ContextFields.BusinessLines), form.CollaborationBusinessIDs, tc.want)
			}
			if form.InitiatingBusinessID != tc.initiator || form.LeadBusinessID != tc.lead {
				t.Fatal("business identities changed")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
