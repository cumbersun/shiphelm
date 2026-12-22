import { describe, expect, it, vi } from 'vitest';
import { AgentApiError } from '../backend/agent-api-error';
import { ContextV1BrowseTool, ContextV1ReadTool } from './context-v1.tools';

const requirementId = '11111111-1111-4111-8111-111111111111';

describe('Context browse MCP tool and legacy object read adapter', () => {
    it('browses through the HTTP-first endpoint without the MCP service credential', async () => {
        const api = { request: vi.fn().mockResolvedValue(browseResult()) };
        const tool = new ContextV1BrowseTool(api as never);
        const input = {
            scope: { object_type: 'requirement', object_id: requirementId },
            filters: { object_types: ['document', 'comment'] },
            limit: 20,
        };

        const response = await tool.handle(input);

        expect(tool.name).toBe('codrive.context.browse');
        expect(api.request).toHaveBeenCalledWith(
            'POST',
            '/api/agent/context/v1/browse',
            input,
            { serviceCredential: 'omit' },
        );
        expect(JSON.parse(response.content[0].text)).toEqual(response.structuredContent);
        expect(response.structuredContent).toMatchObject({
            ok: true,
            result: { page: { returned_count: 1, next_cursor: null } },
        });
    });

    it('accepts the indistinguishable hidden-object success response', async () => {
        const api = { request: vi.fn().mockResolvedValue([]) };
        const response = await new ContextV1BrowseTool(api as never).handle({
            scope: { object_type: 'workspace', object_id: 'current' },
        });

        expect(response.isError).toBeUndefined();
        expect(response.structuredContent).toMatchObject({ ok: true, result: [] });
    });

    it('rejects unknown fields and invalid scope IDs before calling the backend', async () => {
        const api = { request: vi.fn() };
        const tool = new ContextV1BrowseTool(api as never);
        const cases = [
            { scope: { object_type: 'workspace', object_id: 'other' } },
            { scope: { object_type: 'requirement', object_id: 'not-a-uuid' } },
            { scope: { object_type: 'workspace', object_id: 'current', user_id: 'forged' } },
            { scope: { object_type: 'workspace', object_id: 'current' }, raw: true },
            { scope: { object_type: 'workspace', object_id: 'current' }, limit: 51 },
        ];

        for (const input of cases) {
            const response = await tool.handle(input);
            expect(response.isError).toBe(true);
            expect(response.structuredContent).toMatchObject({
                error: { code: 'VALIDATION_FAILED' },
            });
        }
        expect(api.request).not.toHaveBeenCalled();
    });

    it('keeps the unregistered legacy read adapter available for contract regression', async () => {
        const api = { request: vi.fn().mockResolvedValue(readResult()) };
        const tool = new ContextV1ReadTool(api as never);
        const first = { target: { object_type: 'document', object_id: 'document:payment-prd' } };
        const continuation = { cursor: 'rcur1_encrypted-token' };

        expect(tool.name).toBe('codrive.context.v1.read');
        expect((await tool.handle(first)).isError).toBeUndefined();
        expect((await tool.handle(continuation)).isError).toBeUndefined();
        expect(api.request).toHaveBeenNthCalledWith(
            1,
            'POST',
            '/api/agent/context/v1/read',
            first,
            { serviceCredential: 'omit' },
        );
        expect(api.request).toHaveBeenNthCalledWith(
            2,
            'POST',
            '/api/agent/context/v1/read',
            continuation,
            { serviceCredential: 'omit' },
        );
    });

    it('rejects missing, mixed, wrongly-prefixed and browse-only read inputs', async () => {
        const api = { request: vi.fn() };
        const tool = new ContextV1ReadTool(api as never);
        const cases = [
            {},
            {
                target: { object_type: 'document', object_id: 'document:payment-prd' },
                cursor: 'rcur1_encrypted-token',
            },
            { cursor: 'bcur1_wrong-purpose' },
            { target: { object_type: 'work_item', object_id: requirementId } },
            { target: { object_type: 'artifact', object_id: `artifact:not-a-uuid` } },
        ];

        for (const input of cases) {
            const response = await tool.handle(input);
            expect(response.isError).toBe(true);
            expect(response.structuredContent).toMatchObject({
                error: { code: 'VALIDATION_FAILED' },
            });
        }
        expect(api.request).not.toHaveBeenCalled();
    });

    it('fails closed when a successful backend result contains undeclared fields', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            ...readResult(),
            storage_key: 'must-not-cross-the-contract',
        }) };
        const response = await new ContextV1ReadTool(api as never).handle({
            target: { object_type: 'document', object_id: 'document:payment-prd' },
        });

        expect(response.isError).toBe(true);
        expect(JSON.stringify(response)).not.toContain('must-not-cross-the-contract');
        expect(response.structuredContent).toMatchObject({
            error: { code: 'INTERNAL_ERROR' },
        });
    });

    it('preserves stable Backend Context errors in the MCP envelope', async () => {
        const api = { request: vi.fn().mockRejectedValue(new AgentApiError(
            'CONTENT_UNSUPPORTED',
            'context content type is not supported',
            422,
        )) };
        const response = await new ContextV1ReadTool(api as never).handle({
            target: {
                object_type: 'artifact',
                object_id: 'artifact:22222222-2222-4222-8222-222222222222',
            },
        });

        expect(response.isError).toBe(true);
        expect(response.structuredContent).toMatchObject({
            error: { code: 'CONTENT_UNSUPPORTED' },
        });
    });
});

function browseResult(): Record<string, unknown> {
    return {
        scope: {
            object_type: 'requirement',
            object_id: requirementId,
            title: 'Payment requirement',
        },
        items: [{
            object_type: 'document',
            object_id: 'document:payment-prd',
            title: 'Payment PRD',
            description_preview: null,
            path: [{
                object_type: 'requirement',
                object_id: requirementId,
                title: 'Payment requirement',
            }],
            path_text: 'Payment requirement > Payment PRD',
            status: 'ACTIVE',
            document_type: 'PRD',
            format: 'MARKDOWN',
            updated_at: '2026-08-12T00:00:00Z',
        }],
        page: { limit: 20, returned_count: 1, has_more: false, next_cursor: null },
    };
}

function readResult(): Record<string, unknown> {
    return {
        target: {
            object_type: 'document',
            object_id: 'document:payment-prd',
            title: 'Payment PRD',
            revision: '7',
            content_type: 'text/markdown',
        },
        content: '# Payment PRD',
        next_cursor: null,
    };
}
