import { describe, expect, it } from 'vitest';

import { canConfigureSharedWorkflowScope, WORKFLOW_SCOPE_OPTIONS } from './workflowScope';
import type { SsoUser } from '@/store/useCurrentUserStore';

describe('Workflow scope permissions', () => {
    it('offers only personal and organization levels', () => {
        expect(WORKFLOW_SCOPE_OPTIONS.map((option) => option.value)).toEqual(['PERSONAL', 'ORGANIZATION']);
    });

    it('allows system administrators, but not space administrators, to upgrade the level', () => {
        const user = (roles: string[], isSuperAdmin = false) => ({ roles, is_super_admin: isSuperAdmin }) as SsoUser;
        expect(canConfigureSharedWorkflowScope(user(['SPACE_ADMIN']))).toBe(false);
        expect(canConfigureSharedWorkflowScope(user(['SYSTEM_ADMIN']))).toBe(true);
        expect(canConfigureSharedWorkflowScope(user([], true))).toBe(true);
    });
});
