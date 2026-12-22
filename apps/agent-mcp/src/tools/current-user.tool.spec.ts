import { describe, expect, it, vi } from 'vitest';
import type { AgentApiClient } from '../backend/agent-api-client.service';
import { CurrentUserTool } from './current-user.tool';

describe('CurrentUserTool', () => {
    it('returns the backend-validated API credential principal', async () => {
        const api = {
            validateCurrentSession: vi.fn().mockResolvedValue({
                userId: 'user-1',
                authMode: 'api_credential',
                credentialId: 'credential-1',
                scopes: ['codrive:read'],
            }),
        } as unknown as AgentApiClient;
        const result = await new CurrentUserTool(api).handle({});

        expect(result.structuredContent).toMatchObject({
            ok: true,
            result: {
                user_id: 'user-1',
                auth_mode: 'api_credential',
                credential_id: 'credential-1',
                scopes: ['codrive:read'],
            },
        });
    });

    it('rejects unknown arguments', async () => {
        const api = { validateCurrentSession: vi.fn() } as unknown as AgentApiClient;
        const result = await new CurrentUserTool(api).handle({ mine: true });

        expect(result.isError).toBe(true);
        expect(result.structuredContent).toMatchObject({
            error: { code: 'VALIDATION_FAILED' },
        });
        expect(api.validateCurrentSession).not.toHaveBeenCalled();
    });
});
