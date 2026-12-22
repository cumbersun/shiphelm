package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type titleStoreFake struct {
	executionServiceFake
	saved bool
}

func (s *titleStoreFake) SetGeneratedTitle(_ context.Context, user, id string, version int64, title string) error {
	s.saved = user == "owner" && id == "conversation-1" && version == 1 && title == "新增 Git 信息栏"
	return nil
}
func TestExecutionTitleSaveRequiresOwnerAndValidSuggestion(t *testing.T) {
	for _, tc := range []struct {
		user, body string
		code       int
		saved      bool
	}{
		{"owner", `{"title":"新增 Git 信息栏","state_version":1}`, 200, true},
		{"", `{"title":"新增 Git 信息栏","state_version":1}`, 401, false},
		{"owner", `{"title":"新会话","state_version":1}`, 400, false},
		{"owner", `{"title":"新增 Git 信息栏","state_version":2}`, 400, false},
		{"owner", `{"title":"第一行\n第二行","state_version":1}`, 400, false},
	} {
		s := &titleStoreFake{}
		h := NewExecutionHandler(s)
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, tc.user))
		r = pathvar.WithVars(r, map[string]string{"conversation_id": "conversation-1"})
		w := httptest.NewRecorder()
		h.SaveGeneratedTitle(w, r)
		if w.Code != tc.code || s.saved != tc.saved {
			t.Fatalf("%+v: %d saved=%v", tc, w.Code, s.saved)
		}
	}
}
