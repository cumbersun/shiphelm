package server

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/executor"
	"gateai_aicp/apps/local-gateway/internal/handler"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"gateai_aicp/apps/local-gateway/internal/platform"
	"gateai_aicp/apps/local-gateway/internal/upgrade"
	"gateai_aicp/apps/local-gateway/internal/versioncheck"
	"gateai_aicp/apps/local-gateway/internal/vibe"
	"gateai_aicp/apps/local-gateway/pkg/version"
)

// corsMiddleware 统一注入 CORS 响应头，并处理 OPTIONS 预检请求
func corsMiddleware(next http.Handler, allowedOrigins []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/execution/v1/") || r.URL.Path == "/api/gateway/environment" {
			// Browser subscriptions enforce their own strict Origin policy,
			// including preflight; legacy wildcard CORS must not authorize them.
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")

		// 特殊处理：如果配置了 "*"，允许所有域名
		if len(allowedOrigins) == 1 && allowedOrigins[0] == "*" {
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			} else {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
		} else if len(allowedOrigins) > 0 {
			// 白名单模式：只有 Origin 不为空且在白名单中时才返回
			if origin != "" {
				for _, allowed := range allowedOrigins {
					if origin == allowed {
						w.Header().Set("Access-Control-Allow-Origin", origin)
						break
					}
				}
			} else {
				// 请求没有 Origin 头（如 curl 直接访问），返回 * 兼容
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
		} else {
			// 没有限制时，反射请求的 Origin（而不是返回 *）
			// 某些浏览器在特定场景下不接受 *，必须返回具体的 Origin
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			} else {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
		}

		// Private Network Access (PNA) / Local Network Access (LNA) 支持
		// Chrome 访问本地服务时必须返回此头（生死线）
		w.Header().Set("Access-Control-Allow-Private-Network", "true")

		// 其他 CORS 头
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-User-Id")
		w.Header().Set("Access-Control-Max-Age", "86400")

		// Vary 头，确保缓存正确处理
		w.Header().Set("Vary", "Origin")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// gatewayHTTPHandler assembles the HTTP boundary without starting local tools.
func gatewayHTTPHandler(next http.Handler, allowedOrigins []string, management *maintenance.Handler, sharedSecret string) http.Handler {
	return management.GuardLegacy(corsMiddleware(next, allowedOrigins), sharedSecret)
}

// Start 启动 HTTP 服务并处理优雅退出
func Start(cfg *config.Config) error {
	// Old installations retain their preference while adopting the fixed launcher.
	// A missing user manager must not prevent a manual Gateway start.
	if err := maintenance.RepairAutostart(); err != nil {
		log.Printf("[WARN] [server] 登录启动配置未修复，可稍后重新设置登录启动：%v", err)
	}
	// 注册所有平台
	platform.RegisterPlatforms(cfg.MCP, cfg.WorkingDir)

	// 持久化 Codex / Claude 的 task → session 绑定，避免 Gateway 重启后重复拉起。
	if homeDir, err := os.UserHomeDir(); err == nil {
		sessionPath := filepath.Join(homeDir, ".gate-codriver", "session-bindings.json")
		if err := executor.TaskSessions.EnablePersistence(sessionPath); err != nil {
			log.Printf("[WARN] [server] 加载本地会话绑定失败，将仅在当前进程内防重复: %v", err)
		}
	}

	// 代理开关状态（默认开启）
	enabled := true

	// 初始化后端客户端
	backendClient := client.NewBackendClient(cfg.BackendURL, 5*time.Second)

	// 创建执行流水线
	pipeline := executor.NewPipeline(platform.Registry, backendClient)

	// 初始化升级管理器
	upgradeManager := upgrade.NewManager(backendClient)

	// 初始化版本检查器（每 30 分钟检查一次）
	versionChecker := versioncheck.NewChecker(backendClient, 30*time.Minute)

	// 启动版本检查（后台 goroutine，启动后立即检查一次）
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mux := http.NewServeMux()
	closeConversation, conversationErr := startConversationRuntime(ctx, cfg, mux)
	if conversationErr != nil {
		log.Printf("[WARN] [server] 本地会话能力不可用，旧 Gateway 功能继续: %v", conversationErr)
	} else {
		defer closeConversation()
	}
	versionChecker.Start(ctx)

	// 检查是否需要自动升级（SafeUpgrade 流程）
	safeUpgradeManager := upgrade.NewSafeUpgradeManager(backendClient)
	go func() {
		// 延迟 5 秒启动，避免启动风暴
		time.Sleep(5 * time.Second)
		if shouldAuto, info, err := safeUpgradeManager.ShouldAutoUpgrade(ctx); err == nil && shouldAuto {
			// 只有 Nacos 明确开启 AutoUpgrade 时才执行自动升级，默认关闭
			if info.AutoUpgrade {
				log.Printf("[INFO] [server] 检测到版本过低且 AutoUpgrade=true，触发自动升级 | local=%s fatal=%s",
					version.LocalVersion(), info.FatalVersion)
				if err := safeUpgradeManager.Execute(ctx, info); err != nil {
					log.Printf("[WARN] [server] 自动升级失败: %v，将由版本检查器拦截 launch 请求", err)
				}
			} else {
				log.Printf("[WARN] [server] 检测到版本过低但 AutoUpgrade=false，将由版本检查器拦截 launch 请求，提示用户手动升级")
			}
		}
	}()

	// 健康检查
	mux.HandleFunc("/api/health", handler.Health)

	// 启动任务（POST）+ 进度查询（GET）
	launchHandler := &handler.LaunchHandler{
		Pipeline:   pipeline,
		Enabled:    &enabled,
		VersionChk: versionChecker,
	}
	gwHandler := &handler.GatewayHandler{
		Enabled:        &enabled,
		Registry:       platform.Registry,
		BackendClient:  backendClient,
		UpgradeManager: upgradeManager,
	}
	registerLegacyRoutes(mux, launchHandler, gwHandler)

	// Sensitive management is gated by exact configured Origin plus an ephemeral nonce.
	managementHandler := maintenance.NewHandler(append(append([]string{}, cfg.AllowedOrigins...), cfg.ConversationAllowedOrigins...), maintenance.Start)
	mux.Handle("/api/gateway/maintenance", managementHandler)
	mux.Handle("/api/gateway/environment", maintenance.NewEnvironmentHandler(cfg.BackendURL, maintenance.Start))

	// 网关管理接口
	mux.HandleFunc("/api/gateway/status", gwHandler.HandleStatus)
	mux.HandleFunc("/api/gateway/version", gwHandler.HandleVersion)
	mux.HandleFunc("/api/gateway/upgrade", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			managementHandler.ServeHTTP(w, r)
		case http.MethodGet:
			gwHandler.HandleUpgradeTask(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	// Persist the bridge credential for both independently started and desktop-connected services.
	shared, secretErr := lifecycle.SharedSecret(maintenance.Dir(), cfg.SharedSecret)
	if secretErr != nil {
		return fmt.Errorf("无法保存本机连接凭据: %w", secretErr)
	}
	cfg.SharedSecret = shared
	// Vibe Live：监控本机 AI 会话、同步阻塞审批、配额、WS。
	vibeStatePath := cfg.VibeStatePath
	if vibeStatePath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			vibeStatePath = filepath.Join(home, ".gate-codriver", "vibe-state.json")
		}
	}
	vibeStore := vibe.NewStore(vibeStatePath)
	vibeHandler := vibe.NewHandler(vibeStore, cfg.SharedSecret)
	vibeHandler.Register(mux)
	// Observe-only watchers for Codex/Cursor sessions (no blocking hook for those).
	vibe.NewWatcher(vibeStore).Start()

	// 把实际监听端口写入运行时文件，供 `vibe-hook`（由 Claude Code 在独立 env 中拉起）发现网关地址。
	writeRuntimeFile(cfg.Host, cfg.Port)

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: gatewayHTTPHandler(mux, cfg.AllowedOrigins, managementHandler, cfg.SharedSecret),
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("启动失败: %w", err)
	}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)
	lifecycle.Current.Ready()
	// 在 goroutine 中启动服务
	go func() {
		log.Printf("[INFO] [server] 监听 %s", addr)
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[ERROR] [server] 启动失败： %v", err)
		}
	}()

	// 监听系统信号，优雅退出
	<-quit

	log.Println("[INFO] [server] 正在关闭服务…")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("服务关闭失败: %w", err)
	}

	log.Println("[INFO] [server] 服务已停止")
	return nil
}

// writeRuntimeFile 写 ~/.gate-codriver/runtime.json，记录网关实际监听地址，
// 供 vibe-hook 等本机子进程发现端口（端口可能由桌面客户端动态注入）。
func writeRuntimeFile(host string, port int) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := filepath.Join(home, ".gate-codriver")
	_ = os.MkdirAll(dir, 0o755)
	content := fmt.Sprintf(`{"host":%q,"port":%d,"baseUrl":"http://%s:%d"}`, host, port, host, port)
	_ = os.WriteFile(filepath.Join(dir, "runtime.json"), []byte(content), 0o644)
}
