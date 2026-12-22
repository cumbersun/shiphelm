export interface AgentRoleSnapshot {
    current_user_role?: string;
    current_user_roles?: string[];
}

/** 统一详情页与列表页使用的平台角色快照。 */
export function buildAgentRoleSnapshot(
    roles?: readonly string[],
): AgentRoleSnapshot {
    const normalizedRoles = (roles ?? [])
        .map((role) => role.trim())
        .filter(Boolean);
    if (normalizedRoles.length === 0) return {};
    return {
        current_user_role: normalizedRoles[0],
        current_user_roles: normalizedRoles,
    };
}
