package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func loadShipHelmOSSProfileForTest(t *testing.T) Config {
	t.Helper()
	t.Setenv("POSTGRES_HOST", "127.0.0.1")
	t.Setenv("POSTGRES_DB", "shiphelm")
	t.Setenv("POSTGRES_USER", "postgres")
	t.Setenv("POSTGRES_PASSWORD", "postgres")
	t.Setenv("REDIS_HOST", "127.0.0.1:6379")
	t.Setenv("REDIS_USER", "")
	t.Setenv("REDIS_PASS", "")
	t.Setenv("REDIS_KEY", "shiphelm")
	t.Setenv("SHIPHELM_JWT_SECRET", "oss-test-jwt-secret-min-16b")

	var cfg Config
	if err := conf.Load("../../etc/shiphelm-oss.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatalf("load shiphelm-oss.yaml: %v", err)
	}
	return cfg
}

func TestShipHelmOSSProfileLoadsWithAllBGroupDisabledAndValidatorsPassing(t *testing.T) {
	t.Setenv("NACOS_ENABLED", "")
	cfg := loadShipHelmOSSProfileForTest(t)

	if !cfg.IsOSSProfile() {
		t.Fatalf("expected Profile=%q, got %q", ProfileOSS, cfg.Profile)
	}
	if cfg.Mode != "pro" {
		t.Fatalf("expected Mode=pro for public OSS profile, got %q", cfg.Mode)
	}
	if cfg.Inner.Host != "127.0.0.1" || cfg.Inner.Port != 9580 {
		t.Fatalf("expected Inner server bound to 127.0.0.1:9580, got %s:%d", cfg.Inner.Host, cfg.Inner.Port)
	}
	if !cfg.Telemetry.Disabled || strings.TrimSpace(cfg.Telemetry.Endpoint) != "" {
		t.Fatalf("expected Telemetry disabled with empty endpoint, got disabled=%v endpoint=%q", cfg.Telemetry.Disabled, cfg.Telemetry.Endpoint)
	}

	useNacos, err := NacosEnabled(false)
	if err != nil {
		t.Fatalf("NacosEnabled(false) error: %v", err)
	}
	if useNacos {
		t.Fatal("expected Nacos disabled by default for shiphelm-oss.yaml")
	}

	validators := []struct {
		name string
		err  error
	}{
		{"ValidateDatabases", ValidateDatabases(&cfg)},
		{"ValidateRedisAndAuth", cfg.ValidateRedisAndAuth()},
		{"ValidateAgentMCP", cfg.ValidateAgentMCP()},
		{"ValidateContextSync", cfg.ValidateContextSync()},
		{"ProductAcceptanceReview.Validate", cfg.ProductAcceptanceReview.Validate()},
		{"ValidateResourcePoolSync", cfg.ValidateResourcePoolSync()},
		{"ValidateTaskProgress", cfg.ValidateTaskProgress()},
		{"ValidateLarkNotify", cfg.ValidateLarkNotify()},
		{"RequirementInteractionPolicy.Validate", cfg.RequirementInteractionPolicy.Validate()},
		{"ValidateReleaseDashboard", cfg.ValidateReleaseDashboard()},
		{"ValidateNimbus", cfg.ValidateNimbus()},
	}
	for _, v := range validators {
		if v.err != nil {
			t.Fatalf("OSS profile failed startup validator %s: %v", v.name, v.err)
		}
	}

	// B-group and deeply-coupled enterprise integrations must all default to disabled.
	if cfg.TransflowIntegration.Enabled || cfg.TransflowIntegration.Sync.Enabled || strings.TrimSpace(cfg.TransflowIntegration.APIBaseURL) != "" {
		t.Fatalf("Transflow must be disabled in OSS profile: %+v", cfg.TransflowIntegration)
	}
	if cfg.NimbusIntegration.Enabled || cfg.NimbusIntegration.Kafka.Enabled || cfg.NimbusIntegration.InspectionTrigger.Enabled || strings.TrimSpace(cfg.NimbusIntegration.BaseURL) != "" {
		t.Fatalf("Nimbus must be disabled in OSS profile: %+v", cfg.NimbusIntegration)
	}
	if cfg.LarkPlugin.Enabled || cfg.LarkOpenAPI.Enabled || cfg.LarkDocumentOpenAPI.Enabled ||
		cfg.LarkAbee.Enabled || cfg.LarkAbee.TodoEnabled || cfg.LarkAbee.TodoDebugEnabled ||
		cfg.LarkAbee.TodoTaskDispatchEnabled || cfg.LarkAbee.TodoTaskCleanupEnabled ||
		cfg.LarkAbee.TodoDoneEnabled || cfg.LarkAbee.TodoTaskStatusSyncEnabled ||
		cfg.LarkAbee.MessageReactionsEnabled || cfg.LarkAbee.DailySummaryEnabled ||
		cfg.LarkAbee.DailySummaryDebugEnabled || cfg.LarkAbee.DailySummaryCollectEnabled ||
		cfg.LarkAbee.DailySummaryOrdinaryEnabled || cfg.LarkAbee.DailySummaryOrdinaryPrefillEnabled ||
		cfg.LarkAbee.DailySummaryUnknownReconcileEnabled || strings.TrimSpace(cfg.LarkAbee.DailySummaryCardRepairDate) != "" ||
		cfg.LarkNotify.Enabled || cfg.LarkChat.Enabled ||
		cfg.LarkCallback.Enabled || cfg.LarkDocUnfurl.Enabled || cfg.ResourcePoolSync.Enabled ||
		strings.TrimSpace(cfg.LarkUserDetail.BaseURL) != "" {
		t.Fatal("Lark/ABee integrations and background workers must all be disabled in OSS profile")
	}
	if cfg.NexusEnabled() || cfg.WebhookPublishEnabled() || cfg.EventConsumerEnabled() {
		t.Fatalf("Nexus/Webhook/EventConsumer must be disabled in OSS profile: nexus=%v webhook=%v eventConsumer=%v",
			cfg.NexusEnabled(), cfg.WebhookPublishEnabled(), cfg.EventConsumerEnabled())
	}
	if strings.TrimSpace(cfg.Limen.BaseURL) != "" || strings.TrimSpace(cfg.Limen.SandboxBaseURL) != "" ||
		cfg.RequirementReviewAI.Enabled || cfg.MetricsAI.Enabled() {
		t.Fatal("Limen/AI integrations must be disabled in OSS profile")
	}
	if cfg.SSOEnabled() || cfg.Auth.SSO.Debug || strings.TrimSpace(cfg.Auth.SSO.VerifyBaseURL) != "" || strings.TrimSpace(cfg.Auth.CookieDomain) != "" {
		t.Fatalf("SSO must be disabled without internal defaults in OSS profile: %+v", cfg.Auth.SSO)
	}
	if cfg.GitHubOAuthEnabled() || cfg.Auth.GitHub.Enabled {
		t.Fatalf("GitHub OAuth must default to disabled in OSS profile: %+v", cfg.Auth.GitHub)
	}
	if cfg.ProductAcceptanceReview.Enabled || cfg.ProductAcceptanceReview.TestBenchEnabled {
		t.Fatalf("ProductAcceptanceReview must be disabled in OSS profile: %+v", cfg.ProductAcceptanceReview)
	}
	if cfg.SchedulingBackfillEnabled() {
		t.Fatal("SchedulingBackfillEnabled() must be false in OSS profile")
	}
	if cfg.DesktopRelease.Enabled || cfg.ObjectStorageEnabled() || cfg.ImageBedEnabled() || cfg.MongoEnabled() ||
		cfg.TopicEnabled() || cfg.ContextSync.Enabled || cfg.TaskProgress.Enabled || cfg.TaskProgress.BugEnabled ||
		cfg.AgentMCPPublicBaseURL() != "" || cfg.AgentMCPCatalogBaseURL() != "" {
		t.Fatal("optional and deferred integrations must be disabled in OSS profile")
	}

	// Retained capabilities must have no hardcoded internal defaults and stay off until explicitly configured.
	if cfg.GitLabEnabled() || strings.TrimSpace(cfg.GitLab.BaseURL) != "" {
		t.Fatalf("GitLab must have no internal default and remain disabled: %+v", cfg.GitLab)
	}
	if cfg.MeegleMetric.Enabled() || strings.TrimSpace(cfg.MeegleMetric.BaseURL) != "" {
		t.Fatalf("MeegleMetric must have no internal default and remain disabled: %+v", cfg.MeegleMetric)
	}
	if cfg.Multica.Enabled || strings.TrimSpace(cfg.Multica.BaseURL) != "" || strings.TrimSpace(cfg.Multica.CodriveBaseURL) != "" {
		t.Fatalf("Multica must have no internal default and remain disabled: %+v", cfg.Multica)
	}
	if got := cfg.CaseQCInfraBaseURL(); got != "" {
		t.Fatalf("CaseQCInfraBaseURL() = %q, want empty string when unconfigured", got)
	}
}

