package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http/httptest"
	"strings"
	"testing"
)

type historyServiceFake struct {
	executionServiceFake
	before, after string
	known         []localconversation.RunRevision
}

func (f *historyServiceFake) History(_ context.Context, u, c, b string, n int) (localconversation.HistoryPage, error) {
	f.gotUser = u
	f.before = b
	return localconversation.HistoryPage{Messages: []localconversation.Message{}, Runs: []localconversation.Run{}, OlderCursor: "cursor", HasMore: true}, f.err
}
func (f *historyServiceFake) SyncHistory(_ context.Context, u, c, a string, k []localconversation.RunRevision) (localconversation.HistoryPage, error) {
	f.gotUser = u
	f.after = a
	f.known = k
	return localconversation.HistoryPage{Messages: []localconversation.Message{}, Runs: []localconversation.Run{}, LatestCursor: a}, f.err
}
func TestHistoryHTTPContract(t *testing.T) {
	f := &historyServiceFake{}
	h := NewExecutionHandler(f)
	for _, method := range []string{"GET", "POST"} {
		req := httptest.NewRequest(method, "/history?before=older&limit=30", strings.NewReader(`{"after":"newer","known":[{"id":"r","version":2,"seq":9}]}`))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "owner"))
		req = pathvar.WithVars(req, map[string]string{"conversation_id": "c"})
		response := httptest.NewRecorder()
		h.History(response, req)
		if response.Code != 200 || f.gotUser != "owner" || !strings.Contains(response.Body.String(), `"messages":[]`) {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	if f.before != "older" || f.after != "newer" || len(f.known) != 1 || f.known[0].Seq != 9 {
		t.Fatalf("incorrect mapping: %+v", f)
	}
	req := httptest.NewRequest("GET", "/history", nil)
	w := httptest.NewRecorder()
	h.History(w, req)
	if w.Code != 401 {
		t.Fatal("unauthenticated history accepted")
	}
}
