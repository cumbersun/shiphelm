package safego

import (
	"context"
	"log/slog"
	"strings"
)

// RecoverHandler recover 之后的处理函数
type RecoverHandler func(ctx context.Context, panicValue any)

// RecoverRecorder reports one recovered goroutine panic.
// appName identifies the process using this package. panicValue is for logs only.
type RecoverRecorder func(ctx context.Context, appName, caller string, panicValue any)

var (
	recoverRecorder RecoverRecorder
	appName         = "unknown"
)

// SetAppName names the process that reports safego panics.
// Each service sets its own name; an empty value is ignored.
func SetAppName(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	appName = name
}

// SetRecoverRecorder installs the process-wide reporter.
func SetRecoverRecorder(recorder RecoverRecorder) {
	recoverRecorder = recorder
}

// RecordRecover 记录这次 Recover：回调指标，并打日志。
func RecordRecover(ctx context.Context, panicValue any) {
	panicStack := CatchPanicStack(0, panicValue)
	caller := trimWorkDirPath(panicStack.GetCaller())
	if recoverRecorder != nil {
		recoverRecorder(ctx, appName, caller, panicValue)
	}
	logger().ErrorContext(ctx, "panic error",
		slog.String("app_name", appName),
		slog.Any("panic", panicStack.GetValue()),
		slog.String("caller", caller),
		slog.String("stack", panicStack.GetStack()),
	)
}

// TryRecover
// 必须直接 defer safego.TryRecover()，再封装则不会生效
func TryRecover(handlers ...RecoverHandler) {
	if r := recover(); r != nil {
		// 记录指标
		ctx := context.Background()
		handlers = append(handlers, RecordRecover)
		for _, handler := range handlers {
			handler(ctx, r)
		}
	}
}

// TryRecoverWithContext
// 必须直接 defer safego.TryRecoverWithContext()，再封装则不会生效
func TryRecoverWithContext(ctx context.Context, handlers ...RecoverHandler) {
	if r := recover(); r != nil {
		// 记录指标
		if ctx == nil {
			ctx = context.Background()
		}
		handlers = append(handlers, RecordRecover)
		for _, handler := range handlers {
			handler(ctx, r)
		}
	}
}
