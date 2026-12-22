package logic

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/webhook"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 订阅目录与真实事件流量的对账——**这条才是对症 2026-09 评论缺陷的检查**。
//
// 为什么同目录下那条静态守卫不够：它比对的是"目录 vs topology 配置"，
// 而这次的缺陷是 topology 配置**一直都在**（requirement.comment_changed 挂在
// POST /api/comments 上），只是前端在 9 月初改走了 POST /api/activity/comments。
// 配置没变、代码没变、测试全绿，可用户就是收不到——静态检查看不出
// "哪条路由还有真实流量"。已实测反证：把归一化映射清空，静态守卫照样是绿的。
//
// 能抓到这类漂移的只有一件事：拿目录去对真实的 nexus_outbox 数据。
// 所以这条做成连库的巡检，用环境变量门控，不进 CI：
//
//	WEBHOOK_CATALOG_AUDIT_DSN='host=... user=... dbname=... sslmode=disable' \
//	WEBHOOK_CATALOG_AUDIT_DAYS=30 \
//	go test ./internal/logic/ -run TestCatalogEventsHaveRecentTraffic -v
//
// 判据是"报告"而不是"断言"：低频事件（建空间、删项目）近期零流量完全正常，
// 机器分不出"没人做这个操作"和"事件名漂了"。人看一眼就分得出——
// 判据是同一类动作有没有**别的**事件在大量产生（评论那次就是
// requirement.comment_changed 归零、activity.comment.* 每天几百条）。
// 发版前、以及每次改动动态区 / 评论 / 审批这类入口之后，跑一次。
func TestCatalogEventsHaveRecentTraffic(t *testing.T) {
	dsn := os.Getenv("WEBHOOK_CATALOG_AUDIT_DSN")
	if dsn == "" {
		t.Skip("未设置 WEBHOOK_CATALOG_AUDIT_DSN，跳过目录与真实流量的对账")
	}
	days := 30
	if raw := os.Getenv("WEBHOOK_CATALOG_AUDIT_DAYS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			days = parsed
		}
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("连库失败：%v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("取连接失败：%v", err)
	}
	defer sqlDB.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	type row struct {
		EventType string
		Total     int64
		LastSeen  *time.Time
	}
	var rows []row
	if err := db.WithContext(ctx).Raw(`
		SELECT event_type AS event_type, count(*) AS total, max(created_at) AS last_seen
		  FROM nexus_outbox
		 WHERE created_at > now() - make_interval(days => ?)
		 GROUP BY event_type`, days).Scan(&rows).Error; err != nil {
		t.Fatalf("查 nexus_outbox 失败：%v", err)
	}

	traffic := make(map[string]row, len(rows))
	for _, r := range rows {
		traffic[r.EventType] = r
	}

	// 归一化会把动态区事件翻译成目录里的说法，所以目录项的流量要把
	// 翻译来源一并算上，否则会把已经修好的评论事件又报成"零流量"。
	sources := map[string][]string{}
	for hostType, eventType := range activityHostEventTypes {
		_ = hostType
		sources[eventType] = append(sources[eventType],
			"activity.comment.created", "activity.comment.updated", "activity.comment.deleted",
			"activity.reply.created", "activity.reply.updated", "activity.reply.deleted")
	}

	var silent []string
	t.Logf("=== 订阅目录 × 近 %d 天真实流量 ===", days)
	for _, event := range webhook.SupportedEventTypes() {
		total := traffic[event].Total
		for _, src := range sources[event] {
			total += traffic[src].Total
		}
		if total == 0 {
			silent = append(silent, event)
			continue
		}
		// 最近时间也要把归一化来源算进去，否则会出现"12039 条、最近 08-24"
		// 这种自相矛盾的行——条数是合并后的，时间却还是老事件名自己的。
		lastSeen := traffic[event].LastSeen
		for _, src := range sources[event] {
			if seen := traffic[src].LastSeen; seen != nil && (lastSeen == nil || seen.After(*lastSeen)) {
				lastSeen = seen
			}
		}
		last := "-"
		if lastSeen != nil {
			last = lastSeen.Format("2006-01-02")
		}
		t.Logf("  %-36s %7d 条  最近 %s", event, total, last)
	}

	if len(silent) > 0 {
		sort.Strings(silent)
		t.Logf("")
		t.Logf("⚠️  以下 %d 个目录项近 %d 天零事件，逐个确认是「没人做这个操作」还是「事件名漂了」：", len(silent), days)
		for _, event := range silent {
			t.Logf("    %s", event)
		}
		t.Logf("")
		t.Logf("判据：去 nexus_outbox 看同一类动作有没有别的事件在产生。")
		t.Logf("有 = 漂了，按 normalizeActivityFanoutRow 那样加归一化；没有 = 低频，放着。")
	}

	// 目录项在库里从来没出现过（不限时间窗），那是实打实的错——
	// 要么事件名一开始就写错了，要么它根本不该出现在目录里。
	var never []string
	for _, event := range webhook.SupportedEventTypes() {
		if len(sources[event]) > 0 {
			continue
		}
		var ever int64
		if err := db.WithContext(ctx).Raw(
			`SELECT count(*) FROM nexus_outbox WHERE event_type = ? LIMIT 1`, event).Scan(&ever).Error; err != nil {
			t.Fatalf("查 %s 历史失败：%v", event, err)
		}
		if ever == 0 {
			never = append(never, event)
		}
	}
	if len(never) > 0 {
		sort.Strings(never)
		t.Errorf("以下目录项在 nexus_outbox 里**从未**出现过，用户勾了必然收不到：%v", never)
	}
	fmt.Fprintln(os.Stdout)
}
