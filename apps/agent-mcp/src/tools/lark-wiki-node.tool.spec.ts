import { describe, expect, it, vi } from 'vitest';
import { LarkWikiNodeTool } from './lark-wiki-node.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

describe('LarkWikiNodeTool', () => {
    it('is registered as a read-only tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.lark.wiki.node');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.lark.wiki.node');
    });

    it('forwards token to backend', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({
                token: 'wikcn123',
                node: {
                    space_id: '6946843325487912356',
                    node_token: 'wikcn123',
                    obj_token: 'bascn456',
                    obj_type: 'bitable',
                    has_child: false,
                    title: '销售台账',
                },
            }),
        };

        const response = await new LarkWikiNodeTool(api as never).handle({
            token: 'wikcn123',
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/lark-wiki-nodes:get', {
            token: 'wikcn123',
        });
        expect(response.isError).toBeUndefined();
        const result = JSON.parse(response.content[0].text).result;
        expect(result.node.obj_token).toBe('bascn456');
        expect(result.node.obj_type).toBe('bitable');
    });

    it('rejects missing token before calling backend', async () => {
        const api = { request: vi.fn() };
        const response = await new LarkWikiNodeTool(api as never).handle({});
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});
