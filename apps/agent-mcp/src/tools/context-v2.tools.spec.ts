import { describe, expect, it, vi } from 'vitest';
import { AgentApiError } from '../backend/agent-api-error';
import { ContextV2ReadTool, ContextV2SearchTool } from './context-v2.tools';

const requirementId = '11111111-1111-4111-8111-111111111111';
const evidenceHandle = 'evh2_encrypted-evidence';

describe('Context search/read MCP tools', () => {
    it('proxies ordinary business body search without the MCP service credential', async () => {
        const api = { request: vi.fn().mockResolvedValue(searchResult()) };
        const tool = new ContextV2SearchTool(api as never);
        const input = {
            query: 'ordinary business body',
            scope: { object_type: 'requirement', object_id: requirementId },
            filters: { object_types: ['requirement', 'node', 'work_item'] },
            limit: 10,
        };

        const response = await tool.handle(input);

        expect(tool.name).toBe('codrive.context.search');
        expect(api.request).toHaveBeenCalledWith(
            'POST',
            '/api/agent/context/v2/search',
            input,
            { serviceCredential: 'omit' },
        );
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text)).toEqual(response.structuredContent);
        expect(response.structuredContent).toMatchObject({
            ok: true,
            result: { hits: [{ object_type: 'requirement', evidence_handle: evidenceHandle }] },
        });
    });

    it('reads only an evidence-authorized line range', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            evidence_handle: evidenceHandle,
            content: '# Payment rollout\n\n- Status: active',
        }) };
        const tool = new ContextV2ReadTool(api as never);
        const input = {
            evidence_handle: evidenceHandle,
            range: { start_line: 1, end_line: 3 },
        };

        const response = await tool.handle(input);

        expect(tool.name).toBe('codrive.context.read');
        expect(api.request).toHaveBeenCalledWith(
            'POST',
            '/api/agent/context/v2/read',
            input,
            { serviceCredential: 'omit' },
        );
        expect(response.isError).toBeUndefined();
        expect(response.structuredContent).toMatchObject({
            ok: true,
            result: { evidence_handle: evidenceHandle },
        });
    });

    it('rejects unsafe search filters before calling Backend', async () => {
        const api = { request: vi.fn() };
        const tool = new ContextV2SearchTool(api as never);
        const cases = [
            {
                query: 'body',
                scope: { object_type: 'workspace', object_id: 'all' },
            },
            {
                query: 'body',
                scope: { object_type: 'workspace', object_id: 'current' },
                filters: { object_types: ['node', 'work_item'], assignee: 'me' },
            },
            {
                query: 'body',
                scope: { object_type: 'requirement', object_id: requirementId },
                sources: [
                    { object_type: 'requirement', object_id: requirementId },
                    { object_type: 'requirement', object_id: requirementId },
                ],
            },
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

    it('forwards stable search source IDs without rewriting opaque prefixes', async () => {
        const api = { request: vi.fn().mockResolvedValue(searchResult()) };
        const tool = new ContextV2SearchTool(api as never);
        const input = {
            query: 'Payment PRD',
            scope: { object_type: 'requirement' as const, object_id: requirementId },
            sources: [
                { object_type: 'document' as const, object_id: 'document:payment-prd' },
                {
                    object_type: 'external_file' as const,
                    object_id: '22222222-2222-4222-8222-222222222222',
                },
            ],
        };

        await tool.handle(input);

        expect(api.request).toHaveBeenCalledWith(
            'POST',
            '/api/agent/context/v2/search',
            input,
            { serviceCredential: 'omit' },
        );
    });

    it('rejects invalid ranges and mismatched evidence responses', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            evidence_handle: 'evh2_different-evidence',
            content: 'must not be returned',
        }) };
        const tool = new ContextV2ReadTool(api as never);

        const invalid = await tool.handle({
            evidence_handle: evidenceHandle,
            range: { start_line: 3, end_line: 2 },
        });
        expect(invalid.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();

        const mismatched = await tool.handle({
            evidence_handle: evidenceHandle,
            range: { start_line: 1, end_line: 1 },
        });
        expect(mismatched.isError).toBe(true);
        expect(JSON.stringify(mismatched)).not.toContain('must not be returned');
        expect(mismatched.structuredContent).toMatchObject({
            error: { code: 'INTERNAL_ERROR' },
        });
    });

    it('preserves stale evidence as a stable MCP error', async () => {
        const api = { request: vi.fn().mockRejectedValue(new AgentApiError(
            'STALE_EVIDENCE',
            'context content changed; search again',
            409,
        )) };
        const response = await new ContextV2ReadTool(api as never).handle({
            evidence_handle: evidenceHandle,
            range: { start_line: 1, end_line: 1 },
        });

        expect(response.isError).toBe(true);
        expect(response.structuredContent).toMatchObject({
            error: { code: 'STALE_EVIDENCE' },
        });
    });
});

function searchResult(): Record<string, unknown> {
    return {
        hits: [{
            object_type: 'requirement',
            object_id: requirementId,
            title: 'Payment rollout',
            path_text: 'Payment rollout',
            snippet: 'ordinary business body',
            start_line: 1,
            end_line: 8,
            evidence_handle: evidenceHandle,
        }],
        next_cursor: null,
    };
}
