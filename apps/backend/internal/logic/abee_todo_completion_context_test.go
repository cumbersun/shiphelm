package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestDoneReactionContextUsesCurrentExactConfiguredScope(t *testing.T) {
	now := time.Now()
	good := config.Config{}
	good.Mode = "test"
	good.LarkAbee = config.LarkAbeeConf{AppID: "app", TodoDoneEnabled: true, TodoDoneChatIDs: []string{"oc_allowed"}, TodoDoneActivationTime: now.Add(-time.Minute).Format(time.RFC3339), TodoDoneWindowEnd: now.Add(time.Hour).Format(time.RFC3339), TodoDoneDebugRunID: "fixture", MessageReactionsEnabled: true, MessageReactionsChatIDs: []string{"oc_allowed"}, TodoContractDigest: "digest"}
	for _, mode := range []string{"current live config", "changed app", "unlisted group", "before activation", "expired", "disabled", "reaction disabled", "invalid scope", "missing source"} {
		t.Run(mode, func(t *testing.T) {
			c := good
			switch mode {
			case "changed app":
				c.LarkAbee.AppID = "another-app"
			case "before activation":
				c.LarkAbee.TodoDoneActivationTime = now.Add(time.Minute).Format(time.RFC3339)
			case "expired":
				c.LarkAbee.TodoDoneWindowEnd = now.Add(-time.Second).Format(time.RFC3339)
			case "disabled":
				c.LarkAbee.TodoDoneEnabled = false
			case "reaction disabled":
				c.LarkAbee.MessageReactionsEnabled = false
			case "invalid scope":
				c.LarkAbee.TodoDoneWindowEnd = ""
			}
			service := &svc.ServiceContext{DefaultDB: &gorm.DB{}}
			service.SetLiveConfig(&c)
			read := newAbeeTodoDoneConfiguredContext(service, "app")
			if read == nil {
				t.Fatal("context reader missing")
			}
			chat := "oc_allowed"
			if mode == "unlisted group" {
				chat = "oc_other"
			}
			ctx := larkabee.WithTurnContext(context.Background(), larkabee.NewTurnContext("om_current", chat))
			if mode == "missing source" {
				ctx = context.Background()
			}
			if read(ctx) != (mode == "current live config" || mode == "unlisted group") {
				t.Fatal("completion entry expanded beyond current valid scope")
			}
			c.LarkAbee.TodoDoneEnabled = false
			service.SetLiveConfig(&c)
			if read(ctx) {
				t.Fatal("hot-disabled scope remained configured")
			}
		})
	}
}
