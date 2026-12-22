package larknotify

import (
	"context"
	"strings"
)

// HeaderLifecycleDemoUserID 与生命周期接口当前使用的操作人请求头一致。
const HeaderLifecycleDemoUserID = "x-user-id"

type lifecycleDemoUserIDKey struct{}

// ContextWithLifecycleDemoUserID 将操作人用户 id 写入 ctx，供 SendLifecyclePushAsync 在异步协程内解析 Lark「操作人」行。
func ContextWithLifecycleDemoUserID(ctx context.Context, userID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, lifecycleDemoUserIDKey{}, strings.TrimSpace(userID))
}

func operatorUserIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(lifecycleDemoUserIDKey{}).(string)
	return strings.TrimSpace(v)
}

// LifecycleDemoUserIDFromContext returns the lifecycle operator user id stored in context.
func LifecycleDemoUserIDFromContext(ctx context.Context) string {
	return operatorUserIDFromContext(ctx)
}
