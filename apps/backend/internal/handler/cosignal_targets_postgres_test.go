package handler

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/envconfig"
	"github.com/zeromicro/go-zero/core/conf"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Opt-in, read-only contract against the actual UUID/varchar schema. No rows are written.
func TestCosignalTargetPostgresColumnCompatibility(t *testing.T) {
	file := os.Getenv("COSIGNAL_TARGET_TEST_CONFIG")
	if file == "" {
		t.Skip("set COSIGNAL_TARGET_TEST_CONFIG for read-only PostgreSQL schema validation")
	}
	backend := filepath.Dir(filepath.Dir(file))
	if err := envconfig.LoadOptional(filepath.Join(backend, "../../.env"), filepath.Join(backend, ".env")); err != nil {
		t.Fatal("env load failed")
	}
	var c struct{ Databases map[string]config.PGConf }
	if conf.Load(file, &c, conf.UseEnv()) != nil {
		t.Fatal("database config load failed")
	}
	db, err := c.Databases[config.DefaultDBKey].Connect()
	if err != nil {
		t.Fatal("database connection failed")
	}
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx := db.WithContext(ctx).Begin(&sql.TxOptions{ReadOnly: true})
	if tx.Error != nil {
		t.Fatal("read-only transaction failed")
	}
	defer tx.Rollback()
	const absent = "00000000-0000-0000-0000-000000000000"
	var rows []researchTargetRow
	if err = researchTargetCandidates(tx, absent).Limit(1).Scan(&rows).Error; err != nil {
		t.Fatalf("candidate query: %v", err)
	}
	var row researchTargetRow
	if err = researchTargetNames(tx, absent).Scan(&row).Error; err != nil {
		t.Fatalf("binding names query: %v", err)
	}
}
