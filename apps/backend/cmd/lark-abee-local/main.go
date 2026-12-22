// Command lark-abee-local 只启动 Backend 内置的 Lark @Abee 长连接 worker，不起 HTTP
// 服务、不跑任何后台 worker。用途：本地联调 REQ-3730 时，用本机进程为 Abee 应用建立
// 长连接，直连 limen，身份反查走同一份 users 模型——与 Backend 主进程里
// logic.StartLarkAbeeWorker 的接线完全一致，只是少了其余组件。
//
// 与 cmd/lark-abee-smoke 的区别：smoke 走浏览器代理 /api/abee/limen（需要一个跑着的
// backend 和会话 cookie），本命令走服务端 ServerClient（X-Limen-Token + X-Limen-Codrive-Token）。
//
// 用法（apps/backend 目录下，凭证放 .env，不写进 yaml）：
//
//	NACOS_ENABLED=false go run ./cmd/lark-abee-local -f etc/aicp-local.yaml
//
// 仅供开发/联调，部署时不要与 Backend 同时对同一应用建连接。
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/joho/godotenv"
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/stores/redis"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
)

func main() {
	configFile := flag.String("f", "etc/aicp-local.yaml", "backend YAML（含 LarkAbee / Limen / Databases）")
	flag.Parse()

	// 与 gateai_aicp.go 一致：先仓库根目录 .env，再当前目录 .env（后者可覆盖）。
	_ = godotenv.Load(filepath.Join("..", "..", ".env"))
	_ = godotenv.Load(".env")

	if err := run(*configFile); err != nil {
		log.Fatalf("[lark-abee-local] %v", err)
	}
}

func run(configFile string) error {
	var c config.Config
	conf.MustLoad(configFile, &c, conf.UseEnv())
	// 与主进程一致：Host/Port 分开写时拼成 host:port，否则 Redis 拨号报 missing port。
	c.NormalizeRedisAddr()

	if !c.LarkAbee.Enabled {
		return errors.New("LarkAbee.Enabled 为 false，没有可启动的 worker")
	}
	if strings.TrimSpace(c.Limen.Token) == "" {
		// GA-1887：缺了每次 run 都 403 model_token_denied，见 larkabee.ServerClientConfig.LimenToken。
		log.Printf("[lark-abee-local] 警告：Limen.Token 为空，limen 会拒绝所有 run（403 model_token_denied）")
	}

	pgConf := c.Databases[config.DefaultDBKey]
	db, err := pgConf.Connect()
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	users := model.NewUsersModel(sqladapter.ModelConnFromDB(sqlDB))

	runtimeConfig := logic.LarkAbeeRuntimeConfig(c)
	// 与 svc.NewServiceContext 同一套接线：Redis 可用才有 AuthCenter，才能为 @ 者本人签发委托会话。
	// 本地联调要让 agent-mcp（test）认这把会话，Redis / JWT 秘钥 / key 前缀必须与 test 环境一致。
	if c.RedisEnabled() {
		rds := redis.MustNewRedis(c.Redis.RedisConf)
		center := auth.NewAuthCenter(rds, c.Redis.Key, c.Auth.AuthCore(), repo.NewAuthUserStore(users))
		runtimeConfig.SessionIssuer = logic.LarkSessionIssuer(center, runtimeConfig.SessionTTL)
		log.Printf("[lark-abee-local] 委托会话已启用：redis=%s key_prefix=%s ttl=%s", c.Redis.Host, c.Redis.Key, runtimeConfig.SessionTTL)
	} else {
		log.Printf("[lark-abee-local] 警告：Redis 未启用，退回固定 Limen.LarkDebugToken 身份（不是 @ 者本人）")
	}

	// nil httpClient：与 Backend 主进程一致，SSE 不设总超时，由 ctx 控制生命周期。
	worker, err := larkabee.NewRuntime(runtimeConfig, nil, users)
	if err != nil {
		return err
	}
	if worker == nil {
		return errors.New("worker 未创建（LarkAbee.Enabled 为 false）")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("[lark-abee-local] 启动 Lark 长连接 worker：app_id=%s limen=%s assistant=%s", c.LarkAbee.AppID, c.Limen.BaseURL, c.Limen.AssistantID)
	return worker.Run(ctx)
}
