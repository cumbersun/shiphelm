package logic

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Abee 机器人走飞书**长连接**（larkws）：每个启动了 worker 的进程都会自己连一条，
// 飞书把每条消息投给其中任意一条。而会话状态（limen threadID、写前确认票）在进程内存里，
// 于是同一段对话的相邻两轮落到不同进程时，上下文和确认票就都不见了。
//
// 2026-09-22 test 实测钉死：出卡那一轮 `pending set` 打在 A 进程，用户回「确认」被别的进程
// 接走，那边 `pending get` 一行日志都没有（store 里压根没有这个会话），于是回
// 「当前没有待确认的操作」，这笔写入无声丢失。test 有 5 个泳道共用同一份 Nacos，
// 生产 api 是 2 副本，都会犯，只是概率不同。
//
// 这里用一张 DB 租约表按 Lark AppID 做单实例选主：同一应用抢到的跑长连接，其余待命；持有者定期续租，
// 挂掉后租约过期由别人接管，故障接管时间上界就是租约时长。
//
// 为什么不用 Redis：AuthCenter 那条 Redis 是可选依赖（禁用时 Abee 会退回固定凭证），
// 拿一个可选组件当"谁来跑"的唯一裁判不合适；Postgres 本来就是硬依赖。

const (
	larkAbeeLeaseName = "lark-abee-worker" // 租约名前缀；完整键还包含 AppID 哈希。
	// 租约时长即故障接管时间上界。取 30 秒：短到用户感知不明显，长到网络抖一下不会来回易主。
	larkAbeeLeaseTTL = 30 * time.Second
	// 续租间隔取 TTL 的三分之一，允许连丢两次心跳仍不掉租约。
	larkAbeeLeaseRenewInterval = larkAbeeLeaseTTL / 3
	// 没抢到时的重试间隔。比 TTL 略短，持有者一挂就能较快补位。
	larkAbeeLeaseRetryInterval = larkAbeeLeaseTTL / 2
)

// larkAbeeLeaseStore 抽成接口是为了能脱库测选主循环的行为（抢到/丢失/让出）。
type larkAbeeLeaseStore interface {
	// acquire 抢占或续租。返回 true 表示此刻由 holder 持有。
	acquire(ctx context.Context, holder string, ttl time.Duration) (bool, error)
	// release 主动让出（仅当自己仍是持有者），让接管不必等满一个 TTL。
	release(ctx context.Context, holder string) error
}

type larkAbeeDBLeaseStore struct {
	db   *gorm.DB
	name string
}

// 同一个 Lark 应用的 Pod 互斥；不同应用即使共用数据库也各自保持一条长连接。
// 哈希使租约名始终满足 name varchar(64)，旧的全局租约会自然过期。
func larkAbeeLeaseNameForApp(appID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(appID)))
	return larkAbeeLeaseName + "-" + hex.EncodeToString(sum[:12])
}

