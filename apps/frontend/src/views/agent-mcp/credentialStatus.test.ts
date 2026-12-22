import { describe, expect, it } from 'vitest';
import type { AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import {
    credentialActions,
    EXPIRING_SOON_WINDOW_MS,
    formatExpiry,
    resolveCredentialStatus,
    sortCredentials,
    summarizeCredentials,
} from './credentialStatus';

const NOW = Date.parse('2026-09-02T12:00:00Z');

function credential(overrides: Partial<AgentMcpCredentialItem> = {}): AgentMcpCredentialItem {
    return {
        id: overrides.id ?? 'id-1',
        name: overrides.name ?? 'My Codex',
        secret_prefix: 'amcp_abc',
        scopes: overrides.scopes ?? ['codrive:read'],
        allowed_clients: [],
        status: overrides.status ?? 'active',
        expires_at: overrides.expires_at ?? new Date(NOW + 60 * 24 * 3600 * 1000).toISOString(),
        created_at: overrides.created_at ?? '2026-09-01T00:00:00Z',
        updated_at: '2026-09-01T00:00:00Z',
        ...overrides,
    };
}

describe('credential status', () => {
    it('treats expiry as the highest priority state', () => {
        const expired = credential({ expires_at: new Date(NOW - 1000).toISOString(), status: 'disabled' });
        expect(resolveCredentialStatus(expired, NOW)).toBe('expired');
        // 已过期的禁用凭证不能显示成「已禁用」，否则用户以为还能重新启用。
        expect(credentialActions('expired').enable).toBe(false);
    });

    it('marks credentials inside the 14 day window as expiring', () => {
        const justInside = credential({ expires_at: new Date(NOW + EXPIRING_SOON_WINDOW_MS - 1000).toISOString() });
        const justOutside = credential({ expires_at: new Date(NOW + EXPIRING_SOON_WINDOW_MS + 1000).toISOString() });
        expect(resolveCredentialStatus(justInside, NOW)).toBe('expiring');
        expect(resolveCredentialStatus(justOutside, NOW)).toBe('active');
    });

    it('keeps legacy permanent credentials active and labels them 永久', () => {
        const legacy = credential({ expires_at: null });
        expect(resolveCredentialStatus(legacy, NOW)).toBe('active');
        expect(formatExpiry(legacy)).toBe('永久');
    });

    it('reports disabled credentials that have not expired', () => {
        expect(resolveCredentialStatus(credential({ status: 'disabled' }), NOW)).toBe('disabled');
        expect(credentialActions('disabled')).toEqual({ rename: true, disable: false, enable: true, remove: true });
        expect(credentialActions('active')).toEqual({ rename: true, disable: true, enable: false, remove: true });
    });

    it('sorts by state then by newest first', () => {
        const items = [
            credential({ id: 'expired', expires_at: new Date(NOW - 1000).toISOString() }),
            credential({ id: 'disabled', status: 'disabled' }),
            credential({ id: 'expiring', expires_at: new Date(NOW + 3600 * 1000).toISOString() }),
            credential({ id: 'active-old', created_at: '2026-08-01T00:00:00Z' }),
            credential({ id: 'active-new', created_at: '2026-09-01T00:00:00Z' }),
        ];
        expect(sortCredentials(items, NOW).map((item) => item.id)).toEqual([
            'active-new', 'active-old', 'expiring', 'disabled', 'expired',
        ]);
    });

    // 老的永久凭证计入总数但不计入额度（dated），否则存量就能把 5 个名额吃满。
    it('counts permanent credentials in the total but not against the quota', () => {
        const items = [
            credential({ id: 'legacy-1', expires_at: null }),
            credential({ id: 'legacy-2', expires_at: null }),
            credential({ id: 'new-1' }),
        ];
        const summary = summarizeCredentials(items, NOW);
        expect(summary.total).toBe(3);
        expect(summary.dated).toBe(1);
    });

    it('summarizes the five overview counters from the same list', () => {
        const items = [
            credential({ id: 'a', scopes: ['codrive:read', 'codrive:write'] }),
            credential({ id: 'b', expires_at: new Date(NOW + 3600 * 1000).toISOString() }),
            credential({ id: 'c', status: 'disabled' }),
            credential({ id: 'd', expires_at: new Date(NOW - 1000).toISOString(), scopes: ['codrive:write'] }),
        ];
        expect(summarizeCredentials(items, NOW)).toEqual({
            total: 4,
            dated: 4,
            enabled: 2,
            readWrite: 2,
            expiringSoon: 1,
        });
    });
});
