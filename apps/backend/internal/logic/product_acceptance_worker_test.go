package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
	"time"
)

func TestAcceptanceWorkerReadinessAndScope(t *testing.T) {
	var cfg config.Config
	cfg.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{Enabled: true, Schedule: "17:00"}
	if _, _, _, err := acceptanceWorkerConfiguration(&cfg); err == nil {
		t.Fatal("missing initial scope armed worker")
	}
	cfg.ProductAcceptanceReview.InitialWeekStart = "2026-11-02"
	cfg.ProductAcceptanceReview.SpaceIDs = []string{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}
	if _, _, _, err := acceptanceWorkerConfiguration(&cfg); err == nil {
		t.Fatal("missing source URL armed worker")
	}
	cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
	snapshot, key, _, err := acceptanceWorkerConfiguration(&cfg)
	if err != nil || key == "" || snapshot.Schedule != "17:00" {
		t.Fatalf("configuration %+v %s %v", snapshot, key, err)
	}
	cfg.ProductAcceptanceReview.Schedule = "18:00"
	_, changed, _, err := acceptanceWorkerConfiguration(&cfg)
	if err != nil || key != changed {
		t.Fatal("timing change unnecessarily reset completed source scan")
	}
}
func TestAcceptanceLeaseRenewalCancelsWorkOnLoss(t *testing.T) {
	lost := errors.New("lease lost")
	canceled := false
	err := runAcceptanceWithLease(context.Background(), time.Millisecond, func(context.Context) error { return lost }, func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			canceled = true
			return ctx.Err()
		case <-time.After(time.Second):
			t.Fatal("lease loss didn't cancel work")
			return nil
		}
	})
	if !errors.Is(err, lost) || !canceled {
		t.Fatalf("lost lease %v canceled %v", err, canceled)
	}
}
func TestAcceptanceLeaseRenewalStopsAfterWork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	err := runAcceptanceWithLease(ctx, time.Hour, func(context.Context) error { t.Error("renewed after work"); return nil }, func(context.Context) error { close(done); return nil })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	default:
		t.Fatal("work not executed")
	}
}

func TestAcceptanceWorkerReadsPublishedConfig(t *testing.T) {
	service := &svc.ServiceContext{}
	first := config.Config{}
	first.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{Enabled: true, InitialWeekStart: "2026-11-02", PMOUserID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Schedule: "17:00"}
	first.ProductAcceptanceReview.SpaceIDs = []string{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}
	first.LarkNotify.BoardBaseURL = "https://codrive.test"
	service.SetLiveConfig(&first)
	original, _, fingerprint, err := acceptanceWorkerConfiguration(service.ConfPtr())
	if err != nil {
		t.Fatal(err)
	}
	next := first
	next.ProductAcceptanceReview.Schedule = "18:00"
	next.ProductAcceptanceReview.LeaderBusinesses = map[string][]string{"new-leader": {"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}}
	service.SetLiveConfig(&next)
	updated, _, changed, err := acceptanceWorkerConfiguration(service.ConfPtr())
	if err != nil || updated.Schedule != "18:00" || changed == fingerprint || original.Schedule != "17:00" {
		t.Fatalf("live config %+v %v", updated, err)
	}
	if len(original.LeaderBusinesses) != 0 {
		t.Fatal("published replacement mutated old snapshot")
	}
}
