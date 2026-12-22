package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestWeeklyPoolRejectsMissingOrInvalidSpaceScopeBeforeDatabase(t *testing.T) {
	for _, body := range []string{`{}`, `{"SpaceIDs":[]}`, `{"SpaceIDs":["invalid"]}`, `{"SpaceIDs":["00000000-0000-0000-0000-000000000000"]}`} {
		t.Run(body, func(t *testing.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			store := &Store{db: db, inTx: true, now: time.Now}
			_, err = store.freezeWeeklyRequirements(context.Background(), Run{ConfigSnapshot: json.RawMessage(body), InitialWeekStart: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), CutoffAt: time.Now()})
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("missing/invalid scope reached source scan: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
