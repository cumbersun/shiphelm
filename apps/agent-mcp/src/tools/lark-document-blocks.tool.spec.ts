import { describe, expect, it, vi } from 'vitest';
import { LarkDocumentBlocksTool } from './lark-document-blocks.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

describe('LarkDocumentBlocksTool', () => {
    it('is registered as a read-only tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.lark.document.blocks');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.lark.document.blocks');
    });

    it('forwards document_id and pagination to backend', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({
                document_id: 'doxcn1',
                blocks: [{ block_id: 'b1', block_type: 2, text: 'hello' }],
                has_more: false,
            }),
        };

        const response = await new LarkDocumentBlocksTool(api as never).handle({
            document_id: 'doxcn1',
            page_size: 50,
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/lark-document-blocks:search', {
            document_id: 'doxcn1',
            page_size: 50,
        });
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text).result.blocks[0].text).toBe('hello');
    });

    it('rejects missing document_id before calling backend', async () => {
        const api = { request: vi.fn() };
        const response = await new LarkDocumentBlocksTool(api as never).handle({});
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});
