package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

type inspectionPostgresUsers struct {
	model.UsersModel
	db *gorm.DB
}

func (p inspectionPostgresUsers) FindOne(ctx context.Context, id string) (*model.Users, error) {
	var user model.Users
	err := p.db.WithContext(ctx).Table("users").Where("id = ?", id).Take(&user).Error
	if err == gorm.ErrRecordNotFound {
		return nil, model.ErrNotFound
	}
	return &user, err
}

func TestInspectionCredentialHTTPFlowWithMongoRedisPostgres(t *testing.T) {
	if os.Getenv("INSPECTION_TEST_MONGO_URI") == "" || os.Getenv("INSPECTION_TEST_REDIS_ADDR") == "" {
		t.Skip("dedicated MongoDB and Redis required")
	}
	db := inspectionPostgres(t)
	s := &svc.ServiceContext{DefaultDB: db, InspectionCredentials: inspectionTestCredentials(t), Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: inspectionAdminTestToken}, InspectionAuth: inspectionauth.Config{Enabled: true}}}
	s.UsersModel = inspectionPostgresUsers{db: db}
	server, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	RegisterInnerRoutes(server, s)
	create := findRoute(server.Routes(), "PUT", "/internal/v1/inspection/users/:key")
	list := findRoute(server.Routes(), "GET", "/internal/v1/inspection/credentials")
	update := findRoute(server.Routes(), "PATCH", "/internal/v1/inspection/credentials/:id")
	if create == nil || list == nil || update == nil {
		t.Fatal("missing routes")
	}
	response := callInspectionUser(create.Handler, "http-flow", `{"displayName":"HTTP Flow User"}`)
	var body struct {
		Data types.InspectionUserResult `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != 201 || body.Data.CredentialID == "" || !body.Data.Enabled {
		t.Fatalf("create status=%d", response.Code)
	}
	original := body.Data
	repeated := callInspectionUser(create.Handler, "http-flow", `{"displayName":"HTTP Flow User"}`)
	if err := json.Unmarshal(repeated.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if repeated.Code != 200 || body.Data.Created || body.Data.CredentialID != original.CredentialID || body.Data.UserID != original.UserID || body.Data.Token == original.Token {
		t.Fatal("same-key PUT must rotate the existing credential, preserving both IDs")
	}
	authToken := func(token string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/user/me", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		middleware.NewAuthMiddleware(s)(func(w http.ResponseWriter, r *http.Request) {
			if r.Context().Value(ctxkey.UserIDKey) != body.Data.UserID {
				t.Error("wrong bound user")
			}
			w.WriteHeader(204)
		})(w, r)
		if w.Code != want {
			t.Fatalf("auth status=%d want=%d", w.Code, want)
		}
	}
	auth := func(want int) { authToken(body.Data.Token, want) }
	authToken(original.Token, 401)
	auth(204)
	for _, enabled := range []bool{false, true} {
		payload := `{"enabled":false}`
		if enabled {
			payload = `{"enabled":true}`
		}
		r := httptest.NewRequest("PATCH", "/internal/v1/inspection/credentials/"+body.Data.CredentialID, strings.NewReader(payload))
		r.Header.Set("X-Internal-Admin-Token", inspectionAdminTestToken)
		r = pathvar.WithVars(r, map[string]string{"id": body.Data.CredentialID})
		w := httptest.NewRecorder()
		update.Handler(w, r)
		if w.Code != 200 {
			t.Fatalf("update status=%d", w.Code)
		}
		if !enabled {
			before := body.Data.Token
			rotated := callInspectionUser(create.Handler, "http-flow", `{"displayName":"HTTP Flow User"}`)
			if err := json.Unmarshal(rotated.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if rotated.Code != 200 || body.Data.CredentialID != original.CredentialID || body.Data.Enabled || body.Data.Token == before {
				t.Fatal("rotation must preserve disabled state and credential identity")
			}
			authToken(before, 401)
		}
		for _, filter := range []string{"true", "false", ""} {
			url := "/internal/v1/inspection/credentials"
			if filter != "" {
				url += "?enabled=" + filter
			}
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", url, nil)
			req.Header.Set("X-Internal-Admin-Token", inspectionAdminTestToken)
			list.Handler(w, req)
			var result struct {
				Data types.InspectionCredentialList `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			want := 0
			if filter == "" || (filter == "true") == enabled {
				want = 1
			}
			if w.Code != 200 || result.Data.Total != want || len(result.Data.Items) != want {
				t.Fatalf("list %s status=%d count=%d", filter, w.Code, result.Data.Total)
			}
			var payload struct {
				Data struct {
					Items []map[string]any `json:"items"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if want == 1 && payload.Data.Items[0]["token"] != "" {
				t.Fatal("list must not return plaintext tokens")
			}
			if strings.Contains(w.Body.String(), body.Data.TokenHash) {
				t.Fatal("list unexpectedly exposed token hash")
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("plaintext list must not be HTTP cached")
			}
		}
		want := 401
		if enabled {
			want = 204
		}
		auth(want)
	}
	const concurrent = 6
	responses := make(chan *httptest.ResponseRecorder, concurrent)
	var wg sync.WaitGroup
	for i := 0; i < concurrent; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			responses <- callInspectionUser(create.Handler, "http-flow", `{"displayName":"HTTP Flow User"}`)
		}()
	}
	wg.Wait()
	close(responses)
	tokens := []string{}
	for response := range responses {
		var result struct {
			Data types.InspectionUserResult `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if response.Code != 200 || result.Data.CredentialID != original.CredentialID || result.Data.UserID != original.UserID {
			t.Fatal("concurrent PUT created a second credential")
		}
		tokens = append(tokens, result.Data.Token)
	}
	latest, err := s.InspectionCredentials.List(context.Background(), nil)
	if err != nil || len(latest) != 1 {
		t.Fatal("same-key PUT must leave one credential in list")
	}
	accepted := 0
	for _, token := range tokens {
		want := 401
		if token == latest[0].Token {
			want = 204
			accepted++
		}
		authToken(token, want)
	}
	if accepted != 1 {
		t.Fatal("only the final concurrent rotation may remain valid")
	}

}
