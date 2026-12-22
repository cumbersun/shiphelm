package service

import "context"

type Service interface {
	Name() string
	Ready(ctx context.Context) error
}
