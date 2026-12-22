package model

import (
	"context"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AuditRulesModel = (*customAuditRulesModel)(nil)

type (
	AuditRulesModel interface {
		auditRulesModel
		FindByMethodPath(ctx context.Context, method, path string) (*AuditRules, error)
		FindAllEnabled(ctx context.Context) ([]*AuditRules, error)
	}

	customAuditRulesModel struct {
		*defaultAuditRulesModel
	}
)

func NewAuditRulesModel(conn sqlx.SqlConn) AuditRulesModel {
	return &customAuditRulesModel{
		defaultAuditRulesModel: newAuditRulesModel(conn),
	}
}

// FindByMethodPath 根据 HTTP 方法和路径匹配审计规则（支持通配符 :param）
func (m *customAuditRulesModel) FindByMethodPath(ctx context.Context, method, path string) (*AuditRules, error) {
	rules, err := m.FindAll(ctx)
	if err != nil {
		return nil, err
	}
	for _, rule := range rules {
		if rule.Method != method || !rule.Enabled {
			continue
		}
		if matchPath(rule.PathPattern, path) {
			return rule, nil
		}
	}
	return nil, nil
}

// matchPath 将路径模式中的 :param 视为通配符进行匹配
func matchPath(pattern, path string) bool {
	patternParts := strings.Split(pattern, "/")
	pathParts := strings.Split(path, "/")
	if len(patternParts) != len(pathParts) {
		return false
	}
	for i := range patternParts {
		if strings.HasPrefix(patternParts[i], ":") {
			continue
		}
		if patternParts[i] != pathParts[i] {
			return false
		}
	}
	return true
}

// FindAllEnabled 获取所有启用的规则
func (m *customAuditRulesModel) FindAllEnabled(ctx context.Context) ([]*AuditRules, error) {
	rules, err := m.FindAll(ctx)
	if err != nil {
		return nil, err
	}
	var enabled []*AuditRules
	for _, r := range rules {
		if r.Enabled {
			enabled = append(enabled, r)
		}
	}
	return enabled, nil
}
