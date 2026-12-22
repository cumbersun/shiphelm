package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/builder"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/core/stringx"
)

var (
	gatewayConfigsFieldNames          = builder.RawFieldNames(&GatewayConfigs{}, true)
	gatewayConfigsRows                = strings.Join(gatewayConfigsFieldNames, ",")
	gatewayConfigsRowsExpectAutoSet   = strings.Join(stringx.Remove(gatewayConfigsFieldNames, "create_at", "create_time", "created_at", "update_at", "update_time", "updated_at"), ",")
	gatewayConfigsRowsWithPlaceHolder = builder.PostgreSqlJoin(stringx.Remove(gatewayConfigsFieldNames, "id", "create_at", "create_time", "created_at", "update_at", "update_time", "updated_at"))
)

type (
	GatewayConfigsModel interface {
		Insert(ctx context.Context, data *GatewayConfigs) (sql.Result, error)
		FindOne(ctx context.Context, id string) (*GatewayConfigs, error)
		FindOneByUserID(ctx context.Context, userID string) (*GatewayConfigs, error)
		Update(ctx context.Context, data *GatewayConfigs) error
		Delete(ctx context.Context, id string) error
		Upsert(ctx context.Context, data *GatewayConfigs) error
	}

	defaultGatewayConfigsModel struct {
		conn  sqlx.SqlConn
		table string
	}

	GatewayConfigs struct {
		Id         string    `db:"id"`
		UserId     string    `db:"user_id"`
		GatewayUrl string    `db:"gateway_url"`
		Enabled    bool      `db:"enabled"`
		CreatedAt  time.Time `db:"created_at"`
		UpdatedAt  time.Time `db:"updated_at"`
	}
)

func NewGatewayConfigsModel(conn sqlx.SqlConn) GatewayConfigsModel {
	return &defaultGatewayConfigsModel{
		conn:  conn,
		table: `"public"."gateway_configs"`,
	}
}

func (m *defaultGatewayConfigsModel) Delete(ctx context.Context, id string) error {
	query := fmt.Sprintf("delete from %s where id = $1", m.table)
	_, err := m.conn.ExecCtx(ctx, query, id)
	return err
}

func (m *defaultGatewayConfigsModel) FindOne(ctx context.Context, id string) (*GatewayConfigs, error) {
	query := fmt.Sprintf("select %s from %s where id = $1 limit 1", gatewayConfigsRows, m.table)
	var resp GatewayConfigs
	err := m.conn.QueryRowCtx(ctx, &resp, query, id)
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *defaultGatewayConfigsModel) FindOneByUserID(ctx context.Context, userID string) (*GatewayConfigs, error) {
	query := fmt.Sprintf("select %s from %s where user_id = $1 limit 1", gatewayConfigsRows, m.table)
	var resp GatewayConfigs
	err := m.conn.QueryRowCtx(ctx, &resp, query, userID)
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *defaultGatewayConfigsModel) Insert(ctx context.Context, data *GatewayConfigs) (sql.Result, error) {
	query := fmt.Sprintf("insert into %s (%s) values ($1, $2, $3, $4, $5, $6)", m.table, gatewayConfigsRowsExpectAutoSet)
	ret, err := m.conn.ExecCtx(ctx, query, data.Id, data.UserId, data.GatewayUrl, data.Enabled, data.CreatedAt, data.UpdatedAt)
	return ret, err
}

func (m *defaultGatewayConfigsModel) Update(ctx context.Context, newData *GatewayConfigs) error {
	query := fmt.Sprintf("update %s set %s where id = $1", m.table, gatewayConfigsRowsWithPlaceHolder)
	_, err := m.conn.ExecCtx(ctx, query, newData.Id, newData.UserId, newData.GatewayUrl, newData.Enabled, newData.CreatedAt, newData.UpdatedAt)
	return err
}

func (m *defaultGatewayConfigsModel) Upsert(ctx context.Context, data *GatewayConfigs) error {
	query := fmt.Sprintf(
		"insert into %s (id, user_id, gateway_url, enabled, created_at, updated_at) values ($1, $2, $3, $4, $5, $6) "+
			"on conflict (user_id) do update set gateway_url = excluded.gateway_url, enabled = excluded.enabled, updated_at = excluded.updated_at",
		m.table,
	)
	_, err := m.conn.ExecCtx(ctx, query, data.Id, data.UserId, data.GatewayUrl, data.Enabled, data.CreatedAt, data.UpdatedAt)
	return err
}