func TestOSSProfileFailClosedRejectsAuthBypasses(t *testing.T) {
	base := loadShipHelmOSSProfileForTest(t)

	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{
			name: "public_profile_disable_middleware",
			mutate: func(c *Config) {
				c.Auth.DisableMiddleware = true
			},
		},
		{
			name: "public_profile_sso_debug",
			mutate: func(c *Config) {
				c.Auth.SSO.Debug = true
			},
		},
		{
			name: "public_profile_demo_user_fallback",
			mutate: func(c *Config) {
				c.Auth.AllowDemoUserIDFallback = true
			},
		},
		{
			name: "oss_profile_rejects_disable_middleware_even_in_dev_mode",
			mutate: func(c *Config) {
				c.Mode = "dev"
				c.Auth.DisableMiddleware = true
				c.Auth.HookUserId = "dev-user"
			},
		},
		{
			name: "oss_profile_rejects_sso_debug_even_in_dev_mode",
			mutate: func(c *Config) {
				c.Mode = "dev"
				c.Auth.SSO.Debug = true
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			tc.mutate(&cfg)
			if err := cfg.ValidateRedisAndAuth(); err == nil {
				t.Fatalf("expected fail-closed validation error for %s, got nil", tc.name)
			}
			if cfg.LocalAuthBypass() {
				t.Fatalf("expected LocalAuthBypass() == false for OSS profile (%s)", tc.name)
			}
		})
	}
}

