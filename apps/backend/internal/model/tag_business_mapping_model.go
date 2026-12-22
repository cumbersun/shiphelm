package model

import (
	"context"
	"github.com/lib/pq"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// TagBusinessMapping 对应表 tag_business_mapping（标签→业务线自动映射）。
type TagBusinessMapping struct {
	Id         int64  `db:"id"`
	TagId      string `db:"tag_id"`
	BusinessId string `db:"business_id"`
}

// TagBusinessMappingModel 提供标签到业务线的映射查询。
type TagBusinessMappingModel interface {
	// GetBusinessIDsByTagIDs 根据标签 ID 列表获取所有映射的业务线 ID（去重）。
	GetBusinessIDsByTagIDs(ctx context.Context, tagIDs []string) ([]string, error)
}

type defaultTagBusinessMappingModel struct {
	conn  sqlx.SqlConn
	table string
}

func NewTagBusinessMappingModel(conn sqlx.SqlConn) TagBusinessMappingModel {
	return &defaultTagBusinessMappingModel{
		conn:  conn,
		table: `"public"."tag_business_mapping"`,
	}
}

func (m *defaultTagBusinessMappingModel) GetBusinessIDsByTagIDs(ctx context.Context, tagIDs []string) ([]string, error) {
	if len(tagIDs) == 0 {
		return []string{}, nil
	}
	// 过滤空值
	validIDs := make([]string, 0, len(tagIDs))
	for _, id := range tagIDs {
		if id = strings.TrimSpace(id); id != "" {
			validIDs = append(validIDs, id)
		}
	}
	if len(validIDs) == 0 {
		return []string{}, nil
	}

	query := `SELECT DISTINCT business_id FROM ` + m.table + ` WHERE tag_id = ANY($1)`
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, pq.Array(validIDs)); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}
