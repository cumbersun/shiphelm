package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
)

// 36 个可订阅事件逐个打到一个自建接收端（连库、外部接收端，默认跳过）。
//
// 为什么要有它：单测只能证明"某个构造出来的信封长得对"，证明不了
// "36 种真实事件经过 增强 → 组包 → 签名 → HTTP 发送 → 对方验签 这条链后每一种都合理"。
// 2026-09-15 前所有验证都只覆盖 bug.* 三种，其余 33 种从没被人看过一眼。
//
// 用法：
//
//	WEBHOOK_E2E_DSN='host=… user=… password=… dbname=… sslmode=disable' \
//	WEBHOOK_E2E_RECEIVER=http://127.0.0.1:18080/hook \
//	WEBHOOK_E2E_SECRET=… WEBHOOK_E2E_REPORT=/tmp/report.json \
//	go test ./internal/logic/ -run TestWebhookCatalogEndToEnd -count=1 -v
//
// 每种事件取 nexus_outbox 里最新一条真实行，走与扇出/投递完全相同的函数，
// 分别以 custom 与 lark-bot 两种格式发出。接收端要按 X-Codrive-Timestamp + "." + body 验签。
func TestWebhookCatalogEndToEnd(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("WEBHOOK_E2E_DSN"))
	receiver := strings.TrimSpace(os.Getenv("WEBHOOK_E2E_RECEIVER"))
	if dsn == "" || receiver == "" {
		t.Skip("WEBHOOK_E2E_DSN / WEBHOOK_E2E_RECEIVER 未设置，跳过")
	}
	secret := strings.TrimSpace(os.Getenv("WEBHOOK_E2E_SECRET"))
	t.Setenv("WEBHOOK_E2E_SECRET_RESOLVED", secret)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("连库失败：%v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	// 自证连对了库：不是随便一个库都有 nexus_outbox。
	var outboxCount int64
	if err := db.Table("nexus_outbox").Count(&outboxCount).Error; err != nil || outboxCount == 0 {
		t.Fatalf("nexus_outbox 读不到（err=%v count=%d），环境不对", err, outboxCount)
	}

	svcCtx := &svc.ServiceContext{
		Config:      config.Config{Auth: config.AuthConfig{DisableMiddleware: true}},
		WebhookRepo: repo.NewWebhookRepository(db),
		DefaultDB:   db,
	}
	svcCtx.Config.Webhook.UserSubscriptions.WebBaseURL = "https://gate-codriver-test.gatexsecurity.com"
	conn := sqladapter.ModelConnFromDB(sqlDB)
	svcCtx.ModelStores = svc.ModelStores{
		UsersModel:            model.NewUsersModel(conn),
		WorkItemsModel:        model.NewWorkItemsModel(conn),
		RequirementNodesModel: model.NewRequirementNodesModel(conn),
		RequirementTasksModel: model.NewRequirementTasksModel(conn),
	}
	webhook.SetStatusLabeler(WebhookStatusLabel)
	webhook.SetLarkWebBaseURL(svcCtx.Config.Webhook.UserSubscriptions.WebBaseURL)
	logic := NewWebhookLogic(context.Background(), svcCtx)

	type result struct {
		Event       string            `json:"event"`
		OutboxID    int64             `json:"outbox_id"`
		OccurredAt  string            `json:"occurred_at"`
		ObjectType  string            `json:"object_type"`
		ObjectID    string            `json:"object_id"`
		Object      map[string]any    `json:"object"`
		ActorName   string            `json:"actor_name"`
		ChangeKeys  []string          `json:"change_keys"`
		ChangeLines []string          `json:"change_lines"`
		PayloadKeys int               `json:"payload_keys"`
		LinkKeys    []string          `json:"link_keys"`
		Delivery    map[string]string `json:"delivery"` // preset → 结果
		BodyBytes   map[string]int    `json:"body_bytes"`
		Note        string            `json:"note,omitempty"`
	}
	results := make([]result, 0, 36)

	for _, eventType := range webhook.SupportedEventTypes() {
		var rows []repo.NexusOutboxRow
		err := db.Table("nexus_outbox").
			Select("id, event_id, event_type, aggregate_type, aggregate_id, object_type, object_id, aggregate_version, scope_type, scope_id, payload, payload_hash, trace_id, correlation_id, occurred_at, created_at").
			Where("event_type = ?", eventType).Order("id DESC").Limit(1).Find(&rows).Error
		if err != nil {
			t.Fatalf("%s: 读 outbox 失败：%v", eventType, err)
		}
		r := result{Event: eventType, Delivery: map[string]string{}, BodyBytes: map[string]int{}}
		if len(rows) == 0 {
			r.Note = "库里没有这种事件的样本"
			results = append(results, r)
			continue
		}
		row := rows[0]
		r.OutboxID = row.ID
		r.ObjectType, r.ObjectID = fanoutObjectOf(row)

		enriched, changes := logic.enrichUserFanoutEnvelopeWithChanges(row)
		var envelope webhook.CodriveEnvelope
		if err := json.Unmarshal(enriched, &envelope); err != nil {
			t.Fatalf("%s: 增强后的信封解不开：%v", eventType, err)
		}
		r.OccurredAt = envelope.OccurredAt
		r.Object = envelope.Object
		r.ActorName, _ = envelope.Actor["name"].(string)
		for k := range changes {
			r.ChangeKeys = append(r.ChangeKeys, k)
		}
		sort.Strings(r.ChangeKeys)
		r.ChangeLines = envelope.ChangeLines
		r.PayloadKeys = len(envelope.Payload)
		// 每种事件都必须能让人认出"是哪一条"：编号或标题至少有一个。
		// material_link_changed 的快照只有 {status}，连 links 都没有——源头就没给，记在报告里不在这里假装修好。
		if envelope.Object["no"] == nil && envelope.Object["title"] == nil && eventType != "requirement.material_link_changed" {
			t.Errorf("%s: object 里既没有 no 也没有 title，接收方认不出是哪一条", eventType)
		}
		if status, _ := envelope.Object["status"].(string); status != "" && envelope.Object["status_label"] == nil {
			// project 不在名单里：库里 status 有 approved/planning/executing/TODO/pending_closure/DOING/pending_approval
			// 七种写法，平台自己的枚举只认 planning/in_progress/completed——没有单一真源，这里不编中文。
			switch r.ObjectType {
			case "requirement", "bug", "work_item", "task", "node":
				t.Errorf("%s: status=%q 没翻成中文", eventType, status)
			}
		}
		for _, line := range envelope.ChangeLines {
			if strings.HasSuffix(line, "→ ") || strings.HasSuffix(line, "→") {
				t.Errorf("%s: 变更行以空值结尾：%q", eventType, line)
			}
		}
		for k := range envelope.Links {
			r.LinkKeys = append(r.LinkKeys, k)
		}
		sort.Strings(r.LinkKeys)

		for _, preset := range []string{repo.WebhookPresetCustom, webhook.PresetLarkBot} {
			body, err := webhook.MarshalDeliveryBody(preset, envelope, nil)
			if err != nil {
				r.Delivery[preset] = "组包失败：" + err.Error()
				continue
			}
			r.BodyBytes[preset] = len(body)
			rec := repo.WebhookSubscriptionRecord{
				ID: "e2e-" + preset, URL: receiver + "?preset=" + preset, Method: http.MethodPost,
				Preset: preset, SecretRef: "env:WEBHOOK_E2E_SECRET_RESOLVED", TimeoutSeconds: 10,
			}
			outcome := logic.sendWebhook(rec, envelope.EventID, eventType, row.TraceID, fmt.Sprintf("e2e-%d-%s", row.ID, preset), body)
			r.Delivery[preset] = fmt.Sprintf("http=%d accepted=%v confirmed=%v retryable=%v err=%q",
				outcome.StatusCode, outcome.Accepted, outcome.Confirmed, outcome.Retryable, outcome.ErrorMessage)
			if !outcome.Accepted {
				t.Errorf("%s/%s 未被接收端接受：%s", eventType, preset, r.Delivery[preset])
			}
		}
		results = append(results, r)
		time.Sleep(20 * time.Millisecond)
	}

	if path := strings.TrimSpace(os.Getenv("WEBHOOK_E2E_REPORT")); path != "" {
		raw, _ := json.MarshalIndent(results, "", "  ")
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatalf("写报告失败：%v", err)
		}
		t.Logf("报告已写到 %s（%d 种事件）", path, len(results))
	}
}
