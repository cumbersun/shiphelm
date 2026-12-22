package productacceptance

import (
	"testing"
	"time"
)

func TestScheduleControllerFutureChangesAndStaleTimer(t *testing.T) {
	now := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	settings := ScheduleSettings{Enabled: true, Ready: true, Schedule: "17:00", Fingerprint: "v1"}
	var controller ScheduleController
	plan, err := controller.Observe(now, settings)
	if err != nil || !plan.At.Equal(now.Add(time.Hour)) {
		t.Fatalf("initial plan %+v %v", plan, err)
	}
	old := plan
	settings.Fingerprint = "v2"
	settings.Schedule = "18:00"
	plan, err = controller.Observe(now.Add(30*time.Minute), settings)
	if err != nil || !plan.At.Equal(now.Add(2*time.Hour)) {
		t.Fatalf("future adjustment %+v %v", plan, err)
	}
	if _, ok, err := controller.Fire(old, old.At, settings); err != nil || ok {
		t.Fatalf("obsolete timer fired %v %v", ok, err)
	}
	// Recheck the live config even when the polling observer has not run yet.
	settings.Enabled = false
	if _, ok, err := controller.Fire(plan, plan.At, settings); err != nil || ok {
		t.Fatalf("disabled old timer fired %v %v", ok, err)
	}
	settings.Enabled = true
	settings.Schedule = "16:00"
	settings.Fingerprint = "v3"
	plan, err = controller.Observe(now.Add(90*time.Minute), settings)
	if err != nil || plan.At.In(shanghai()).Day() != 13 {
		t.Fatalf("past time caught up %+v %v", plan, err)
	}
}
func TestScheduleControllerBootstrapAndSingleFire(t *testing.T) {
	before := time.Date(2026, 11, 6, 8, 59, 0, 0, time.UTC)
	settings := ScheduleSettings{Enabled: true, Ready: false, Schedule: "17:00", Fingerprint: "v1"}
	var controller ScheduleController
	plan, err := controller.Observe(before, settings)
	if err != nil || !plan.At.IsZero() {
		t.Fatalf("armed before bootstrap %+v %v", plan, err)
	}
	settings.Ready = true
	after := before.Add(2 * time.Minute)
	plan, err = controller.Observe(after, settings)
	if err != nil || plan.At.In(shanghai()).Day() != 13 {
		t.Fatalf("bootstrap completion caught up %+v %v", plan, err)
	}
	if _, ok, err := controller.Fire(plan, plan.At.Add(-time.Second), settings); err != nil || ok {
		t.Fatal("early timer fired")
	}
	scheduled, ok, err := controller.Fire(plan, plan.At, settings)
	if err != nil || !ok || !scheduled.Equal(plan.At) {
		t.Fatalf("timer didn't fire %v %v", ok, err)
	}
	if _, ok, err := controller.Fire(plan, plan.At, settings); err != nil || ok {
		t.Fatal("same timer fired twice")
	}
}

func TestScheduleControllerDiscardDelayedTimer(t *testing.T) {
	now := time.Date(2026, 11, 6, 8, 59, 0, 0, time.UTC)
	settings := ScheduleSettings{Enabled: true, Ready: true, Schedule: "17:00", Fingerprint: "v1"}
	var c ScheduleController
	token, err := c.Observe(now, settings)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := c.Fire(token, token.At.Add(10*time.Minute), settings); err == nil || ok {
		t.Fatalf("delayed old timer caught up %v %v", ok, err)
	}
	next, err := c.Observe(token.At.Add(10*time.Minute), settings)
	if err != nil || !next.At.Equal(token.At.AddDate(0, 0, 7)) {
		t.Fatalf("next future timer %+v %v", next, err)
	}
}

func TestScheduleControllerDoesNotArmBeforeInitialDeploymentWeek(t *testing.T) {
	now := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	settings := ScheduleSettings{Enabled: true, Ready: true, Schedule: "17:00", Fingerprint: "first-week", InitialWeekStart: "2026-11-09"}
	var controller ScheduleController
	plan, err := controller.Observe(now, settings)
	if err != nil || !plan.At.Equal(time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("pre-deployment timer %+v %v", plan, err)
	}
}
