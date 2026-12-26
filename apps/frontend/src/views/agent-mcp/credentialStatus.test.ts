import { describe, expect, it } from 'vitest';
import type { AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';
import {
    credentialActions,
    EXPIRING_SOON_WINDOW_MS,
    formatExpiry,
    formatScopeSummary,
    resolveCredentialStatus,
    sortCredentials,
    summarizeCredentials,
} from './credentialStatus';

const NOW = Date.parse('2026-09-02T12:00:00Z');

function token(overrides: Partial<AgentMcpCredentialItem> = {}): AgentMcpCredentialItem {
    return {
        id: overrides.id ?? 'tok-1',
        name: overrides.name ?? 'My Cursor',
        token_prefix: overrides.token_prefix ?? 'shmcp_12345678...',
        secret_prefix: overrides.secret_prefix ?? 'shmcp_12345678...',
        space_ids: overrides.space_ids ?? [],
        status: overrides.status ?? 'active',
        expires_at: overrides.expires_at === undefined ? new Date(NOW + 60 * 24 * 3600 * 1000).toISOString() : overrides.expires_at,
        revoked_at: overrides.revoked_at ?? null,
        created_at: overrides.created_at ?? '2026-09-01T00:00:00Z',
        updated_at: '2026-09-01T00:00:00Z',
        ...overrides,
    };
}

describe('MCP personal token status', () => {
    it('gives revoked highest priority over expiry and disables rotate/revoke actions', () => {
        const revoked = token({ status: 'revoked', revoked_at: '2026-09-02T01:00:00Z', expires_at: new Date(NOW - 1000).toISOString() });
        expect(resolveCredentialStatus(revoked, NOW)).toBe('revoked');
        expect(credentialActions('revoked')).toEqual({ rotate: false, revoke: false });
    });

    it('marks expired tokens as expired and disables rotate/revoke actions', () => {
        const expired = token({ expires_at: new Date(NOW - 1000).toISOString() });
        expect(resolveCredentialStatus(expired, NOW)).toBe('expired');
        expect(credentialActions('expired')).toEqual({ rotate: false, revoke: false });
    });

    it('marks tokens inside the 14 day window as expiring while keeping rotate/revoke enabled', () => {
        const justInside = token({ expires_at: new Date(NOW + EXPIRING_SOON_WINDOW_MS - 1000).toISOString() });
        const justOutside = token({ expires_at: new Date(NOW + EXPIRING_SOON_WINDOW_MS + 1000).toISOString() });
        expect(resolveCredentialStatus(justInside, NOW)).toBe('expiring');
        expect(resolveCredentialStatus(justOutside, NOW)).toBe('active');
        expect(credentialActions('expiring')).toEqual({ rotate: true, revoke: true });
        expect(credentialActions('active')).toEqual({ rotate: true, revoke: true });
    });

    it('sorts by active -> expiring -> expired -> revoked, then newest first', () => {
        const items = [
            token({ id: 'revoked', status: 'revoked' }),
            token({ id: 'expired', expires_at: new Date(NOW - 1000).toISOString() }),
            token({ id: 'expiring', expires_at: new Date(NOW + 3600 * 1000).toISOString() }),
            token({ id: 'active-old', created_at: '2026-08-01T00:00:00Z' }),
            token({ id: 'active-new', created_at: '2026-09-01T00:00:00Z' }),
        ];
        expect(sortCredentials(items, NOW).map((item) => item.id)).toEqual([
            'active-new', 'active-old', 'expiring', 'expired', 'revoked',
        ]);
    });

    it('summarizes counters from the same list', () => {
        const items = [
            token({ id: 'a', space_ids: ['space-1'] }),
            token({ id: 'b', expires_at: new Date(NOW + 3600 * 1000).toISOString() }),
            token({ id: 'c', status: 'revoked' }),
            token({ id: 'd', expires_at: new Date(NOW - 1000).toISOString(), space_ids: ['space-1', 'space-2'] }),
        ];
        expect(summarizeCredentials(items, NOW)).toEqual({
            total: 4,
            active: 2,
            revoked: 1,
            scoped: 2,
            expiringSoon: 1,
        });
    });

    it('formats scope summary and missing expiry cleanly', () => {
        expect(formatScopeSummary([])).toBe('全部授权空间');
        expect(formatScopeSummary(['sp-1'])).toBe('空间 sp-1');
        expect(formatScopeSummary(['sp-1', 'sp-2'])).toBe('2 个指定空间');
        expect(formatExpiry(token({ expires_at: null }))).toBe('无到期时间');
    });
});
