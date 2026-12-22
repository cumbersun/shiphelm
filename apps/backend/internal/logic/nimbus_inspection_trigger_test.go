package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestNimbusInspectionTriggerReady(t *testing.T) {
	if nimbusInspectionTriggerReady(config.NimbusInspectionTriggerConf{}) {
		t.Fatal("empty config should not be ready")
	}
	if nimbusInspectionTriggerReady(config.NimbusInspectionTriggerConf{
		Enabled: true, URL: "http://example", Token: "secret", AppID: 0,
	}) {
		t.Fatal("missing app id should not be ready")
	}
	if nimbusInspectionTriggerReady(config.NimbusInspectionTriggerConf{
		Enabled: true, URL: "http://example", Token: "", AppID: 42,
	}) {
		t.Fatal("missing token should not be ready")
	}
	if !nimbusInspectionTriggerReady(config.NimbusInspectionTriggerConf{
		Enabled: true, URL: "http://example", Token: "secret", AppID: 42,
	}) {
		t.Fatal("enabled url+token+app id should be ready")
	}
}

func TestNimbusInspectionAppIDMatched(t *testing.T) {
	if nimbusInspectionAppIDMatched(0, 42) || nimbusInspectionAppIDMatched(42, 0) || nimbusInspectionAppIDMatched(42, 43) {
		t.Fatal("mismatch or zero should not match")
	}
	if !nimbusInspectionAppIDMatched(42, 42) {
		t.Fatal("same non-zero app id should match")
	}
}

func TestShouldScheduleNimbusInspection(t *testing.T) {
	if !shouldScheduleNimbusInspection(types.NimbusStatusPublished, "processed") {
		t.Fatal("published processed should schedule")
	}
	if shouldScheduleNimbusInspection(types.NimbusStatusPublished, "duplicate") {
		t.Fatal("duplicate must not schedule")
	}
	if shouldScheduleNimbusInspection(types.NimbusStatusApproved, "processed") {
		t.Fatal("non-published must not schedule")
	}
}

func TestNimbusInspectionClaimTargetID(t *testing.T) {
	rows := []nimbusReleaseOrderRow{
		{ID: "row-a", ObjectType: "feat", ObjectID: "req-a", WorkItemID: sql.NullString{String: "task-a", Valid: true}},
		{ID: "row-b", ObjectType: "feat", ObjectID: "req-b", WorkItemID: sql.NullString{String: "task-b", Valid: true}},
		{ID: "row-bug", ObjectType: "bug", ObjectID: "bug-1"},
	}
	got := nimbusInspectionClaimTargetID(rows, types.NimbusReleaseStatusCommand{
		ObjectType: "feat", ObjectID: "req-b", TaskID: "task-b",
	})
	if got != "row-b" {
		t.Fatalf("target=%q, want row-b", got)
	}
	got = nimbusInspectionClaimTargetID(rows, types.NimbusReleaseStatusCommand{
		ObjectType: "bug", ObjectID: "bug-1",
	})
	if got != "row-bug" {
		t.Fatalf("bug target=%q", got)
	}
	got = nimbusInspectionClaimTargetID(rows, types.NimbusReleaseStatusCommand{
		ObjectType: "feat", ObjectID: "missing", TaskID: "x",
	})
	if got != "row-a" {
		t.Fatalf("fallback=%q", got)
	}
}

func TestPostNimbusInspectionTriggerSendsInitiatorAndReason(t *testing.T) {
	var gotToken, gotContentType string
	var gotBody nimbusInspectionTriggerPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Inspection-Token")
		gotContentType = r.Header.Get("Content-Type")
		if r.Method != http.MethodPost {
			t.Errorf("method=%s", r.Method)
		}
		defer r.Body.Close()
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	err := postNimbusInspectionTrigger(t.Context(), config.NimbusInspectionTriggerConf{
		URL: server.URL, Token: "inspect-token",
	}, "creator.user", "需求标题 A")
	if err != nil {
		t.Fatal(err)
	}
	if gotToken != "inspect-token" {
		t.Fatalf("token=%q", gotToken)
	}
	if gotContentType != "application/json" {
		t.Fatalf("content-type=%q", gotContentType)
	}
	if gotBody.Initiator != "creator.user" || gotBody.Reason != "需求标题 A" {
		t.Fatalf("body=%+v", gotBody)
	}
}

func TestPostNimbusInspectionTriggerRejectsNon2xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	err := postNimbusInspectionTrigger(t.Context(), config.NimbusInspectionTriggerConf{
		URL: server.URL, Token: "t",
	}, "u", "r")
	if err == nil {
		t.Fatal("expected error")
	}
}

