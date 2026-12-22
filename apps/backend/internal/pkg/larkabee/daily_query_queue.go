package larkabee

import (
	"context"
	"errors"
)

var ErrDailyQueryQueueFull = errors.New("daily query queue is full")

// DailyQueryQueue accepts only independently verified, read-only daily directory
// requests. Its durable delivery loop is owned by the current transport lease.
type DailyQueryQueue interface {
	Accept(context.Context, string, string, string, string) (bool, error)
	Run(context.Context)
}

func (w *Worker) WithDailyQueryQueue(queue DailyQueryQueue) *Worker {
	w.dailyQueries = queue
	return w
}
