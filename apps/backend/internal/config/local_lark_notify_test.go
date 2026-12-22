package config

import (
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestLocalLarkNotifyConfigWithoutCollaborationChatIDs(t *testing.T) {
	t.Setenv("LARK_COLLABORATION_CUSTOMER_SERVICE_CHAT_ID", "")
	t.Setenv("LARK_COLLABORATION_TS_GROUP_CHAT_ID", "")
	var cfg struct{ LarkNotify LarkNotifyConf }
	if err := conf.Load("../../etc/aicp-local.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	if err := cfg.LarkNotify.ValidateCollaborationRules(); err != nil {
		t.Fatal(err)
	}
}

func TestLocalActivityCollabRequiresOptIn(t *testing.T) {
	var cfg struct{ LarkChat LarkChatConf }
	if err := conf.Load("../../etc/aicp-local.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	if cfg.LarkChat.CommentSyncEnabled {
		t.Fatal("local template must not consume shared activity queues by default")
	}
}
