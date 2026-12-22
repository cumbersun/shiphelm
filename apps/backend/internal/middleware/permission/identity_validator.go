package permission

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

// IdentityValidator 身份解析校验器
// 负责加载用户完整信息（用户组、业务线等）
type IdentityValidator struct {
	usersModel model.UsersModel
}

// NewIdentityValidator 创建身份解析校验器
func NewIdentityValidator(svcCtx *svc.ServiceContext) *IdentityValidator {
	return &IdentityValidator{
		usersModel: svcCtx.UsersModel,
	}
}

func (v *IdentityValidator) Name() string {
	return "identity"
}

func (v *IdentityValidator) ShouldSkip(ctx context.Context, r *http.Request, vc *ValidatorContext) bool {
	// 身份解析必须执行，不跳过
	return false
}

func (v *IdentityValidator) Validate(ctx context.Context, r *http.Request, userID string, vc *ValidatorContext) (bool, error) {
	// 加载用户完整信息
	userInfo, err := v.usersModel.FindOne(ctx, userID)
	if err != nil {
		return false, err
	}
	
	// 注入到上下文数据
	vc.Data["user_info"] = userInfo
	vc.Data["user_id"] = userID
	vc.Data["username"] = userInfo.Username
	
	// TODO: 后续可扩展加载用户组、业务线等信息
	// vc.Data["user_groups"] = userGroups
	// vc.Data["business_ids"] = businessIDs
	
	return true, nil
}
