/** 无权创建项目时的统一提示，与后端拒绝文案一致。 */
export const PROJECT_CREATE_DENIED_MESSAGE = '仅系统管理员和 PMO 可创建项目';

/**
 * 当前用户能否创建项目（REQ-9603）。
 *
 * 只认后端下发的 can_create_project，不在前端重算规则。
 * **只有明确为 false 才禁用**：字段缺失说明后端还是没有这条限制的旧版本（滚动发布期间），
 * 那时接口并不会拒绝，前端先把按钮禁掉反而是误伤。真正的拦截始终在后端。
 */
export function canCreateProject(user: { can_create_project?: boolean } | null | undefined): boolean {
    return user?.can_create_project !== false;
}
