package handler

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http/httptest"
	"strings"
	"testing"
)

type receiptMessageFake struct{ executionServiceFake }

func (f *receiptMessageFake) CreateMessageRun(_ context.Context, in lc.CreateMessageRunInput) (lc.Message, lc.Run, error) {
	runID := "run-1"
	return lc.Message{ID: "message-1", Role: "user", Content: in.Content, RunID: &runID, ClientRequestID: &in.ClientRequestID, ContentMeta: json.RawMessage(`{"skills":[{"id":"skill","name":"能力"}]}`)}, lc.Run{ID: runID, UserMessageID: "message-1", Status: lc.RunQueued}, nil
}
func TestSendResponseIncludesRenderableMessage(t *testing.T) {
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"content":"hello","client_request_id":"00000000-0000-0000-0000-000000000031"}`))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
	rec := httptest.NewRecorder()
	NewExecutionHandler(&receiptMessageFake{}).PostMessage(rec, req)
	var body struct {
		Data struct {
			Message lc.Message
			Run     lc.Run
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 201 || body.Data.Message.ClientRequestID == nil || body.Data.Message.RunID == nil || !strings.Contains(string(body.Data.Message.ContentMeta), "能力") || body.Data.Run.UserMessageID != "message-1" {
		t.Fatalf("receipt cannot render without history: %s", rec.Body.String())
	}
}

type lookupReceiptFake struct {
	executionServiceFake
	row    *lc.Conversation
	called bool
}

func (f *lookupReceiptFake) FindSendReceipt(_ context.Context, user, key string) (*lc.Conversation, error) {
	f.called = true
	f.gotUser = user
	return f.row, f.err
}
func TestSendReceiptLookupContract(t *testing.T) {
	for _, tc := range []struct {
		name, user, key string
		row             *lc.Conversation
		err             error
		status          int
	}{
		{name: "accepted", user: "owner", key: "00000000-0000-0000-0000-000000000031", row: &lc.Conversation{ID: "c", SendReceipt: &lc.SendReceipt{Message: lc.Message{ID: "m"}, Run: lc.Run{ID: "r"}}}, status: 200},
		{name: "unknown", user: "owner", key: "00000000-0000-0000-0000-000000000031", status: 200},
		{name: "unauthenticated", key: "00000000-0000-0000-0000-000000000031", status: 401},
		{name: "invalid", user: "owner", key: "bad", status: 400},
		{name: "database error", user: "owner", key: "00000000-0000-0000-0000-000000000031", err: errors.New("db"), status: 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &lookupReceiptFake{row: tc.row, executionServiceFake: executionServiceFake{err: tc.err}}
			req := httptest.NewRequest("GET", "/", nil)
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, tc.user))
			req = pathvar.WithVars(req, map[string]string{"client_request_id": tc.key})
			rec := httptest.NewRecorder()
			NewExecutionHandler(fake).SendReceipt(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			if tc.status == 200 && fake.gotUser != tc.user {
				t.Fatal("owner not scoped")
			}
			if tc.status == 401 || tc.status == 400 {
				if fake.called {
					t.Fatal("invalid lookup reached repository")
				}
			}
			if tc.name == "unknown" && !strings.Contains(rec.Body.String(), `"conversation":null`) {
				t.Fatal(rec.Body.String())
			}
			if tc.name == "accepted" && !strings.Contains(rec.Body.String(), `"send_receipt"`) {
				t.Fatal(rec.Body.String())
			}
		})
	}
}
