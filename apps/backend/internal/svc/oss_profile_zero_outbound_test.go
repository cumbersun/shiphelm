package svc

import (
	"fmt"
	"net/http"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/auth"

	"github.com/alicebob/miniredis/v2"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

type denyAllRoundTripper struct {
	mu       sync.Mutex
	requests []string
}

func (d *denyAllRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	d.mu.Lock()
	d.requests = append(d.requests, fmt.Sprintf("%s %s", req.Method, req.URL.String()))
	d.mu.Unlock()
	return nil, fmt.Errorf("unexpected outbound HTTP request in OSS profile: %s %s", req.Method, req.URL.String())
}

func (d *denyAllRoundTripper) Recorded() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, len(d.requests))
	copy(out, d.requests)
	return out
}

func TestOSSProfileServiceContextZeroOutboundAndBGroupDisabled(t *testing.T) {
	// Intercept http.DefaultTransport so any unexpected external HTTP call fails this test.
	prevTransport := http.DefaultTransport
	interceptor := &denyAllRoundTripper{}
	http.DefaultTransport = interceptor
	t.Cleanup(func() {
		http.DefaultTransport = prevTransport
	})

	mr := miniredis.RunT(t)
	t.Setenv("POSTGRES_HOST", "127.0.0.1")
	t.Setenv("POSTGRES_DB", "shiphelm")
	t.Setenv("POSTGRES_USER", "postgres")
	t.Setenv("POSTGRES_PASSWORD", "postgres")
	t.Setenv("REDIS_HOST", mr.Addr())
	t.Setenv("REDIS_USER", "")
	t.Setenv("REDIS_PASS", "")
	t.Setenv("REDIS_KEY", "shiphelm")
	t.Setenv("SHIPHELM_JWT_SECRET", "oss-test-jwt-secret-min-16b")

	var cfg config.Config
	if err := conf.Load("../../etc/shiphelm-oss.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatalf("load shiphelm-oss.yaml: %v", err)
	}
	if err := cfg.ValidateRedisAndAuth(); err != nil {
		t.Fatalf("ValidateRedisAndAuth: %v", err)
	}
	if err := cfg.ValidateAgentMCP(); err != nil {
		t.Fatalf("ValidateAgentMCP: %v", err)
	}

	// Telemetry is disabled in shiphelm-oss.yaml; MustSetUp must not emit any outbound HTTP request.
	cfg.MustSetUp()

	// Construct ServiceContext without a live external PostgreSQL socket; all non-DB startup
	// hooks (Mongo, AgentMCPCatalog, Transflow/Nimbus checks) still execute.
	noDBCfg := cfg
	noDBCfg.Databases = nil
	svcCtx := NewServiceContext(noDBCfg)

	// Explicitly exercise client-wiring helpers with the full OSS config to ensure every
	// B-group and unconfigured optional integration remains disabled/nil.
	svcCtx.initLarkOpenAPIClients(cfg)
	if _, configured := resolveNexusClientConfig(cfg); configured {
		t.Fatal("Nexus client must not be configured in OSS profile")
	}
	if ready, _ := NexusWebhookSubscriptionReady(cfg); ready {
		t.Fatal("Nexus webhook subscription must not be ready in OSS profile")
	}
	if client := newAgentMCPCatalogClient(cfg); client != nil {
		t.Fatal("AgentMCPCatalog client must be nil when unconfigured in OSS profile")
	}

	// Exercise local Redis auth wiring (using miniredis) to confirm SSO stays disabled (nil)
	// and Redis bridge initialization performs zero external HTTP outbound requests.
	rds := redis.MustNewRedis(cfg.Redis.RedisConf)
	svcCtx.Redis = rds
	core := cfg.Auth.AuthCore()
	svcCtx.AuthWhitelist = auth.NewWhiteList(core.APIWhiteList)
	if cfg.SSOEnabled() {
		t.Fatal("SSOEnabled() must be false in default OSS profile")
	}
	if bridge := newRealtimeBridgeClient(cfg); bridge != nil {
		_ = bridge.Close()
	}

	// Assert all B-group and unconfigured external clients are nil.
	if svcCtx.AgentMCPCatalog != nil {
		t.Fatal("expected AgentMCPCatalog == nil")
	}
	if svcCtx.TransflowClient != nil || svcCtx.TranslationStore != nil {
		t.Fatal("expected TransflowClient and TranslationStore == nil")
	}
	if svcCtx.ContextSyncPublisher != nil || svcCtx.ContextSyncDispatcher != nil {
		t.Fatal("expected ContextSyncPublisher and ContextSyncDispatcher == nil")
	}
	if svcCtx.LarkOpenAPIClient != nil || svcCtx.LarkDocumentOpenAPIClient != nil ||
		svcCtx.LarkAbeeOpenAPIClient != nil || svcCtx.LarkMcpOpenAPIClient != nil ||
		svcCtx.LarkAvatarClient != nil {
		t.Fatal("expected all Lark/ABee clients == nil")
	}
	if svcCtx.GitLabClient != nil {
		t.Fatal("expected GitLabClient == nil when unconfigured")
	}
	if svcCtx.NexusClient != nil {
		t.Fatal("expected NexusClient == nil")
	}
	if svcCtx.SSOVerifier != nil {
		t.Fatal("expected SSOVerifier == nil when SSO VerifyBaseURL is unconfigured")
	}
	if svcCtx.GitHubOAuthClient != nil {
		t.Fatal("expected GitHubOAuthClient == nil when GitHub OAuth is disabled")
	}
	if svcCtx.StorageClient != nil || svcCtx.ImageBed != nil {
		t.Fatal("expected StorageClient and ImageBed == nil when disabled")
	}
	if svcCtx.MongoClient != nil || svcCtx.MongoDB != nil {
		t.Fatal("expected MongoClient and MongoDB == nil when disabled")
	}
	if svcCtx.TaskProgressTriggerWorker != nil || svcCtx.TaskProgressAbeeWorker != nil ||
		svcCtx.BugProgressTriggerWorker != nil || svcCtx.BugProgressAbeeWorker != nil {
		t.Fatal("expected TaskProgress/BugProgress workers == nil when disabled")
	}

	if reqs := interceptor.Recorded(); len(reqs) != 0 {
		t.Fatalf("expected zero outbound HTTP requests in OSS profile, captured %d: %v", len(reqs), reqs)
	}
}
