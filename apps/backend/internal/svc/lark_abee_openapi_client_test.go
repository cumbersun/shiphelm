package svc

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestNewLarkAbeeOpenAPIClientUsesAbeeCredentials(t *testing.T) {
	if client := newLarkAbeeOpenAPIClient(config.LarkAbeeConf{}); client != nil {
		t.Fatal("disabled Abee app should not create an Open API client")
	}

	client := newLarkAbeeOpenAPIClient(config.LarkAbeeConf{
		Enabled: true, OpenBaseURL: "https://open.larksuite.com", AppID: "abee-app", AppSecret: "local-test-secret",
	})
	if client == nil || !client.Ready() {
		t.Fatal("enabled and configured Abee app should create a ready Open API client")
	}

	incomplete := newLarkAbeeOpenAPIClient(config.LarkAbeeConf{Enabled: true, OpenBaseURL: "https://open.larksuite.com"})
	if incomplete == nil || incomplete.Ready() {
		t.Fatal("incomplete Abee app config must not create a ready client")
	}
}
