// @description Atomic lifecycle mutations, replay-safe operation records and same-transaction audit.
package announcements

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/console"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"reflect"
	"time"
)

type operation struct {
	OperationID                              string `gorm:"primaryKey"`
	ActorID, Action, ResourceID, PayloadHash string
	Result                                   Announcement `gorm:"serializer:json;type:jsonb"`
	CreatedAt                                time.Time
}

func (operation) TableName() string { return "console_announcement_operations" }
func (s *Store) Mutate(ctx context.Context, actor, id, action string, in Mutation, requestID string) (Announcement, error) {
	var result Announcement
	if _, e := uuid.Parse(in.OperationID); e != nil {
		return result, problem(400, "INVALID_ARGUMENT", "缺少有效操作标识")
	}
	b, _ := json.Marshal(in)
	hash := sha256.Sum256(b)
	digest := hex.EncodeToString(hash[:])
	err := s.transaction(ctx, actor, func(tx *Store) error {
		var op operation
		e := tx.DB.Where("operation_id=?", in.OperationID).Take(&op).Error
		if e == nil {
			if op.ActorID != actor || op.Action != action || op.ResourceID != id || op.PayloadHash != digest {
				return problem(409, "IDEMPOTENCY_CONFLICT", "操作标识已用于其他请求")
			}
			result = op.Result
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		var before *Announcement
		now := time.Now().UTC()
		if action != "create" {
			a, e := tx.locked(ctx, id)
			if e != nil {
				return e
			}
			before = &a
			result = a
			if action != "copy" && a.Version != in.ExpectedVersion {
				return problem(409, "VERSION_CONFLICT", "公告已被修改，请刷新核对")
			}
		}
		switch action {
		case "create", "copy":
			c := in.Content
			if action == "copy" {
				c = result.Content
				c.BannerEnabled = false
				c.BannerExpiresAt = nil
				c.BannerText = ""
			}
			c, e = Normalize(c, false, now)
			if e != nil {
				return e
			}
			result = Announcement{ID: uuid.NewString(), Content: c, Status: "draft", Version: 1, RecordAuthors: console.RecordAuthors{CreatedBy: actor, UpdatedBy: actor}, CreatedAt: now, UpdatedAt: now}
			if e = tx.DB.Create(&result).Error; e != nil {
				return e
			}
		case "update", "delete":
			if result.Status != "draft" {
				return problem(409, "INVALID_STATE", "已发布内容不可编辑，请复制为新草稿")
			}
			if action == "update" {
				result.Content, e = Normalize(in.Content, false, now)
				if e != nil {
					return e
				}
				previous, _ := Normalize(before.Content, false, now)
				if reflect.DeepEqual(result.Content, previous) {
					return tx.DB.Create(&operation{OperationID: in.OperationID, ActorID: actor, Action: action, ResourceID: id, PayloadHash: digest, Result: result, CreatedAt: now}).Error
				}
			} else {
				result.DeletedAt = &now
			}
		case "publish":
			if result.Status != "draft" {
				return problem(409, "INVALID_STATE", "仅草稿可以发布")
			}
			p, e := tx.preview(ctx, actor, id, in.PreviewToken)
			if e != nil {
				return e
			}
			if p.Version != result.Version {
				return problem(409, "VERSION_CONFLICT", "发布预览对应的草稿已改变")
			}
			c, e := Normalize(result.Content, true, now)
			if e != nil {
				return e
			}
			if !reflect.DeepEqual(c, p.Content) {
				return problem(409, "VERSION_CONFLICT", "内容已改变，请重新核对")
			}
			ids, e := tx.audience(ctx, c)
			if e != nil {
				return e
			}
			if !reflect.DeepEqual(ids, p.RecipientIDs) {
				return problem(409, "AUDIENCE_CHANGED", "接收范围已变化，请重新核对")
			}
			result.Content = c
			result.Status = "published"
			result.PublishedAt = &now
			result.SourceVersion = now.UnixMilli()
			result.ContentRevision = 1
			result.RecipientCount = len(ids)
			// One INSERT SELECT, no per-user network writes or Mongo dependency inside publication.
			idsJSON, _ := json.Marshal(ids)
			if e = tx.DB.Exec(`INSERT INTO console_announcement_recipients(announcement_id,user_id,published_at) SELECT ?,value::uuid,? FROM jsonb_array_elements_text(?::jsonb)`, id, now, string(idsJSON)).Error; e != nil {
				return e
			}
		case "stop-banner":
			if result.Status != "published" || !result.BannerEnabled || result.BannerStoppedAt != nil {
				return problem(409, "INVALID_STATE", "公告没有可停止的横幅")
			}
			result.BannerStoppedAt = &now
		case "withdraw":
			if result.Status != "published" {
				return problem(409, "INVALID_STATE", "仅已发布公告可撤回")
			}
			result.Status = "withdrawn"
			result.WithdrawnAt = &now
			result.ContentRevision++
		default:
			return problem(400, "INVALID_ARGUMENT", "未知操作")
		}
		if action != "create" && action != "copy" {
			result.Version++
			result.UpdatedBy = actor
			result.UpdatedAt = now
			if e = tx.DB.Save(&result).Error; e != nil {
				return e
			}
		}
		if e = tx.audit(ctx, actor, action, in.OperationID, requestID, before, result); e != nil {
			return e
		}
		return tx.DB.Create(&operation{OperationID: in.OperationID, ActorID: actor, Action: action, ResourceID: id, PayloadHash: digest, Result: result, CreatedAt: now}).Error
	})
	return result, err
}

// Audit snapshots intentionally exclude full body and recipient identities; original content stays in the protected detail.
func auditSnapshot(a Announcement) map[string]any {
	content, _ := json.Marshal(a.Content)
	digest := sha256.Sum256(content)
	return map[string]any{"contentHash": hex.EncodeToString(digest[:]), "contentRevision": a.ContentRevision, "title": a.Title, "type": a.Type, "status": a.Status, "version": a.Version, "audienceMode": a.AudienceMode, "recipientCount": a.RecipientCount, "bannerEnabled": a.BannerEnabled, "bannerExpiresAt": a.BannerExpiresAt, "bannerStoppedAt": a.BannerStoppedAt, "publishedAt": a.PublishedAt, "withdrawnAt": a.WithdrawnAt}
}
func (s *Store) audit(ctx context.Context, actor, action, op, requestID string, before *Announcement, after Announcement) error {
	m, e := (&console.Store{DB: s.DB}).Authorize(ctx, actor, false)
	if e != nil {
		return e
	}
	var b any
	if before != nil {
		raw, _ := json.Marshal(auditSnapshot(*before))
		b = string(raw)
	}
	raw, _ := json.Marshal(auditSnapshot(after))
	return s.DB.Exec(`INSERT INTO console_audit_logs(id,operation_id,module_key,action,resource_type,resource_id,actor_id,actor_label,target_label,source,before_state,after_state,request_id,summary,created_at) VALUES(?,?,'announcements',?,'announcement',?,?,?,?,'web',?::jsonb,?::jsonb,?,?,?)`, uuid.NewString(), op, "announcement."+action, after.ID, actor, m.User.Name, after.Title, b, string(raw), requestID, map[string]string{"create": "创建公告草稿", "update": "保存公告草稿", "delete": "删除公告草稿", "publish": "发布公告", "copy": "复制公告", "withdraw": "撤回公告", "stop-banner": "停止横幅"}[action], time.Now().UTC()).Error
}
