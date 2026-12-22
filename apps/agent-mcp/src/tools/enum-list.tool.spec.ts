import { describe, expect, it, vi } from 'vitest';
import { AGENT_MCP_TOOL_NAMES } from './tool-catalog';
import { EnumListTool } from './enum-list.tool';

describe('EnumListTool', () => {
    it('returns active enums for the requested entity from the dedicated Agent endpoint', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            fields: [
                {
                    field_key: 'severity',
                    items: [{ item_key: 'critical', cn_value: '严重 P1', en_value: 'Critical' }],
                },
                {
                    field_key: 'autoSource',
                    items: [{ item_key: 'manual', cn_value: '手动创建', en_value: 'Manual' }],
                },
            ],
        }) };
        const tool = new EnumListTool(api as never);

        const result = await tool.handle({ entity_type: 'bug', keys: ['severity', 'autoSource'] });

        expect(tool.name).toBe('codrive.enum.list');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.enum.list');
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/enums:search', {
            entity_type: 'bug', keys: ['severity', 'autoSource'],
        });
        const payload = JSON.parse(result.content[0].text);
        expect(payload.ok).toBe(true);
        expect(payload.result.fields).toHaveLength(2);
        expect(payload.result.fields[0]).toEqual({
            field_key: 'severity',
            items: [{ item_key: 'critical', cn_value: '严重 P1', en_value: 'Critical' }],
        });
    });

    it('allows omitting keys to request every enabled field for the entity', async () => {
        const api = { request: vi.fn().mockResolvedValue({ fields: [] }) };
        const tool = new EnumListTool(api as never);

        await tool.handle({ entity_type: 'bug' });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/enums:search', { entity_type: 'bug' });
    });

    it('requires entity_type', async () => {
        const api = { request: vi.fn() };
        const result = await new EnumListTool(api as never).handle({ keys: ['severity'] });

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('rejects unknown fields', async () => {
        const api = { request: vi.fn() };
        const result = await new EnumListTool(api as never).handle({ entity_type: 'bug', field_key: 'status' });

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});