func stubInspectionClaimAlways(t *testing.T, claimed bool) {
	t.Helper()
	prevClaim := tryClaimNimbusInspectionTrigger
	prevRelease := releaseNimbusInspectionTrigger
	tryClaimNimbusInspectionTrigger = func(context.Context, *svc.ServiceContext, types.NimbusReleaseStatusCommand) (bool, error) {
		return claimed, nil
	}
	releaseNimbusInspectionTrigger = func(context.Context, *svc.ServiceContext, string) {}
	t.Cleanup(func() {
		tryClaimNimbusInspectionTrigger = prevClaim
		releaseNimbusInspectionTrigger = prevRelease
	})
}

func TestMaybeTriggerInspectionAfterPublish(t *testing.T) {
	prevAsync := nimbusInspectionTriggerAsync
	nimbusInspectionTriggerAsync = false
	t.Cleanup(func() { nimbusInspectionTriggerAsync = prevAsync })
	stubInspectionClaimAlways(t, true)

	var hits atomic.Int32
	var gotBody nimbusInspectionTriggerPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		defer r.Body.Close()
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			NimbusIntegration: config.NimbusIntegrationConf{
				InspectionTrigger: config.NimbusInspectionTriggerConf{
					Enabled: true,
					URL:     server.URL,
					Token:   "inspect-token",
					AppID:   42,
				},
			},
		},
		ModelStores: svc.ModelStores{
			RequirementsModel: &taskArtifactRequirementsModel{
				row: &model.Requirements{Id: "req-1", Title: "灰度发布需求"},
			},
		},
	}
	service := NewNimbusIntegrationService(t.Context(), svcCtx)
	command := types.NimbusReleaseStatusCommand{
		TicketNo:       "40154",
		ObjectType:     types.NimbusObjectTypeFeat,
		ObjectID:       "req-1",
		Status:         types.NimbusStatusPublished,
		CreatorUserKey: "alice.key",
		AppID:          42,
	}

	service.maybeTriggerInspectionAfterPublish(command, &types.NimbusCallbackResult{
		TicketNo: "40154", Status: types.NimbusStatusPublished, Result: "processed",
	})
	if hits.Load() != 1 {
		t.Fatalf("hits=%d, want 1", hits.Load())
	}
	if gotBody.Initiator != "alice.key" || gotBody.Reason != "灰度发布需求" {
		t.Fatalf("body=%+v", gotBody)
	}

	hits.Store(0)
	service.maybeTriggerInspectionAfterPublish(command, &types.NimbusCallbackResult{
		Result: "duplicate", Status: types.NimbusStatusPublished,
	})
	if hits.Load() != 0 {
		t.Fatalf("duplicate scheduled trigger")
	}

	hits.Store(0)
	approved := command
	approved.Status = types.NimbusStatusApproved
	service.maybeTriggerInspectionAfterPublish(approved, &types.NimbusCallbackResult{
		Result: "processed", Status: types.NimbusStatusApproved,
	})
	if hits.Load() != 0 {
		t.Fatalf("approved scheduled trigger")
	}

	hits.Store(0)
	disabled := *svcCtx
	disabled.Config.NimbusIntegration.InspectionTrigger.Enabled = false
	NewNimbusIntegrationService(t.Context(), &disabled).maybeTriggerInspectionAfterPublish(command, &types.NimbusCallbackResult{
		Result: "processed", Status: types.NimbusStatusPublished,
	})
	if hits.Load() != 0 {
		t.Fatalf("disabled scheduled trigger")
	}

	hits.Store(0)
	otherApp := command
	otherApp.AppID = 99
	service.maybeTriggerInspectionAfterPublish(otherApp, &types.NimbusCallbackResult{
		Result: "processed", Status: types.NimbusStatusPublished,
	})
	if hits.Load() != 0 {
		t.Fatalf("app mismatch scheduled trigger")
	}
}

