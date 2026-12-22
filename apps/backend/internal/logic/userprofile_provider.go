package logic

import (
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/userprofile"
)

func newUserProfileProvider(svcCtx *svc.ServiceContext) *userprofile.Provider {
	if svcCtx == nil {
		return userprofile.NewProvider(nil)
	}
	return userprofile.NewProvider(userprofile.NewStores(
		*svcCtx.Conf(),
		svcCtx.UsersModel,
		svcCtx.UserRolesModel,
		svcCtx.RolesModel,
	))
}
