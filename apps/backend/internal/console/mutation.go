package console

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuthorizationLock serializes module writes with membership revocation in the same transaction.
const AuthorizationLock int64 = 11253001

func snapshot(m Member) Snapshot {
	return Snapshot{m.Role, m.Status, canonical(m.ModuleKeys), m.Version}
}
func (s *Store) writeTransaction(ctx context.Context, fn func(*Store) error) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", AuthorizationLock).Error; err != nil {
			return err
		}
		return fn(&Store{DB: tx})
	})
}
func (s *Store) adminCount(ctx context.Context) (int64, error) {
	var count int64
	err := s.DB.WithContext(ctx).Table("console_members m").Joins("JOIN users u ON u.id=m.user_id").Where("m.role='admin' AND m.status='active'").Where(availableSQL).Count(&count).Error
	return count, err
}
func (s *Store) Save(ctx context.Context, actorID, targetID string, in Mutation, create bool, requestID string) (Member, error) {
	var result Member
	err := s.writeTransaction(ctx, func(tx *Store) error {
		actor, err := tx.Authorize(ctx, actorID, true)
		if err != nil {
			return err
		}
		if err = in.Validate(); err != nil {
			return err
		}
		result, err = tx.change(ctx, targetID, in, create, &actor.User, "web", requestID, "")
		return err
	})
	return result, err
}
func (s *Store) Bootstrap(ctx context.Context, targetID string, recover bool, reason string) (Member, error) {
	var result Member
	if _, err := uuid.Parse(targetID); err != nil {
		return result, problem(400, "INVALID_ARGUMENT", "需要有效的用户 UUID")
	}
	err := s.writeTransaction(ctx, func(tx *Store) error {
		var count int64
		if err := tx.DB.Table("console_members").Count(&count).Error; err != nil {
			return err
		}
		source, action := "bootstrap", "console.bootstrap"
		create := true
		version := int64(0)
		if recover {
			if strings.TrimSpace(reason) == "" {
				return problem(400, "INVALID_ARGUMENT", "恢复必须提供原因")
			}
			admins, err := tx.adminCount(ctx)
			if err != nil {
				return err
			}
			if admins > 0 {
				return problem(409, "ADMIN_EXISTS", "仍有有效管理员，请通过后台维护")
			}
			m, err := tx.Member(ctx, targetID)
			if err == nil {
				create = false
				version = m.Version
			} else {
				var e *Error
				if !errors.As(err, &e) || e.Reason != "MEMBER_NOT_FOUND" {
					return err
				}
			}
			source, action = "recovery", "console.recovered"
		} else if count != 0 {
			return problem(409, "ALREADY_INITIALIZED", "后台已初始化，不可覆盖现有权限")
		}
		var err error
		result, err = tx.change(ctx, targetID, Mutation{Role: "admin", Status: "active", ExpectedVersion: version}, create, nil, source, "", action)
		if err == nil && recover {
			err = tx.DB.Exec("UPDATE console_audit_logs SET summary=? WHERE id=(SELECT id FROM console_audit_logs WHERE resource_id=? ORDER BY created_at DESC,id DESC LIMIT 1)", "受控恢复："+strings.TrimSpace(reason), targetID).Error
		}
		return err
	})
	return result, err
}
func (s *Store) change(ctx context.Context, id string, in Mutation, create bool, actor *User, source, requestID, forcedAction string) (Member, error) {
	var zero Member
	user, err := s.user(ctx, id)
	if err != nil {
		return zero, err
	}
	var old *Member
	if create {
		var count int64
		if err = s.DB.Table("console_members").Where("user_id=?", id).Count(&count).Error; err != nil {
			return zero, err
		}
		if count > 0 {
			return zero, problem(409, "MEMBER_EXISTS", "该用户已是后台成员，请编辑原记录")
		}
	} else {
		m, e := s.Member(ctx, id)
		if e != nil {
			return zero, e
		}
		old = &m
		if in.ExpectedVersion != m.Version {
			return zero, problem(409, "VERSION_CONFLICT", "权限已被修改，请刷新后核对")
		}
	}
	if !user.AccountAvailable && (create || in.Status != "disabled") {
		return zero, problem(409, "USER_UNAVAILABLE", "账号不可用，只允许撤销后台访问")
	}
	if old != nil && old.AccountAvailable && old.Role == "admin" && old.Status == "active" && (in.Role != "admin" || in.Status != "active") {
		count, e := s.adminCount(ctx)
		if e != nil {
			return zero, e
		}
		if count <= 1 {
			return zero, problem(409, "LAST_ADMIN_REQUIRED", "不能撤销最后一位有效后台管理员")
		}
	}
	keys := canonical(in.ModuleKeys)
	if old != nil && old.Role == in.Role && old.Status == in.Status && reflect.DeepEqual(canonical(old.ModuleKeys), keys) {
		return *old, nil
	}
	now := time.Now().UTC()
	version := int64(1)
	var actorID *string
	actorLabel := "受控初始化"
	if actor != nil {
		actorID = &actor.ID
		actorLabel = actor.Name
	}
	if source == "recovery" {
		actorLabel = "受控恢复"
	}
	if create {
		err = s.DB.Exec("INSERT INTO console_members(user_id,role,status,version,created_at,updated_at,created_by,updated_by) VALUES(?,?,?,1,?,?,?,?)", id, in.Role, in.Status, now, now, actorID, actorID).Error
	} else {
		version = old.Version + 1
		err = s.DB.Exec("UPDATE console_members SET role=?,status=?,version=?,updated_at=?,updated_by=? WHERE user_id=?", in.Role, in.Status, version, now, actorID, id).Error
	}
	if err != nil {
		return zero, err
	}
	if err = s.DB.Exec("DELETE FROM console_member_modules WHERE user_id=?", id).Error; err != nil {
		return zero, err
	}
	for _, key := range keys {
		if err = s.DB.Exec("INSERT INTO console_member_modules(user_id,module_key,created_by) VALUES(?,?,?)", id, key, actorID).Error; err != nil {
			return zero, err
		}
	}
	action := "member.created"
	if old != nil {
		action = "member.updated"
		if old.Status != in.Status {
			if in.Status == "disabled" {
				action = "member.disabled"
			} else {
				action = "member.enabled"
			}
		}
	}
	if forcedAction != "" {
		action = forcedAction
	}
	var before any
	if old != nil {
		b, _ := json.Marshal(snapshot(*old))
		before = string(b)
	}
	after, _ := json.Marshal(Snapshot{in.Role, in.Status, keys, version})
	err = s.DB.Exec(`INSERT INTO console_audit_logs(id,operation_id,module_key,action,resource_type,resource_id,actor_id,actor_label,target_label,source,before_state,after_state,request_id,summary,created_at)
        VALUES(?,?,'access',?,'member',?,?,?,?,?,?::jsonb,?::jsonb,?,?,?)`, uuid.NewString(), uuid.NewString(), action, id, actorID, actorLabel, user.Name, source, before, string(after), requestID, actionLabel(action), now).Error
	if err != nil {
		return zero, err
	}
	return s.Member(ctx, id)
}
func actionLabel(action string) string {
	labels := map[string]string{"announcement.create": "创建公告草稿", "announcement.update": "保存公告草稿", "announcement.delete": "删除公告草稿", "announcement.publish": "发布公告", "announcement.copy": "复制公告", "announcement.withdraw": "撤回公告", "announcement.stop-banner": "停止横幅", "member.created": "添加后台成员", "member.updated": "调整后台权限", "member.disabled": "撤销后台访问", "member.enabled": "恢复后台访问", "console.bootstrap": "初始化后台管理员", "console.recovered": "恢复后台管理员"}
	return labels[action]
}