func TestOSSProfileZeroValueDefaultsAreFailClosed(t *testing.T) {
	cfg := Config{Profile: ProfileOSS}
	if cfg.WebhookPublishEnabled() {
		t.Fatal("OSS profile must default WebhookPublishEnabled() to false when omitted")
	}
	if cfg.SSOEnabled() {
		t.Fatal("OSS profile must default SSOEnabled() to false when VerifyBaseURL is empty")
	}
	if cfg.SchedulingBackfillEnabled() {
		t.Fatal("OSS profile must disable SchedulingBackfillEnabled() by default")
	}
	if !(&Config{}).SchedulingBackfillEnabled() {
		t.Fatal("non-OSS profile must preserve SchedulingBackfillEnabled() == true")
	}
	if (*Config)(nil).SchedulingBackfillEnabled() {
		t.Fatal("nil config must report SchedulingBackfillEnabled() == false")
	}
	if got := cfg.CaseQCInfraBaseURL(); got != "" {
		t.Fatalf("CaseQCInfraBaseURL() = %q, want empty string", got)
	}
	if cfg.GitLabEnabled() {
		t.Fatal("GitLabEnabled() must be false when unconfigured")
	}
	cfg.GitLab.BaseURL = "https://gitlab.example.com"
	cfg.GitLab.Token = "${UNEXPANDED_TOKEN}"
	if cfg.GitLabEnabled() {
		t.Fatal("GitLabEnabled() must reject unexpanded env placeholder token")
	}
}

func TestTrackedYAMLConfigsContainNoInternalEnterpriseDomains(t *testing.T) {
	// Negative regression guard: ensure tracked backend YAML templates never reintroduce internal enterprise domains.
	forbiddenFragments := []string{
		"fulltrust" + ".link",
		"gateio" + ".internal",
		"gateio" + ".tech",
		"gatexsecurity" + ".com",
		"halftrust" + ".xyz",
		"excore" + ".tokyo",
		"test-gateio-admin",
		"@gate" + ".me",
	}

	matches, err := filepath.Glob("../../etc/*.yaml")
	if err != nil {
		t.Fatalf("glob etc yaml: %v", err)
	}
	if len(matches) == 0 {
		t.Fatal("expected tracked YAML configs under apps/backend/etc/")
	}
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		lower := strings.ToLower(string(data))
		for _, fragment := range forbiddenFragments {
			if strings.Contains(lower, fragment) {
				t.Errorf("%s contains forbidden internal domain fragment %q", path, fragment)
			}
		}
	}
}
