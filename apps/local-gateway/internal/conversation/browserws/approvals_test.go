package browserws

import (
	"errors"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"net/http/httptest"
	"strings"
	"testing"
)

type approvalFake struct{ resolved bool }

func (a *approvalFake) PendingApprovals(run string) []provider.ApprovalRequest {
	return []provider.ApprovalRequest{{ID: "nonce", RunID: run}}
}
func (a *approvalFake) DecideApproval(run, id string, allow bool) error {
	if run != "run" || id != "nonce" || a.resolved {
		return errors.New("expired")
	}
	a.resolved = true
	return nil
}
func TestApprovalHTTPBoundary(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, t.TempDir())
	h.Approvals = &approvalFake{}
	for _, tc := range []struct {
		origin, body string
		status       int
	}{
		{"https://evil.example", `{"run_id":"run","id":"nonce","allow":true}`, 403},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce"}`, 400},
		{"http://localhost:5173", `{"run_id":"foreign","id":"nonce","allow":true}`, 409},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce","allow":false}`, 200},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce","allow":true}`, 409},
	} {
		r := httptest.NewRequest("POST", "http://localhost/api/execution/v1/approvals", strings.NewReader(tc.body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("got %d want %d", w.Code, tc.status)
		}
	}
}

type interactionFake struct {
	approvalFake
	response provider.InteractionResponse
}

func (a *interactionFake) DecideInteraction(run, id string, response provider.InteractionResponse) error {
	if run != "run" || id != "nonce" || a.resolved {
		return errors.New("expired")
	}
	a.response = response
	a.resolved = true
	return nil
}
func TestCursorInteractionHTTPContract(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, t.TempDir())
	fake := &interactionFake{}
	h.Approvals = fake
	for _, tc := range []struct {
		origin, body string
		status       int
	}{
		{"https://evil.example", `{"run_id":"run","id":"nonce","response":{"outcome":"accepted"}}`, 403},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce","allow":true,"response":{"outcome":"accepted"}}`, 400},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce","response":{"outcome":"accepted","unknown":true}}`, 400},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce","response":{"outcome":"accepted"}} {}`, 400},
		{"http://localhost:5173", `{"run_id":"foreign","id":"nonce","response":{"outcome":"accepted"}}`, 409},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce","response":{"outcome":"answered","answers":[{"questionId":"q","selectedOptionIds":["a","b"]}]}}`, 200},
		{"http://localhost:5173", `{"run_id":"run","id":"nonce","response":{"outcome":"accepted"}}`, 409},
	} {
		r := httptest.NewRequest("POST", "http://localhost/api/execution/v1/approvals", strings.NewReader(tc.body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: got %d want %d", tc.body, w.Code, tc.status)
		}
	}
	if fake.response.Outcome != "answered" || len(fake.response.Answers[0].SelectedOptionIDs) != 2 {
		t.Fatal("answer lost")
	}
}
