package app

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"

	mongoconnection "gateai_aicp/apps/data-platform/internal/database/mongodb/connection"
	postgresconnection "gateai_aicp/apps/data-platform/internal/database/postgres/connection"
	"gateai_aicp/apps/data-platform/internal/platform/observability"
)

// Dependencies is the shared runtime dependency container. Data-source clients
// remain opt-in until the corresponding worker is wired into the application.
type Dependencies struct {
	TaskEngineRedis redis.UniversalClient
	Metrics         *observability.Metrics
	Postgres        *postgresconnection.Client
	MongoDB         *mongoconnection.Client
}

func (d *Dependencies) Close(ctx context.Context) error {
	if d == nil {
		return nil
	}
	var closeErr error
	if d.TaskEngineRedis != nil {
		closeErr = errors.Join(closeErr, d.TaskEngineRedis.Close())
		d.TaskEngineRedis = nil
	}
	if d.MongoDB != nil {
		closeErr = errors.Join(closeErr, d.MongoDB.Close(ctx))
		d.MongoDB = nil
	}
	if d.Postgres != nil {
		closeErr = errors.Join(closeErr, d.Postgres.Close())
		d.Postgres = nil
	}
	return closeErr
}
