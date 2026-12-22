import type { SsoUser } from '@/store/useCurrentUserStore';

export type WorkflowScopeType = 'PERSONAL' | 'ORGANIZATION';

export const WORKFLOW_SCOPE_OPTIONS: Array<{ value: WorkflowScopeType; label: string }> = [
    { value: 'PERSONAL', label: '个人级' },
    { value: 'ORGANIZATION', label: '组织级' },
];

export function canConfigureSharedWorkflowScope(user?: SsoUser | null): boolean {
    if (!user) return false;
    return user.is_super_admin === true
        || user.roles.some((role) => ['ADMIN', 'SYSTEM_ADMIN', 'SUPER_ADMIN'].includes(role.toUpperCase()));
}