func TestMaybeTriggerInspectionSkipsWhenTicketAlreadyClaimed(t *testing.T) {
	prevAsync := nimbusInspectionTriggerAsync
	nimbusInspectionTriggerAsync = false
	t.Cleanup(func() { nimbusInspectionTriggerAsync = prevAsync })
	stubInspectionClaimAlways(t, false)

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	NewNimbusIntegrationService(t.Context(), &svc.ServiceContext{
		Config: config.Config{
			NimbusIntegration: config.NimbusIntegrationConf{
				InspectionTrigger: config.NimbusInspectionTriggerConf{
					Enabled: true, URL: server.URL, Token: "t", AppID: 1,
				},
			},
		},
		ModelStores: svc.ModelStores{
			RequirementsModel: &taskArtifactRequirementsModel{
				row: &model.Requirements{Id: "req-1", Title: "t"},
			},
		},
	}).maybeTriggerInspectionAfterPublish(types.NimbusReleaseStatusCommand{
		TicketNo: "40154", ObjectType: types.NimbusObjectTypeFeat, ObjectID: "req-1",
		Status: types.NimbusStatusPublished, CreatorUserKey: "a", AppID: 1,
	}, &types.NimbusCallbackResult{Result: "processed", Status: types.NimbusStatusPublished})
	if hits.Load() != 0 {
		t.Fatalf("claimed=false should skip HTTP, hits=%d", hits.Load())
	}
}

func TestMaybeTriggerInspectionReleasesClaimOnHTTPFailure(t *testing.T) {
	prevAsync := nimbusInspectionTriggerAsync
	nimbusInspectionTriggerAsync = false
	t.Cleanup(func() { nimbusInspectionTriggerAsync = prevAsync })

	var claimed atomic.Bool
	claimed.Store(true)
	var released atomic.Int32
	prevClaim := tryClaimNimbusInspectionTrigger
	prevRelease := releaseNimbusInspectionTrigger
	tryClaimNimbusInspectionTrigger = func(context.Context, *svc.ServiceContext, types.NimbusReleaseStatusCommand) (bool, error) {
		if !claimed.Load() {
			return false, nil
		}
		return true, nil
	}
	releaseNimbusInspectionTrigger = func(_ context.Context, _ *svc.ServiceContext, ticket string) {
		if ticket != "40154" {
			t.Errorf("release ticket=%q", ticket)
		}
		claimed.Store(false)
		released.Add(1)
	}
	t.Cleanup(func() {
		tryClaimNimbusInspectionTrigger = prevClaim
		releaseNimbusInspectionTrigger = prevRelease
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			NimbusIntegration: config.NimbusIntegrationConf{
				InspectionTrigger: config.NimbusInspectionTriggerConf{
					Enabled: true, URL: server.URL, Token: "t", AppID: 7,
				},
			},
		},
		ModelStores: svc.ModelStores{
			RequirementsModel: &taskArtifactRequirementsModel{
				row: &model.Requirements{Id: "req-1", Title: "灰度"},
			},
		},
	}
	NewNimbusIntegrationService(t.Context(), svcCtx).maybeTriggerInspectionAfterPublish(types.NimbusReleaseStatusCommand{
		TicketNo: "40154", ObjectType: types.NimbusObjectTypeFeat, ObjectID: "req-1",
		Status: types.NimbusStatusPublished, CreatorUserKey: "a", AppID: 7,
	}, &types.NimbusCallbackResult{Result: "processed", Status: types.NimbusStatusPublished})
	if released.Load() != 1 {
		t.Fatalf("release calls=%d", released.Load())
	}
	if claimed.Load() {
		t.Fatal("claim should be released after HTTP failure")
	}
}

func TestMaybeTriggerInspectionAfterPublishBugTitle(t *testing.T) {
	prevAsync := nimbusInspectionTriggerAsync
	nimbusInspectionTriggerAsync = false
	t.Cleanup(func() { nimbusInspectionTriggerAsync = prevAsync })
	stubInspectionClaimAlways(t, true)

	var gotBody nimbusInspectionTriggerPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	service := NewNimbusIntegrationService(t.Context(), &svc.ServiceContext{
		Config: config.Config{
			NimbusIntegration: config.NimbusIntegrationConf{
				InspectionTrigger: config.NimbusInspectionTriggerConf{
					Enabled: true, URL: server.URL, Token: "t", AppID: 9,
				},
			},
		},
		ModelStores: svc.ModelStores{
			BugsModel: &workItemWebhookBugsModel{
				bug: &model.Bugs{Id: "bug-1", Title: "线上崩溃"},
			},
		},
	})
	service.maybeTriggerInspectionAfterPublish(types.NimbusReleaseStatusCommand{
		ObjectType: types.NimbusObjectTypeBug, ObjectID: "bug-1",
		Status: types.NimbusStatusPublished, CreatorUserKey: "bob.key", AppID: 9,
	}, &types.NimbusCallbackResult{Result: "processed", Status: types.NimbusStatusPublished})
	if gotBody.Initiator != "bob.key" || gotBody.Reason != "线上崩溃" {
		t.Fatalf("body=%+v", gotBody)
	}
}

