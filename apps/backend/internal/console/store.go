package console

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

type Store struct{ DB *gorm.DB }

// Account status follows the existing auth store: ACTIVE and legacy empty status.
const availableSQL = "u.deleted_at IS NULL AND (u.status = 'ACTIVE' OR u.status = '')"
const userColumns = "u.id, u.username AS name, u.user_key AS account_label, COALESCE(u.avatar_url,'') AS avatar_url, (" + availableSQL + ") AS account_available"

func (s *Store) user(ctx context.Context, id string) (User, error) {
	var u User
	err := s.DB.WithContext(ctx).Table("users u").Select(userColumns).Where("u.id = ?", id).Take(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return u, problem(404, "USER_NOT_FOUND", "用户不存在")
	}
	return u, err
}
func (s *Store) Member(ctx context.Context, id string) (Member, error) {
	var m Member
	err := s.DB.WithContext(ctx).Table("console_members").Where("user_id = ?", id).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return m, problem(404, "MEMBER_NOT_FOUND", "后台成员不存在")
	}
	if err != nil {
		return m, err
	}
	m.User, err = s.user(ctx, id)
	if err != nil {
		return m, err
	}
	m.AccountAvailable = m.User.AccountAvailable
	m.ModuleKeys = []string{}
	err = s.DB.WithContext(ctx).Table("console_member_modules").Where("user_id = ?", id).Order("module_key").Pluck("module_key", &m.ModuleKeys).Error
	return m, err
}
func (s *Store) Authorize(ctx context.Context, id string, admin bool) (Member, error) {
	m, err := s.Member(ctx, id)
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Status == 404 {
			return m, problem(403, "CONSOLE_ACCESS_DENIED", "当前账号未获后台访问权限")
		}
		return m, err
	}
	if !m.AccountAvailable || m.Status != "active" {
		return m, problem(403, "CONSOLE_ACCESS_DENIED", "当前账号未获后台访问权限")
	}
	if admin && m.Role != "admin" {
		return m, problem(403, "ADMIN_REQUIRED", "仅后台管理员可以访问")
	}
	return m, nil
}
func (s *Store) Current(ctx context.Context, id string) (Me, error) {
	m, err := s.Authorize(ctx, id, false)
	if err != nil {
		return Me{}, err
	}
	return Me{m.User, m.Role, EffectiveModules(m.Role, m.ModuleKeys), m.Version}, nil
}
func (s *Store) SearchUsers(ctx context.Context, f Filters) (Page[User], error) {
	p := Page[User]{Items: []User{}, Page: f.Page, PageSize: f.PageSize}
	if f.Q == "" {
		return p, nil
	}
	q := s.DB.WithContext(ctx).Table("users u").Where(availableSQL).Where("u.username ILIKE ? OR u.user_key ILIKE ?", "%"+f.Q+"%", "%"+f.Q+"%")
	if err := q.Count(&p.Total).Error; err != nil {
		return p, err
	}
	err := q.Select(userColumns + ", COALESCE(m.status,'') AS membership_status").Joins("LEFT JOIN console_members m ON m.user_id=u.id").Order("u.username,u.id").Limit(f.PageSize).Offset((f.Page - 1) * f.PageSize).Scan(&p.Items).Error
	return p, err
}
func (s *Store) Members(ctx context.Context, f Filters) (Page[Member], error) {
	p := Page[Member]{Items: []Member{}, Page: f.Page, PageSize: f.PageSize}
	q := s.DB.WithContext(ctx).Table("console_members m").Joins("JOIN users u ON u.id=m.user_id")
	if f.Q != "" {
		q = q.Where("u.username ILIKE ? OR u.user_key ILIKE ?", "%"+f.Q+"%", "%"+f.Q+"%")
	}
	if f.Role != "" {
		q = q.Where("m.role = ?", f.Role)
	}
	if f.Status != "" {
		q = q.Where("m.status = ?", f.Status)
	}
	if err := q.Count(&p.Total).Error; err != nil {
		return p, err
	}
	var ids []string
	if err := q.Order("m.updated_at DESC,m.user_id").Limit(f.PageSize).Offset((f.Page-1)*f.PageSize).Pluck("m.user_id", &ids).Error; err != nil {
		return p, err
	}
	for _, id := range ids {
		m, err := s.Member(ctx, id)
		if err != nil {
			return p, err
		}
		p.Items = append(p.Items, m)
	}
	authors := make([]*RecordAuthors, len(p.Items))
	for i := range p.Items {
		authors[i] = &p.Items[i].RecordAuthors
	}
	return p, LoadRecordAuthors(ctx, s.DB, authors)
}

// AuthorizeModule is the shared guard for future module endpoints; no placeholder APIs are exposed.
func (s *Store) AuthorizeModule(ctx context.Context, id, key string) error {
	known := false
	for _, module := range moduleKeys {
		if module == key {
			known = true
		}
	}
	if !known {
		return problem(400, "UNKNOWN_MODULE", "未知业务模块")
	}
	member, err := s.Authorize(ctx, id, false)
	if err != nil {
		return err
	}
	for _, module := range EffectiveModules(member.Role, member.ModuleKeys) {
		if module == key {
			return nil
		}
	}
	return problem(403, "MODULE_FORBIDDEN", "未获该业务模块权限")
}
