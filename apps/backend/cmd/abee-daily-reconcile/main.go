// Command abee-daily-reconcile performs an explicit positive-only test recovery.
// It never sends a message. Default is read-only; --apply persists the unique
// remotely verified receipt using an immutable snapshot compare-and-set.
package main

import (
	"context"
	"flag"
	"fmt"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"time"
)

type previewStore struct {
	repo.AbeeDailyUnknownReceiptRepository
}

func (s previewStore) ConfirmUnknown(context.Context, repo.AbeeDailyUnknownReceipt, string, time.Time) error {
	return nil
}
func main() {
	job := flag.String("job", "", "exact unresolved job ID")
	chat := flag.String("chat", "", "exact test chat ID")
	apply := flag.Bool("apply", false, "persist an exact verified receipt (never resend)")
	flag.Parse()
	if *job == "" || *chat == "" || os.Getenv("ABEE_RECONCILE_ENV") != "test" {
		fmt.Fprintln(os.Stderr, "requires --job, --chat and ABEE_RECONCILE_ENV=test")
		os.Exit(2)
	}
	dsn, app, secret, base := os.Getenv("ABEE_RECONCILE_DSN"), os.Getenv("ABEE_RECONCILE_APP_ID"), os.Getenv("ABEE_RECONCILE_APP_SECRET"), os.Getenv("ABEE_RECONCILE_OPEN_BASE_URL")
	if dsn == "" || app == "" || secret == "" || base == "" {
		fmt.Fprintln(os.Stderr, "required private connection environment is incomplete")
		os.Exit(2)
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		fmt.Fprintln(os.Stderr, "database unavailable; no state changed")
		os.Exit(1)
	}
	raw, e := db.DB()
	if e != nil {
		fmt.Fprintln(os.Stderr, "database unavailable")
		os.Exit(1)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(2)
	var store repo.AbeeDailyUnknownReceiptRepository = repo.NewAbeeDailyUnknownReceiptRepository(db)
	if !*apply {
		store = previewStore{store}
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	client := larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: base, AppID: app, AppSecret: secret})
	id, e := logic.ReconcileAbeeDailyUnknown(ctx, store, client, *job, "test", app, *chat)
	if e != nil {
		fmt.Fprintln(os.Stderr, "receipt not confirmed; UNKNOWN preserved; perform read-only diagnostics locally")
		os.Exit(1)
	}
	fmt.Printf("verified_message_id=%s applied=%t no_send=true\n", id, *apply)
}
