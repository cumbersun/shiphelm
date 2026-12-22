package userprofile

import (
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
)

// Stores 聚合 Provider 所需的配置与 Model，**不**依赖 internal/svc，避免 gopls 等工具在加载
// userprofile 时因包图/元数据顺序报 “missing metadata for import of svc”。
type Stores struct {
	Config         config.Config
	UsersModel     model.UsersModel
	UserRolesModel model.UserRolesModel
	RolesModel     model.RolesModel
}

// NewStores 由调用方从 ServiceContext 等组装后传入 NewProvider。
func NewStores(cfg config.Config, users model.UsersModel, userRoles model.UserRolesModel, roles model.RolesModel) *Stores {
	return &Stores{
		Config:         cfg,
		UsersModel:     users,
		UserRolesModel: userRoles,
		RolesModel:     roles,
	}
}
