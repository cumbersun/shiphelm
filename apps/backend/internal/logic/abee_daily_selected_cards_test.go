package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/gorm"
)

type selectedDailySourcesFake struct {
	dailyObjectSourcesFake
	membershipErr error
}

func (f selectedDailySourcesFake) ListChatMemberOpenIDs(ctx context.Context, chat string) ([]string, error) {
	if f.membershipErr != nil {
		return nil, f.membershipErr
	}
	return f.dailyObjectSourcesFake.ListChatMemberOpenIDs(ctx, chat)
}

type selectedDailyCardsFake struct {
	rows           []repo.AbeeDailyPublishedCard
	calls          int
	env, app, chat string
}

func (f *selectedDailyCardsFake) SelectedPublishedCards(_ context.Context, env, app, chat string, ids []string) ([]repo.AbeeDailyPublishedCard, error) {
	f.calls++
	f.env, f.app, f.chat = env, app, chat
	return f.rows, nil
}

func TestSelectedDailyReplayFreshActorAndMembershipBeforeExactRead(t *testing.T) {
	now := time.Now()
	for _, mode := range []string{"valid", "deleted", "wrong question", "wrong chat", "app sender", "expired", "future", "identity changed", "identity error", "left", "membership error", "partial cards", "wrong card", "duplicate cards"} {
		t.Run(mode, func(t *testing.T) {
			m := dailyRefMessage("om_question", "ou_author", `{"text":"回放两张"}`)
			m.ChatID = "oc_current"
			m.CreateTime = fmt.Sprint(now.Add(-time.Minute).UnixMilli())
			source := selectedDailySourcesFake{dailyObjectSourcesFake: dailyObjectSourcesFake{message: m, members: []string{"ou_author"}}}
			resolver := dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
				if mode == "identity error" {
					return larkabee.UserIdentity{}, errors.New("unavailable")
				}
				uid := "current-user"
				if mode == "identity changed" {
					uid = "another-user"
				}
				return larkabee.UserIdentity{UserID: uid}, nil
			})
			store := &selectedDailyCardsFake{rows: []repo.AbeeDailyPublishedCard{{MessageID: "om_a", Content: `{"header":{"title":{"content":"第一张"}}}`}, {MessageID: "om_b", Content: `{"header":{"title":{"content":"第二张"}}}`}}}
			switch mode {
			case "deleted":
				source.message.Deleted = true
			case "wrong question":
				source.message.MessageID = "om_other"
			case "wrong chat":
				source.message.ChatID = "oc_foreign"
			case "app sender":
				source.message.Sender.SenderType = "app"
			case "expired":
				source.message.CreateTime = fmt.Sprint(now.Add(-31 * time.Minute).UnixMilli())
			case "future":
				source.message.CreateTime = fmt.Sprint(now.Add(3 * time.Minute).UnixMilli())
			case "left":
				source.members = nil
			case "membership error":
				source.membershipErr = errors.New("member read failed")
			case "partial cards":
				store.rows = store.rows[:1]
			case "wrong card":
				store.rows[0].MessageID = "om_foreign"
			case "duplicate cards":
				store.rows[1].MessageID = "om_a"
			}
			got, err := readSelectedDailyCardsForMessage(context.Background(), "current-user", "om_question", "oc_current", "test", "app", []string{"om_a", "om_b"}, now, source, resolver, store)
			if mode == "valid" {
				if err != nil || len(got) != 2 || store.calls != 1 || store.env != "test" || store.app != "app" || store.chat != "oc_current" {
					t.Fatal("fresh authorized replay failed", err)
				}
				return
			}
			if err == nil || got != nil {
				t.Fatal("invalid scope or incomplete frozen cards exposed")
			}
			if mode != "partial cards" && mode != "wrong card" && mode != "duplicate cards" && store.calls != 0 {
				t.Fatal("denied actor reached publication reader")
			}
		})
	}
}

func TestSelectedDailyReplayFactoryUsesCurrentConfig(t *testing.T) {
	service := &svc.ServiceContext{DefaultDB: &gorm.DB{}, LarkAbeeOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{})}
	service.UsersModel = model.NewUsersModel(sqlx.NewSqlConnFromDB(&sql.DB{}))
	live := config.Config{}
	live.LarkAbee.AppID = "app-current"
	live.LarkAbee.AppSecret = "simulated-current-secret"
	live.LarkAbee.OpenBaseURL = "https://example.test"
	service.SetLiveConfig(&live)
	if newAbeeDailySelectedCardReplay(service) == nil {
		t.Fatal("factory used stale startup config instead of current snapshot")
	}
}
