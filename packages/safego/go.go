package safego

import (
	"context"
)

// Go 封装了 TryRecover 的启动 Goroutine 的函数
// handlers 会在 recover 后逐一调用
func Go(f func(), handlers ...RecoverHandler) {
	go func() {
		defer TryRecover(handlers...)
		f()
	}()
}

// GoWithContext 封装了 TryRecoverWithContext 的启动 Goroutine 的函数
// 可传入 context 来携带一些上下文信息 (或许日志会输出)
// handlers 会在 recover 后逐一调用
func GoWithContext(ctx context.Context, f func(), handlers ...RecoverHandler) {
	go func() {
		defer TryRecoverWithContext(ctx, handlers...)
		f()
	}()
}
