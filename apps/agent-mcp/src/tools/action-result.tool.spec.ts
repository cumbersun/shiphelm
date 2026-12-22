import { describe, expect, it, vi } from 'vitest';
import { ActionResultTool } from './action-result.tool';

describe('ActionResultTool', () => {
    it('uses the stable tool name and returns the backend action envelope', async () => {
        const actionId = 'act_1720000000000_00000000-0000-4000-8000-000000000001';
        const api = {
            request: vi.fn().mockResolvedValue({
                ok: true,
                status: 'succeeded',
                action_id: actionId,
                result: {
                    id: 'req-1',
                    requirement_no: 'REQ-1',
                    title: 'Requirement',
                    description: 'Description',
                    priority: 'P1',
                    owner_user_id: 'user-1',
                    updated_at: '2026-07-16T00:00:00Z',
                },
                result_ref: `/api/agent/actions/${actionId}/result`,
                error: null,
                change_records: [],
            }),
        };
        const tool = new ActionResultTool(api as never);

        expect(tool.name).toBe('codrive.action.result');
        const response = await tool.handle({ action_id: actionId });

        expect(api.request).toHaveBeenCalledWith(
            'GET',
            `/api/agent/actions/${actionId}/result`,
            undefined,
            { actionId },
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            action_id: actionId,
            result: { id: 'req-1', priority: 'P1' },
        });
    });

    it('preserves a stored HTTP 200 internal failure before MCP serialization', async () => {
        const actionId = 'act_1720000000000_00000000-0000-4000-8000-000000000001';
        const secretMarker = 'postgres://secret@database/internal';
        const api = {
            request: vi.fn().mockResolvedValue({
                ok: false,
                status: 'failed',
                action_id: actionId,
                result: null,
                result_ref: `/api/agent/actions/${actionId}/result`,
                error: {
                    code: 'AUDIT_WRITE_FAILED',
                    message: secretMarker,
                    details: { dsn: secretMarker },
                },
                change_records: [],
            }),
        };
        const tool = new ActionResultTool(api as never);

        const response = await tool.handle({ action_id: actionId });
        const text = response.content[0].text;

        expect(JSON.parse(text).error).toEqual({
            code: 'AUDIT_WRITE_FAILED',
            message: secretMarker,
            details: { dsn: secretMarker },
        });
        expect(text).toContain(secretMarker);
    });

    it('preserves a failed envelope when change_records is omitted', async () => {
        const actionId = 'act_1720000000000_00000000-0000-4000-8000-000000000001';
        const api = {
            request: vi.fn().mockResolvedValue({
                ok: false,
                status: 'failed',
                action_id: actionId,
                result: null,
                result_ref: `/api/agent/actions/${actionId}/result`,
                error: { code: 'BUSINESS_RULE_BLOCKED', message: 'blocked', details: null },
            }),
        };
        const response = await new ActionResultTool(api as never).handle({ action_id: actionId });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            action_id: actionId,
            error: { code: 'BUSINESS_RULE_BLOCKED' },
        });
    });

    it('returns a terminal internal error for a malformed stored action envelope', async () => {
        const actionId = 'act_1720000000000_00000000-0000-4000-8000-000000000001';
        const api = { request: vi.fn().mockResolvedValue({ ok: false, status: 'failed' }) };
        const response = await new ActionResultTool(api as never).handle({ action_id: actionId });

        expect(JSON.parse(response.content[0].text)).toEqual({
            ok: false,
            status: 'failed',
            action_id: actionId,
            result: null,
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: {
                code: 'INTERNAL_ERROR',
                message: 'stored action result is unavailable',
                details: null,
            },
        });
    });

    it('rejects unknown fields before querying the backend', async () => {
        const api = { request: vi.fn() };
        const tool = new ActionResultTool(api as never);
        const response = await tool.handle({
            action_id: 'act_1720000000000_00000000-0000-4000-8000-000000000001',
            requirement_id: 'req-1',
        });
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('rejects malformed action ids before querying the backend', async () => {
        const api = { request: vi.fn() };
        const response = await new ActionResultTool(api as never).handle({
            action_id: 'act_1720000000000_------------------------------------',
        });

        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});
