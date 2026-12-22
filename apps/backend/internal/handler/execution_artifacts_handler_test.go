package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type artifactServiceFake struct {
	id                                          string
	user, task, conversation, status, directory string
	offset, limit                               int
	evidence                                    []localconversation.ArtifactEvidence
	err                                         error
}

func (f *artifactServiceFake) Remove(_ context.Context, user, task, id string) error {
	f.user, f.task, f.id = user, task, id
	return f.err
}

func TestExecutionArtifactRemovalHTTPContract(t *testing.T) {
	task := "00000000-0000-0000-0000-000000000001"
	id := "00000000-0000-0000-0000-000000000002"
	for _, tc := range []struct {
		user, id string
		err      error
		status   int
	}{
		{"", id, nil, 401}, {"owner", "invalid", nil, 400},
		{"owner", id, nil, 200}, {"owner", id, localconversation.ErrArtifactNotFound, 404},
		{"owner", id, errors.New("private detail"), 500},
	} {
		fake := &artifactServiceFake{err: tc.err}
		r := httptest.NewRequest("DELETE", "/", nil)
		r = pathvar.WithVars(r, map[string]string{"work_item_id": task, "artifact_id": tc.id})
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, tc.user))
		w := httptest.NewRecorder()
		ExecutionArtifactsHandler(fake, "remove")(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private detail") {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if tc.status == 200 && (fake.user != tc.user || fake.task != task || fake.id != id) {
			t.Fatal("removal scope lost")
		}
		if tc.status < 500 && tc.status != 404 && tc.status != 200 && fake.id != "" {
			t.Fatal("invalid request reached removal")
		}
	}
}

func (f *artifactServiceFake) Sync(_ context.Context, u, w string, e []localconversation.ArtifactEvidence) error {
	f.user = u
	f.task = w
	f.evidence = e
	return f.err
}
func (f *artifactServiceFake) List(_ context.Context, u, w, c, s, d string, o, l int) ([]localconversation.ArtifactAssociation, error) {
	f.user = u
	f.task = w
	f.conversation = c
	f.status = s
	f.directory = d
	f.offset = o
	f.limit = l
	return []localconversation.ArtifactAssociation{}, f.err
}
func (f *artifactServiceFake) Runs(_ context.Context, u, w string, o, l int) ([]localconversation.Run, error) {
	f.user = u
	f.task = w
	f.offset = o
	f.limit = l
	return []localconversation.Run{}, f.err
}

func TestExecutionArtifactHTTPContract(t *testing.T) {
	task := "00000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		name, action, user, body, query string
		err                             error
		status                          int
	}{
		{name: "authentication", action: "list", status: 401},
		{name: "list", action: "list", user: "owner", query: "?conversation_id=c&status=published&directory=%2Fdocs&page=2&page_size=20", status: 200},
		{name: "sync", action: "sync", user: "owner", body: `{"items":[{"run_id":"r","source":"reply_link","raw_path":"/docs/a.md"}]}`, status: 200},
		{name: "malformed", action: "sync", user: "owner", body: `{`, status: 400},
		{name: "evidence", action: "sync", user: "owner", body: `{"items":[]}`, err: localconversation.ErrArtifactEvidence, status: 400},
		{name: "foreign", action: "sync", user: "owner", body: `{"items":[]}`, err: localconversation.ErrArtifactNotFound, status: 404},
		{name: "db failure", action: "list", user: "owner", err: errors.New("private database details"), status: 500},
		{name: "runs", action: "runs", user: "owner", status: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &artifactServiceFake{err: tc.err}
			r := httptest.NewRequest("POST", "/"+tc.query, strings.NewReader(tc.body))
			r = pathvar.WithVars(r, map[string]string{"work_item_id": task})
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, tc.user))
			w := httptest.NewRecorder()
			ExecutionArtifactsHandler(fake, tc.action)(w, r)
			if w.Code != tc.status {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "private database details") {
				t.Fatal("internal error leaked")
			}
			if tc.status == 200 && (fake.user != "owner" || fake.task != task) {
				t.Fatal("owner/task not delegated")
			}
			if tc.name == "list" && (fake.offset != 20 || fake.limit != 20 || fake.conversation != "c" || fake.status != "published" || fake.directory != "/docs") {
				t.Fatalf("filters: %+v", fake)
			}
			if tc.name == "sync" && (len(fake.evidence) != 1 || fake.evidence[0].RawPath != "/docs/a.md") {
				t.Fatal("evidence lost")
			}
		})
	}
}
