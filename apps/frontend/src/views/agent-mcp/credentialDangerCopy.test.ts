import { describe, expect, it } from 'vitest';
import type { AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import { dangerActionDescription } from './credentialStatus';

function token(): AgentMcpCredentialItem {
    return {
        id: 'tok-1',
        name: 'work-cursor',
        token_prefix: 'shmcp_12345678...',
        secret_prefix: 'shmcp_12345678...',
        space_ids: [],
        status: 'active',
        expires_at: '2026-12-01T00:00:00Z',
        created_at: '2026-08-01T00:00:00Z',
        updated_at: '2026-08-01T00:00:00Z',
    };
}

describe('MCP personal token danger action copy', () => {
    it('explains that rotating revokes the old token immediately and shows plaintext once', () => {
        const text = dangerActionDescription({ type: 'rotate', item: token() });
        expect(text).toContain('旧 Token 将立即失效');
        expect(text).toContain('展示一次明文');
    });

    it('explains that revoking is permanent and immediately invalidates clients', () => {
        const text = dangerActionDescription({ type: 'revoke', item: token() });
        expect(text).toContain('不可恢复');
        expect(text).toContain('立即失去访问权限');
    });
});
