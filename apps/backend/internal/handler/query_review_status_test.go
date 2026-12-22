package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestReviewDesignStatusOptionWithoutDesignTemplateText(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT DISTINCT.*requirement_template_nodes`).WillReturnRows(sqlmock.NewRows([]string{"status_text"}).AddRow("需求新建").AddRow("预发测试中"))
	options, err := resolveCurrentVisibleNodeOptions(context.Background(), &svc.ServiceContext{DefaultDB: db})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	newCount := 0
	preReleaseCount := 0
	followupCount := 0
	for _, opt := range options {
		if opt.Value == "进行中" && opt.DisplayName == "进行中" {
			followupCount++
		}
		if opt.Value == "设计中" {
			count++
		}
		if opt.Value == "新建" && opt.DisplayName == "新建" {
			newCount++
		}
		if opt.Value == "预发测试中" && opt.DisplayName == "预发测试中" {
			preReleaseCount++
		}
	}
	if followupCount != 1 {
		t.Fatalf("manual follow-up option count=%d", followupCount)
	}
	if count != 1 {
		t.Fatalf("design option count=%d", count)
	}
	if newCount != 1 {
		t.Fatalf("new option count=%d", newCount)
	}
	if preReleaseCount != 1 {
		t.Fatalf("pre-release option count=%d", preReleaseCount)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
