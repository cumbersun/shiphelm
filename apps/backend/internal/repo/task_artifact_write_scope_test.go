package repo

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"github.com/DATA-DOG/go-sqlmock"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
	"testing"
)

func TestArtifactWriteScopeDenialRollsBackBeforeAnyMutation(t *testing.T) {
	for _, name := range []string{"create", "link", "replace", "delete", "type"} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			denied := errors.New("permission revoked before commit")
			ctx := WithTaskArtifactWriteScope(context.Background(), TaskArtifactWriteScope{Authorize: func(context.Context, storex.Session) error { return denied }})
			mock.ExpectBegin()
			mock.ExpectRollback()
			repository := NewModelTaskArtifactRepository(sqladapter.ModelConnFromDB(db), nil, nil)
			switch name {
			case "create":
				_, err = repository.Create(ctx, CreateArtifactInput{})
			case "link":
				_, err = repository.(TaskArtifactLinkCreator).CreateLink(ctx, CreateLinkArtifactInput{})
			case "replace":
				_, err = repository.ReplaceContent(ctx, "artifact", CreateArtifactInput{})
			case "delete":
				err = repository.Delete(ctx, "artifact", "user")
			case "type":
				_, err = repository.UpdateArtifactType(ctx, "artifact", "FINAL", "user")
			}
			if !errors.Is(err, denied) {
				t.Fatalf("mutation bypassed transaction guard: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestArtifactLinkOwnerBindingFailureRollsBackCreation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	denied := errors.New("owner binding unavailable")
	bound := false
	ctx := WithTaskArtifactWriteScope(context.Background(), TaskArtifactWriteScope{
		Authorize: func(context.Context, storex.Session) error { return nil },
		BindCreated: func(_ context.Context, _ storex.Session, id string) error {
			if id == "" {
				t.Fatal("missing generated artifact identity")
			}
			bound = true
			return denied
		},
	})
	mock.ExpectBegin()
	mock.ExpectExec(`insert into "public"\."task_artifacts"`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectRollback()
	_, err = NewModelTaskArtifactRepository(sqladapter.ModelConnFromDB(db), nil, nil).(TaskArtifactLinkCreator).CreateLink(ctx, CreateLinkArtifactInput{Title: "review document", SourceURL: "https://example.test"})
	if !errors.Is(err, denied) || !bound {
		t.Fatalf("creation escaped failed owner binding: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
