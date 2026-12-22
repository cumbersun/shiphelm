// Package sqladapter 将 *sql.DB 转为 goctl 生成 Model 所需的连接类型（go-zero 的 SqlConn），
// 与 GORM 共用同一连接池。业务与 svc 包不直接依赖 github.com/zeromicro/go-zero/core/stores/sqlx。
package sqladapter

import (
	"context"
	"database/sql"

	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
)

// ModelConn 为 goctl New*Model(conn) 所需的连接抽象（底层为 go-zero SqlConn）。
type ModelConn = gosql.SqlConn

// ModelSession is the existing transaction boundary shared with repositories.
type ModelSession = gosql.Session

func ModelSessionFromTx(tx *sql.Tx) ModelSession { return gosql.NewSessionFromTx(tx) }

// ModelConnFromDB 使用已有 *sql.DB（例如 GORM 的底层池）构建 ModelConn。
func ModelConnFromDB(db *sql.DB) ModelConn {
	return gosql.NewSqlConnFromDB(db)
}

func ModelConnFromTransaction(tx *sql.Tx) ModelConn {
	return sharedTransactionConn{SqlConn: gosql.NewSqlConnFromSession(gosql.NewSessionFromTx(tx))}
}

// Repository-local transactions participate in the caller's atomic mutation.
// Only the outer owner commits or rolls back; callback errors must propagate.
type sharedTransactionConn struct{ gosql.SqlConn }

func (c sharedTransactionConn) TransactCtx(ctx context.Context, fn func(context.Context, gosql.Session) error) error {
	return fn(ctx, c.SqlConn)
}

func (c sharedTransactionConn) Transact(fn func(gosql.Session) error) error {
	return fn(c.SqlConn)
}
