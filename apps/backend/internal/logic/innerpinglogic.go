package logic

import (
	"context"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type InnerPingLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewInnerPingLogic(ctx context.Context, svcCtx *svc.ServiceContext) *InnerPingLogic {
	return &InnerPingLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *InnerPingLogic) InnerPing() (resp *types.InnerPingData, err error) {
	return &types.InnerPingData{
		Message: "pong",
	}, nil
}
