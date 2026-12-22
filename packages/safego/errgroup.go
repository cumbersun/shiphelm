package safego

import (
	"context"
	"fmt"

	"golang.org/x/sync/errgroup"
)

type ErrGroup struct {
	eg  *errgroup.Group
	ctx context.Context
}

func NewErrGroup() *ErrGroup {
	return &ErrGroup{
		eg:  new(errgroup.Group),
		ctx: context.Background(),
	}
}

func NewErrGroupWithContext(ctx context.Context) (*ErrGroup, context.Context) {
	eg, ctx := errgroup.WithContext(ctx)
	return &ErrGroup{
		eg:  eg,
		ctx: ctx,
	}, ctx
}

func (e *ErrGroup) group() *errgroup.Group {
	if e.eg == nil {
		e.eg, e.ctx = errgroup.WithContext(e.context())
	}
	return e.eg
}

func (e *ErrGroup) context() context.Context {
	if e.ctx == nil {
		e.ctx = context.Background()
	}
	return e.ctx
}

func (e *ErrGroup) Go(f func() error) {
	e.group().Go(func() (err error) {
		defer TryRecoverWithContext(e.context(), func(ctx context.Context, panicValue any) {
			err = fmt.Errorf("errgroup panic:%v", panicValue)
		})
		return f()
	})
}

func (e *ErrGroup) TryGo(f func() error) {
	e.group().TryGo(func() (err error) {
		defer TryRecoverWithContext(e.context(), func(ctx context.Context, panicValue any) {
			err = fmt.Errorf("errgroup panic:%v", panicValue)
		})
		return f()
	})
}

func (e *ErrGroup) Wait() error {
	return e.group().Wait()
}

func (e *ErrGroup) SetLimit(n int) {
	e.group().SetLimit(n)
}
