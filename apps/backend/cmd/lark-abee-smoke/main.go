// Command lark-abee-smoke runs a local-only Lark long-connection bridge to the
// existing Abee/Limen backend. It is intentionally a smoke-test adapter, not a
// production bot service.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/zeromicro/go-zero/core/conf"

	lark "github.com/larksuite/oapi-sdk-go/v3"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

type options struct {
	checkOnly  bool
	ask        string
	configFile string
}

func main() {
	if err := run(context.Background(), parseOptions()); err != nil {
		log.Fatal(err)
	}
}

func parseOptions() options {
	var opts options
	flag.BoolVar(&opts.checkOnly, "check", false, "check the local Abee backend and exit")
	flag.StringVar(&opts.ask, "ask", "", "call local Abee directly and print the answer, without connecting to Lark")
	flag.StringVar(&opts.configFile, "f", "etc/aicp-local.yaml", "backend YAML containing the LarkAbee section")
	flag.Parse()
	return opts
}

func run(ctx context.Context, opts options) error {
	fileLarkConfig, err := loadLarkAbeeConfig(opts.configFile)
	if err != nil {
		return fmt.Errorf("load LarkAbee config: %w", err)
	}
	larkConfig := resolveLarkAbeeConfig(fileLarkConfig)

	backendURL := envOrDefault("ABEE_BACKEND_URL", "http://127.0.0.1:3460")
	spaceID := os.Getenv("ABEE_SPACE_ID")
	abeeClient := larkabee.NewClient(larkabee.ClientConfig{
		BackendURL:   backendURL,
		AssistantID:  os.Getenv("ABEE_ASSISTANT_ID"),
		ModelName:    os.Getenv("ABEE_MODEL_NAME"),
		ExpertKey:    os.Getenv("ABEE_EXPERT_KEY"),
		SessionToken: os.Getenv("ABEE_SESSION_TOKEN"),
		CookieName:   os.Getenv("ABEE_SESSION_COOKIE_NAME"),
		SpaceID:      spaceID,
	}, &http.Client{Timeout: 2 * time.Minute})
	service := larkabee.NewService(abeeClient, larkabee.ServiceConfig{
		SpaceID:   spaceID,
		SpaceName: os.Getenv("ABEE_SPACE_NAME"),
	})

	if opts.checkOnly {
		checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		result, err := abeeClient.Preflight(checkCtx)
		if err != nil {
			return fmt.Errorf("Abee preflight failed: %w", err)
		}
		fmt.Printf("Abee preflight OK: backend=%s assistant_configured=%t\n", result.BackendURL, result.AssistantID != "")
		return nil
	}

	if query := strings.TrimSpace(opts.ask); query != "" {
		askCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		reply, err := service.ReplyFor(askCtx, larkabee.Message{ChatType: "p2p", Content: query})
		if err != nil {
			return fmt.Errorf("local Abee query failed: %w", err)
		}
		fmt.Println(reply)
		return nil
	}

	if !larkConfig.Enabled {
		return errors.New("LarkAbee.Enabled must be true for long-connection mode")
	}
	appID := larkConfig.AppID
	appSecret := larkConfig.AppSecret
	if appID == "" || appSecret == "" {
		return errors.New("LarkAbee.AppID and LarkAbee.AppSecret are required for long-connection mode")
	}
	openBaseURL := larkConfig.OpenBaseURL

	botChannel, err := larkabee.NewLarkChannel(larkabee.LarkChannelConfig{
		AppID:       appID,
		AppSecret:   appSecret,
		OpenBaseURL: openBaseURL,
	})
	if err != nil {
		return err
	}
	worker := larkabee.NewWorker(botChannel, service, nil)
	workerCtx, stopSignal := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignal()
	return worker.Run(workerCtx)
}

func envOrDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func resolveLarkOpenBaseURL(value string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return lark.LarkBaseUrl
}

func loadLarkAbeeConfig(path string) (config.LarkAbeeConf, error) {
	var fileConfig struct {
		LarkAbee config.LarkAbeeConf `json:"LarkAbee,optional"`
	}
	if err := conf.Load(path, &fileConfig, conf.UseEnv()); err != nil {
		return config.LarkAbeeConf{}, err
	}
	return fileConfig.LarkAbee, nil
}

func resolveLarkAbeeConfig(fileConfig config.LarkAbeeConf) config.LarkAbeeConf {
	fileConfig.OpenBaseURL = resolveLarkOpenBaseURL(envOrDefault("LARK_OPEN_BASE_URL", fileConfig.OpenBaseURL))
	fileConfig.AppID = envOrDefault("LARK_APP_ID", fileConfig.AppID)
	fileConfig.AppSecret = envOrDefault("LARK_APP_SECRET", fileConfig.AppSecret)
	return fileConfig
}
