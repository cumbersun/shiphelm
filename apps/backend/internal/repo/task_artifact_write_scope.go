package repo

import (
	"context"
	"errors"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

// TaskArtifactWriteScope is an in-process authorization boundary. It is never
// decoded from requests or serialized into an artifact/webhook payload.
type TaskArtifactWriteScope struct {
	Authorize   func(context.Context, storex.Session) error
	BindCreated func(context.Context, storex.Session, string) error
}
type taskArtifactWriteScopeKey struct{}

func WithTaskArtifactWriteScope(ctx context.Context, scope TaskArtifactWriteScope) context.Context {
	return context.WithValue(ctx, taskArtifactWriteScopeKey{}, scope)
}
func CheckTaskArtifactWriteScope(ctx context.Context, session storex.Session) error {
	scope, ok := ctx.Value(taskArtifactWriteScopeKey{}).(TaskArtifactWriteScope)
	if !ok {
		return nil
	}
	if scope.Authorize == nil {
		return errors.New("artifact write scope authorization missing")
	}
	return scope.Authorize(ctx, session)
}
func BindTaskArtifactWriteScope(ctx context.Context, session storex.Session, id string) error {
	scope, ok := ctx.Value(taskArtifactWriteScopeKey{}).(TaskArtifactWriteScope)
	if !ok || scope.BindCreated == nil {
		return nil
	}
	return scope.BindCreated(ctx, session, id)
}
