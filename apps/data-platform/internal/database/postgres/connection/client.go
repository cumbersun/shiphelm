package connection

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"

	_ "github.com/lib/pq"
)

type Client struct {
	database *sql.DB
}

func Connect(ctx context.Context, cfg config.PostgresConfig) (*Client, error) {
	dsn := strings.TrimSpace(cfg.SourceDSN)
	if dsn == "" {
		return nil, fmt.Errorf("source PostgreSQL DSN is required")
	}
	lifetime, err := time.ParseDuration(cfg.ConnMaxLifetime)
	if err != nil || lifetime <= 0 {
		return nil, fmt.Errorf("source PostgreSQL connection lifetime is invalid: %q", cfg.ConnMaxLifetime)
	}
	database, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open source PostgreSQL: %w", err)
	}
	database.SetMaxOpenConns(cfg.MaxOpenConns)
	database.SetMaxIdleConns(cfg.MaxIdleConns)
	database.SetConnMaxLifetime(lifetime)

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := database.PingContext(pingCtx); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("ping source PostgreSQL: %w", err)
	}
	return &Client{database: database}, nil
}

func (c *Client) DB() *sql.DB {
	if c == nil {
		return nil
	}
	return c.database
}

func (c *Client) Close() error {
	if c == nil || c.database == nil {
		return nil
	}
	return c.database.Close()
}
