package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/zeromicro/go-zero/core/logx"
	"go.opentelemetry.io/otel/trace"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/review"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestInnerInformationRecoveryContract(t *testing.T) {
	const id = "c700bdb4-b68f-4370-bcb3-ac769dabe0af"
	for _, tc := range []struct {
		name, id string
		err      error
		status   int
	}{
		{"no user authorization required", id, nil, 200},
		{"invalid id", "WI-35968", nil, 400},
		{"missing", id, review.NewError(404, "REVIEW_WORK_ITEM_NOT_FOUND", "missing", false), 404},
		{"conflict", id, review.NewError(409, "REVIEW_RECOVERY_CONFLICT", "conflict", false), 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			h := innerInformationRecoveryHandler(func(_ context.Context, got string) (*review.InformationRecoveryResult, error) {
				called = true
				if got != id {
					t.Fatalf("id=%s", got)
				}
				return &review.InformationRecoveryResult{WorkItemID: id, RoundID: "round-1", Status: "pending_confirm", Recovered: true}, tc.err
			})
			r := pathvar.WithVars(httptest.NewRequest(http.MethodPost, "/internal/v1/review-work-items/"+tc.id+"/recover", nil), map[string]string{"work_item_id": tc.id})
			w := httptest.NewRecorder()
			h(w, r)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if tc.status == 400 && called {
				t.Fatal("invalid request mutated data")
			}
			if tc.status == 200 {
				var body struct {
					Data review.InformationRecoveryResult `json:"data"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if body.Data.WorkItemID != id || !body.Data.Recovered {
					t.Fatalf("body=%s", w.Body.String())
				}
			}
		})
	}
}

func TestInnerInformationRecoveryLogRIDMatchesResponse(t *testing.T) {
	for _, withSpan := range []bool{false, true} {
		t.Run(fmt.Sprintf("span=%t", withSpan), func(t *testing.T) {
			var logs bytes.Buffer
			logx.SetWriter(logx.NewWriter(&logs))
			defer logx.SetWriter(logx.NewWriter(os.Stderr))
			h := innerInformationRecoveryHandler(func(ctx context.Context, id string) (*review.InformationRecoveryResult, error) {
				logx.WithContext(ctx).Errorw("test recovery error")
				return nil, review.NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", true)
			})
			r := pathvar.WithVars(httptest.NewRequest(http.MethodPost, "/recover", nil), map[string]string{"work_item_id": "c700bdb4-b68f-4370-bcb3-ac769dabe0af"})
			rid := "fallback-rid"
			r.Header.Set("X-Trace-ID", rid)
			if withSpan {
				rid = "8ac656831771a9b6ea29b4ff064e67ca"
				tid, _ := trace.TraceIDFromHex(rid)
				sid, _ := trace.SpanIDFromHex("0000000000000001")
				r = r.WithContext(trace.ContextWithSpanContext(r.Context(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid})))
			}
			w := httptest.NewRecorder()
			h(w, r)
			var body struct {
				RID string `json:"rid"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != 503 || body.RID != rid || !strings.Contains(logs.String(), `"rid":"`+rid+`"`) {
				t.Fatalf("response=%s logs=%s", w.Body.String(), logs.String())
			}
		})
	}
}
