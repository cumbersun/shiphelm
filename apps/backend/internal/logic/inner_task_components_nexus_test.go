package logic

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type taskNexusUsers struct{ model.UsersModel }

func (taskNexusUsers) FindOne(context.Context, string) (*model.Users, error) {
	return &model.Users{UserKey: "fixture"}, nil
}

func TestTaskNexusConfigExchange(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privateKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	validBody := `{"mcpServers":{"nexus":{"url":"https://fixture.example/mcp","auth":{"token":"fixture"}}}}`
	for _, tc := range []struct {
		name   string
		status int
		body   string
		valid  bool
	}{
		{"ok", 200, validBody, true},
		{"created", 201, validBody, true},
		{"created_wrapped", 201, `{"data":` + validBody + `}`, true},
		{"unauthorized", 401, validBody, false},
		{"unavailable", 503, validBody, false},
		{"malformed", 200, `{`, false},
		{"missing_entry", 200, `{"mcpServers":{}}`, false},
		{"empty_entry", 200, `{"mcpServers":{"nexus":{}}}`, false},
		{"blank_url", 200, `{"mcpServers":{"nexus":{"url":"  "}}}`, false},
		{"invalid_url", 200, `{"mcpServers":{"nexus":{"url":"not-a-url"}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/developer/api-credentials/mcp-config/signed-token" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			ctx := &svc.ServiceContext{
				Config: config.Config{Nexus: config.NexusConf{BaseURL: server.URL, CLILogin: config.NexusCLILoginConf{
					KID: "fixture", Audience: "fixture", PrivateKey: privateKey,
				}}},
				NexusClient: &nexus.Client{},
				ModelStores: svc.ModelStores{UsersModel: taskNexusUsers{}},
			}
			l := NewInnerTaskComponentsLogic(context.Background(), ctx)
			got := l.resolveNexusMCPConfig("fixture", "cursor")
			if !tc.valid {
				if got != nil {
					t.Fatal("invalid response must not produce an installable configuration")
				}
				return
			}
			if got["url"] != "https://fixture.example/mcp" || got["headers"].(map[string]any)["Authorization"] != "Bearer fixture" {
				t.Fatal("valid Nexus endpoint and credentials were not preserved")
			}
		})
	}
}

func TestTaskComponentsRejectsUnresolvedNexus(t *testing.T) {
	for _, userID := range []string{"fixture", ""} {
		t.Run(fmt.Sprintf("user_present_%t", userID != ""), func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			mock.MatchExpectationsInOrder(false)
			mock.ExpectQuery(`select name, config::text as config, needs_resolver, sort_order`).
				WillReturnRows(sqlmock.NewRows([]string{"name", "config", "needs_resolver", "sort_order"}).AddRow("nexus", "{}", true, 1))
			mock.ExpectQuery(`select name, config::text as config, needs_resolver from component_configs`).WithArgs("plugin").
				WillReturnRows(sqlmock.NewRows([]string{"name", "config", "needs_resolver"}))
			mock.ExpectQuery(`select template_content, version::text as version`).WithArgs("cursor").
				WillReturnRows(sqlmock.NewRows([]string{"template_content", "version"}))
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			ctx := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{
				RequirementTasksModel: &agentArtifactRequirementTasksModel{task: &model.RequirementTasks{Extra: `{}`}},
			}}
			got, err := NewInnerTaskComponentsLogic(context.Background(), ctx).GetTaskComponents("fixture-task", "cursor", "0.4.11", userID)
			if err == nil || got != nil || !strings.Contains(err.Error(), "nexus") {
				t.Fatalf("expected explicit Nexus failure and no components, got data=%v err=%v", got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
