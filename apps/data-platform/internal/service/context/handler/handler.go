package handler

import (
	"context"

	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type FileSourceLoader interface {
	ObjectType() contextv1.ObjectType
	Load(ctx context.Context, ref domain.ObjectRef) (domain.FileSourceSnapshot, error)
}
