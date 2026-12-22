package safego

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

type PanicStack struct {
	Value   any
	Callers []uintptr
	Stack   []byte
}

func CatchPanicStack(skip int, value any) PanicStack {
	// 64 frames should be plenty
	var callers [64]uintptr
	n := runtime.Callers(skip+1, callers[:])
	return PanicStack{
		Value:   value,
		Callers: callers[:n],
		Stack:   debug.Stack(),
	}
}

func (p *PanicStack) GetValue() any {
	return p.Value
}

// GetCaller 返回 panic 的那一行
func (p *PanicStack) GetCaller() string {
	if len(p.Callers) == 0 {
		return "unknown"
	}

	// 遍历调用栈找到实际的panic位置
	frames := runtime.CallersFrames(p.Callers)
	var lastFrame runtime.Frame

	skipFramesFunctions := []string{
		"runtime.",
		getCurrentRootPackageName() + ".",
	}
	// span.End 里会 recover 之后重新 panic，这里也跳过。
	skipFramesFiles := []string{
		`go.opentelemetry.io/otel/sdk`,
		"/packages/safego/",
	}
	for {
		frame, more := frames.Next()

		// 检查是否是我们要跳过的框架
		shouldSkip := false
		for _, skip := range skipFramesFunctions {
			if strings.Contains(frame.Function, skip) {
				shouldSkip = true
				break
			}
		}
		for _, skip := range skipFramesFiles {
			if strings.Contains(frame.File, skip) {
				shouldSkip = true
			}
		}

		if !shouldSkip {
			lastFrame = frame
			break
		}

		if !more {
			break
		}
	}

	if lastFrame.Function == "" {
		return "unknown"
	}

	return fmt.Sprintf("%s:%d", lastFrame.File, lastFrame.Line)
}

func (p *PanicStack) GetStack() string {
	return string(p.Stack)
}
