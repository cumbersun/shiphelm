package logic

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// newLarkChatInfoLogic 起一个假飞书：token 端点固定放行，其余路径交给 chatHandler。
// ChatInfo 不碰库，DefaultDB 只是为了过 ensureReady 的非空检查。
func newLarkChatInfoLogic(t *testing.T, chatHandler http.HandlerFunc) *LarkChatLogic {
	t.Helper()
	sqlDB, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal") {
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","tenant_access_token":"t-test","expire":7200}`))
			return
		}
		chatHandler(w, r)
	}))
	t.Cleanup(srv.Close)

	svcCtx := &svc.ServiceContext{
		DefaultDB: gormDB,
		LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{
			Enabled: true, BaseURL: srv.URL, AppID: "cli_app", AppSecret: "secret",
		}),
	}
	svcCtx.Config.LarkChat.Enabled = true
	return &LarkChatLogic{ctx: context.Background(), svcCtx: svcCtx}
}

func TestLarkChatInfo_ReturnsNameAndAvatar(t *testing.T) {
	var gotPath string
	l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"code":0,"msg":"success","data":{"chat_id":"oc_abc","name":"客服产研对接","avatar":"https://cdn.example/a.png"}}`))
	})

	got, err := l.ChatInfo(" oc_abc ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/open-apis/im/v1/chats/oc_abc" {
		t.Fatalf("path = %q", gotPath)
	}
	if got.ChatID != "oc_abc" || got.Name != "客服产研对接" || got.Avatar != "https://cdn.example/a.png" {
		t.Fatalf("resp = %+v", got)
	}
}

func TestLarkChatInfo_EmptyAvatarStaysEmpty(t *testing.T) {
	l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"success","data":{"chat_id":"oc_abc","name":"无头像群"}}`))
	})

	got, err := l.ChatInfo("oc_abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Avatar != "" {
		t.Fatalf("avatar should be empty, got %q", got.Avatar)
	}
}

func TestLarkChatInfo_LarkErrorPropagates(t *testing.T) {
	// 机器人被踢出群 / 群解散时飞书返回非 0 code，这里要把错误抛出去，静默由前端负责
	l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":230002,"msg":"bot not in chat"}`))
	})

	if _, err := l.ChatInfo("oc_abc"); err == nil {
		t.Fatal("expected error from lark, got nil")
	}
}

func TestLarkChatInfo_RequiresChatID(t *testing.T) {
	l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Fatal("lark should not be called without chat id")
	})

	if _, err := l.ChatInfo("  "); err == nil {
		t.Fatal("expected error for empty chat id")
	}
}

func TestLarkChatInfo_DisabledReturnsErrLarkChatDisabled(t *testing.T) {
	l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Fatal("lark should not be called when disabled")
	})
	l.svcCtx.Config.LarkChat.Enabled = false

	_, err := l.ChatInfo("oc_abc")
	if !errors.Is(err, ErrLarkChatDisabled) {
		t.Fatalf("expected ErrLarkChatDisabled, got %v", err)
	}
}