// acquire 一条 SQL 完成"抢占或续租"：
//   - 行不存在 → 插入，抢到；
//   - 行存在且已过期 → 抢占；
//   - 行存在且持有者就是自己 → 续租；
//   - 行存在、未过期、持有者是别人 → WHERE 不成立，不更新，RowsAffected=0，抢不到。
//
// 判据放在 WHERE 里由数据库一次性裁决，不做"先查后写"——那中间有窗口，两个进程会同时认为自己抢到了。
func (s larkAbeeDBLeaseStore) acquire(ctx context.Context, holder string, ttl time.Duration) (bool, error) {
	if s.db == nil {
		return false, fmt.Errorf("lark abee lease: database is not configured")
	}
	result := s.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_worker_leases (name, holder, expires_at, updated_at)
VALUES (?, ?, now() + (? * interval '1 second'), now())
ON CONFLICT (name) DO UPDATE
SET holder = excluded.holder, expires_at = excluded.expires_at, updated_at = now()
WHERE lark_abee_worker_leases.expires_at <= now()
   OR lark_abee_worker_leases.holder = excluded.holder`,
		s.name, holder, int64(ttl/time.Second))
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// release 只让出自己持有的那份，避免把别人刚抢到的租约误清掉。
func (s larkAbeeDBLeaseStore) release(ctx context.Context, holder string) error {
	if s.db == nil {
		return nil
	}
	return s.db.WithContext(ctx).Exec(
		`UPDATE lark_abee_worker_leases SET expires_at = now(), updated_at = now() WHERE name = ? AND holder = ?`,
		s.name, holder).Error
}

// newLarkAbeeHolderID 用 Pod 名加随机后缀。只用 Pod 名不够：同名 Pod 重启后会把
// 上一条尚未过期的租约当成"自己的"直接续租，而那条其实属于已经死掉的进程。
func newLarkAbeeHolderID() string {
	host := strings.TrimSpace(os.Getenv("HOSTNAME"))
	if host == "" {
		host, _ = os.Hostname()
	}
	if host = strings.TrimSpace(host); host == "" {
		host = "unknown"
	}
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Sprintf("%s-%d", host, time.Now().UnixNano())
	}
	return host + "-" + hex.EncodeToString(suffix[:])
}

// larkAbeeRunner 是"持有租约期间要跑的东西"。抽出来是为了让选主循环能脱离真实长连接测试。
type larkAbeeRunner func(ctx context.Context) error

// runLarkAbeeWithLease 是选主循环：抢到租约就跑 worker，跑的过程中持续续租；
// 续租失败（网络断了、或被别人抢走）立刻取消 worker 的 ctx，把长连接让出去，回到抢占。
//
// 只在这里做"谁来跑"的裁决，larkabee 包本身一行不用改。
func runLarkAbeeWithLease(
	ctx context.Context, store larkAbeeLeaseStore, holder string, run larkAbeeRunner,
	onEvent func(format string, args ...any),
) {
	if onEvent == nil {
		onEvent = func(string, ...any) {}
	}
	for ctx.Err() == nil {
		held, err := store.acquire(ctx, holder, larkAbeeLeaseTTL)
		if err != nil {
			onEvent("[lark-abee] 抢租约失败，%s 后重试: %v", larkAbeeLeaseRetryInterval, err)
		} else if !held {
			onEvent("[lark-abee] 长连接由别的实例持有，本实例待命（%s 后重试）", larkAbeeLeaseRetryInterval)
		}
		if err != nil || !held {
			if !sleepOrDone(ctx, larkAbeeLeaseRetryInterval) {
				return
			}
			continue
		}

		onEvent("[lark-abee] 已取得长连接租约 holder=%s，开始接收消息", holder)
		runCtx, cancel := context.WithCancel(ctx)
		renewDone := make(chan struct{})
		go func() {
			defer close(renewDone)
			keepLarkAbeeLeaseRenewed(runCtx, store, holder, cancel, onEvent)
		}()

		if err := run(runCtx); err != nil && ctx.Err() == nil {
			onEvent("[lark-abee] 长连接退出: %v", err)
		}
		cancel()
		<-renewDone
		// 主动让出，接管方不必等满一个 TTL。用 ctx 之外的超时，进程正在退出时也要发得出去。
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := store.release(releaseCtx, holder); err != nil {
			onEvent("[lark-abee] 让出租约失败（等它自然过期即可）: %v", err)
		}
		releaseCancel()
		if !sleepOrDone(ctx, larkAbeeLeaseRetryInterval) {
			return
		}
	}
}

// keepLarkAbeeLeaseRenewed 续租失败就 cancel，让本实例立刻停止接收消息。
// 宁可短暂没人接，也不要两个实例同时接——后者会把会话状态劈成两半。
func keepLarkAbeeLeaseRenewed(
	ctx context.Context, store larkAbeeLeaseStore, holder string,
	cancel context.CancelFunc, onEvent func(format string, args ...any),
) {
	ticker := time.NewTicker(larkAbeeLeaseRenewInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			held, err := store.acquire(ctx, holder, larkAbeeLeaseTTL)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				onEvent("[lark-abee] 续租失败，让出长连接: %v", err)
				cancel()
				return
			}
			if !held {
				onEvent("[lark-abee] 租约已被别的实例接管，让出长连接")
				cancel()
				return
			}
		}
	}
}

// sleepOrDone 返回 false 表示 ctx 已结束、调用方该退出了。
func sleepOrDone(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
