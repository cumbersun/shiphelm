package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"net/http/httptest"
	"testing"
)

func TestCosignalTwoFieldConfig(t *testing.T) {
	t.Setenv("COSIGNAL_APP_NAME", "Ignored")
	t.Setenv("COSIGNAL_APP_PROTOCOL", "ignored")
	for _, key := range []string{"COSIGNAL_ENV", "COSIGNAL_APP_ID", "COSIGNAL_API_URL", "CODRIVE_ISSUER"} {
		t.Setenv(key, "")
	}
	t.Setenv("COSIGNAL_CONFIG_FILE", "/nonexistent/obsolete.env")
	for _, identity := range []struct{ name, scheme string }{{"CosignalDev", "cosignal-dev"}, {"CosignalTest", "cosignal-test"}, {"CosignalPre", "cosignal-pre"}, {"Cosignal", "cosignal"}, {"Custom Research", "custom-research"}} {
		cfg := config.CosignalConf{AppName: identity.name, AppProtocol: identity.scheme}
		config, err := readCosignalAppConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if config.LaunchURL("a+b&c") != identity.scheme+"://workflow/open?ticket=a%2Bb%26c" {
			t.Fatal("invalid launch URL")
		}
		rec := httptest.NewRecorder()
		CosignalAppConfigHandler(cfg)(rec, httptest.NewRequest("GET", "/", nil))
		var body struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if rec.Code != 200 || len(body.Data) != 2 || body.Data["name"] != identity.name || body.Data["scheme"] != identity.scheme {
			t.Fatalf("unexpected contract: %s", rec.Body.String())
		}
	}
}

func TestCosignalInvalidLaunchConfig(t *testing.T) {
	for _, values := range []struct{ name, scheme string }{{"", "cosignal"}, {"Cosignal", ""}, {"Cosignal", "https"}, {"Cosignal", "file"}, {"Cosignal", "javascript"}, {"Cosignal", "cosignal://"}, {"../bad", "cosignal"}} {
		cfg := config.CosignalConf{AppName: values.name, AppProtocol: values.scheme}
		rec := httptest.NewRecorder()
		CosignalAppConfigHandler(cfg)(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code != 503 {
			t.Fatalf("invalid config accepted: %+v", values)
		}
	}
}
