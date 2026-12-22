package competitormonitor

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
)

func cardClick(parent Delivery) *callback.CardActionTriggerEvent {
	tenant, user := "tenant", "hankin-be"
	return &callback.CardActionTriggerEvent{EventV2Base: &larkevent.EventV2Base{Header: &larkevent.EventHeader{AppID: "app", TenantKey: tenant, EventType: "card.action.trigger"}}, Event: &callback.CardActionTriggerRequest{
		Operator: &callback.Operator{OpenID: "ou_user", UserID: &user, TenantKey: &tenant}, Context: &callback.Context{OpenChatID: parent.ChatID, OpenMessageID: parent.MessageID}, Action: &callback.CallBackAction{Value: map[string]interface{}{"action": "competitor_monitor.show_detail", "delivery_id": parent.ID, "item_id": "9ace073420ac819dac3f159aa85a2718c7605a7034050f399dc46d0a71a71b49"}}}}
}
func TestCardActionAuthenticatedTransportDeduplicatesReplies(t *testing.T) {
	s, _, m := testService(t)
	cfg := s.Config()
	cfg.LongConnectionEnabled = true
	s.Config = func() Config { return cfg }
	ctx := context.Background()
	if _, _, err := s.Accept(ctx, fixture(t, "release-report.json")); err != nil {
		t.Fatal("could not accept report without tenant configuration", err)
	}
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var parent Delivery
	s.DB.Where("kind='summary'").First(&parent)
	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			click := cardClick(parent)
			click.EventV2Base.Header.TenantKey = ""
			click.Event.Operator = nil
			reply, err := s.HandleCardAction(ctx, click)
			if err != nil || reply == nil || reply.Toast == nil || reply.Toast.Type != "info" {
				t.Errorf("click rejected: %v %+v", err, reply)
			}
		}()
	}
	wg.Wait()
	var count int64
	s.DB.Model(&Delivery{}).Where("kind='detail' AND parent_id=?", parent.ID).Count(&count)
	if count != 1 {
		t.Fatal("duplicate detail intents", count)
	}
	s.DispatchOnce(ctx)
	if m.replies != 1 {
		t.Fatal("duplicate replies", m.replies)
	}
	reply, err := s.HandleCardAction(ctx, cardClick(parent))
	if err != nil || reply.Toast.Type != "info" {
		t.Fatal(err)
	}
	s.DispatchOnce(ctx)
	if m.replies != 1 {
		t.Fatal("repeat click resent detail")
	}
}
func TestCardActionRejectsForeignContextAndIgnoresOtherActions(t *testing.T) {
	s, _, _ := testService(t)
	cfg := s.Config()
	cfg.LongConnectionEnabled = true
	s.Config = func() Config { return cfg }
	ctx := context.Background()
	s.Accept(ctx, fixture(t, "release-report.json"))
	s.Prepare(ctx)
	s.DispatchOnce(ctx)
	var parent Delivery
	s.DB.Where("kind='summary'").First(&parent)
	for _, mutate := range []func(*callback.CardActionTriggerEvent){
		func(e *callback.CardActionTriggerEvent) { e.EventV2Base.Header.AppID = "foreign" },
		func(e *callback.CardActionTriggerEvent) { e.Event.Context = nil },
		func(e *callback.CardActionTriggerEvent) { e.Event.Context.OpenChatID = "foreign" },
		func(e *callback.CardActionTriggerEvent) { e.Event.Context.OpenMessageID = "foreign" },
		func(e *callback.CardActionTriggerEvent) { e.Event.Action.Value["item_id"] = "foreign" },
	} {
		e := cardClick(parent)
		mutate(e)
		r, _ := s.HandleCardAction(ctx, e)
		if r == nil || r.Toast == nil || r.Toast.Type != "error" {
			b, _ := json.Marshal(r)
			t.Fatal("foreign context accepted", string(b))
		}
	}
	var count int64
	s.DB.Model(&Delivery{}).Where("kind='detail'").Count(&count)
	if count != 0 {
		t.Fatal("unauthorized detail queued")
	}
	e := cardClick(parent)
	e.Event.Action.Value["action"] = "another.feature"
	r, err := s.HandleCardAction(ctx, e)
	if err != nil || r.Toast != nil {
		t.Fatal("intercepted unrelated card", err)
	}
	cfg.LongConnectionEnabled = false
	r, err = s.HandleCardAction(ctx, cardClick(parent))
	if err != nil || r.Toast == nil || r.Toast.Type != "error" {
		t.Fatal("disabled feature accepted click")
	}
}

func TestCardActionAllowsGroupRecipientWithoutPlatformOrOwnerProfile(t *testing.T) {
	s, _, m := testService(t)
	cfg := s.Config()
	cfg.LongConnectionEnabled = true
	s.Config = func() Config { return cfg }
	ctx := context.Background()
	if _, _, err := s.Accept(ctx, fixture(t, "release-report.json")); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var parent Delivery
	s.DB.Where("kind='summary'").First(&parent)
	s.Directory = nil
	event := cardClick(parent)
	event.Event.Operator.OpenID = "ou_group_only"
	user := "group-only-account"
	event.Event.Operator.UserID = &user
	for n := 0; n < 2; n++ {
		reply, err := s.CardActionCallback(ctx, event)
		if err != nil || reply == nil || reply.Toast == nil || reply.Toast.Type != "info" {
			t.Fatal("group recipient was blocked by platform permissions", reply, err)
		}
	}
	if _, err := s.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if m.replies != 1 {
		t.Fatal("detail missing or sent more than once", m.replies)
	}
}
