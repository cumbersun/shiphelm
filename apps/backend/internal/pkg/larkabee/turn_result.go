package larkabee

import (
	"context"
	"errors"
)

type larkTurnMark struct {
	result string
}

type larkTurnMarkKey struct{}

func withLarkTurnMark(ctx context.Context) (context.Context, *larkTurnMark) {
	mark := &larkTurnMark{}
	return context.WithValue(ctx, larkTurnMarkKey{}, mark), mark
}

func markLarkTurn(ctx context.Context, result string) {
	mark, _ := ctx.Value(larkTurnMarkKey{}).(*larkTurnMark)
	if mark == nil || mark.result != "" {
		return
	}
	mark.result = result
}

// larkTurnResult 把一轮飞书处理收成一个固定结果。
// early 是查身份时就已经确定、并且直接回复了用户的结果。
// 已经写出一部分正文后又出错，记成 interrupted，盖过超时、停止和失败。
func larkTurnResult(early string, err error, partial bool) string {
	if early != "" {
		return early
	}
	if err == nil {
		return "success"
	}
	if errors.Is(err, ErrEmptyMessage) {
		return "empty_mention"
	}
	if partial {
		return "interrupted"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "stopped"
	}
	if errors.Is(err, ErrEmptyAbeeReply) {
		return "empty_reply"
	}
	return "failed"
}