func TestClaimNimbusInspectionTriggerRequiresDB(t *testing.T) {
	_, err := claimNimbusInspectionTriggerOnOrders(t.Context(), &svc.ServiceContext{}, types.NimbusReleaseStatusCommand{TicketNo: "1"})
	if err == nil {
		t.Fatal("expected db error")
	}
}

func TestNimbusInspectionLarkText(t *testing.T) {
	ok := nimbusInspectionLarkText("40154", "alice.key", "灰度需求", true, nil)
	for _, part := range []string{"成功", "40154", "alice.key", "灰度需求"} {
		if !strings.Contains(ok, part) {
			t.Fatalf("ok text=%q missing %q", ok, part)
		}
	}
	fail := nimbusInspectionLarkText("40154", "alice.key", "灰度需求", false, errors.New("status=502"))
	for _, part := range []string{"失败", "40154", "status=502"} {
		if !strings.Contains(fail, part) {
			t.Fatalf("fail text=%q missing %q", fail, part)
		}
	}
}

func TestPostNimbusInspectionLarkText(t *testing.T) {
	var got map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	defer server.Close()

	if err := postNimbusInspectionLarkText(t.Context(), server.URL, "hello"); err != nil {
		t.Fatal(err)
	}
	if got["msg_type"] != "text" {
		t.Fatalf("payload=%v", got)
	}
	content, _ := got["content"].(map[string]any)
	if content["text"] != "hello" {
		t.Fatalf("content=%v", content)
	}
}

func TestNotifyNimbusInspectionLarkSkipsEmptyURL(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	notifyNimbusInspectionLark(t.Context(), "", "should not send")
	notifyNimbusInspectionLark(t.Context(), "  ", "should not send")
	if hits.Load() != 0 {
		t.Fatalf("empty url must skip, hits=%d", hits.Load())
	}
}

func TestMaybeTriggerInspectionNotifiesLarkOnSuccessAndFailure(t *testing.T) {
	prevAsync := nimbusInspectionTriggerAsync
	nimbusInspectionTriggerAsync = false
	t.Cleanup(func() { nimbusInspectionTriggerAsync = prevAsync })
	stubInspectionClaimAlways(t, true)

	var larkHits atomic.Int32
	var larkText string
	lark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		larkHits.Add(1)
		var body struct {
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		defer r.Body.Close()
		_ = json.NewDecoder(r.Body).Decode(&body)
		larkText = body.Content.Text
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer lark.Close()

	qc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer qc.Close()

	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			NimbusIntegration: config.NimbusIntegrationConf{
				InspectionTrigger: config.NimbusInspectionTriggerConf{
					Enabled: true, URL: qc.URL, Token: "t", AppID: 42, LarkWebhookURL: lark.URL,
				},
			},
		},
		ModelStores: svc.ModelStores{
			RequirementsModel: &taskArtifactRequirementsModel{
				row: &model.Requirements{Id: "req-1", Title: "灰度发布需求"},
			},
		},
	}
	NewNimbusIntegrationService(t.Context(), svcCtx).maybeTriggerInspectionAfterPublish(types.NimbusReleaseStatusCommand{
		TicketNo: "40154", ObjectType: types.NimbusObjectTypeFeat, ObjectID: "req-1",
		Status: types.NimbusStatusPublished, CreatorUserKey: "alice.key", AppID: 42,
	}, &types.NimbusCallbackResult{Result: "processed", Status: types.NimbusStatusPublished})
	if larkHits.Load() != 1 || !strings.Contains(larkText, "成功") || !strings.Contains(larkText, "灰度发布需求") {
		t.Fatalf("larkHits=%d text=%q", larkHits.Load(), larkText)
	}

	larkHits.Store(0)
	failQC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failQC.Close()
	svcCtx.Config.NimbusIntegration.InspectionTrigger.URL = failQC.URL
	NewNimbusIntegrationService(t.Context(), svcCtx).maybeTriggerInspectionAfterPublish(types.NimbusReleaseStatusCommand{
		TicketNo: "40155", ObjectType: types.NimbusObjectTypeFeat, ObjectID: "req-1",
		Status: types.NimbusStatusPublished, CreatorUserKey: "alice.key", AppID: 42,
	}, &types.NimbusCallbackResult{Result: "processed", Status: types.NimbusStatusPublished})
	if larkHits.Load() != 1 || !strings.Contains(larkText, "失败") {
		t.Fatalf("failure larkHits=%d text=%q", larkHits.Load(), larkText)
	}
}
