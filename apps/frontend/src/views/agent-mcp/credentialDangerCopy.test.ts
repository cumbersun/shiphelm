import { describe, expect, it } from 'vitest';
import type { AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import { dangerActionDescription } from './credentialStatus';

function credential(expiresAt: string | null): AgentMcpCredentialItem {
    return {
        id: 'id-1',
        name: 'abee-backend',
        secret_prefix: 'amcp_abc',
        scopes: ['codrive:read'],
        allowed_clients: [],
        status: 'active',
        expires_at: expiresAt,
        created_at: '2026-08-01T00:00:00Z',
        updated_at: '2026-08-01T00:00:00Z',
    };
}

/**
 * 永久凭证里混着服务端在用的长期凭证（删了不会自动重建），
 * 删除确认必须比普通凭证说得更重。这条钉住那句提示不会被改没。
 */
describe('危险操作的确认文案', () => {
    it('删永久凭证要点明可能有服务在用、且不会自动重建', () => {
        const text = dangerActionDescription({ type: 'delete', item: credential(null) });
        expect(text).toContain('可能有服务正在使用');
        expect(text).toContain('不会自动重建');
    });

    it('删有到期时间的凭证用普通措辞', () => {
        const text = dangerActionDescription({ type: 'delete', item: credential('2026-12-01T00:00:00Z') });
        expect(text).not.toContain('不会自动重建');
        expect(text).toContain('不可恢复');
    });

    it('禁用要说明未过期前可以恢复', () => {
        const text = dangerActionDescription({ type: 'disable', item: credential('2026-12-01T00:00:00Z') });
        expect(text).toContain('重新启用');
    });
});
