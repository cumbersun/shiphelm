import { describe, expect, it, vi } from 'vitest';
import { LarkBitableRecordsTool } from './lark-bitable-records.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

describe('LarkBitableRecordsTool', () => {
    it('is registered as a read-only tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.lark.bitable.records');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.lark.bitable.records');
    });

    it('forwards app_token, table_id and filter to backend', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({
                app_token: 'bas1',
                table_id: 'tbl1',
                items: [{
                    record_id: 'rec1',
                    fields: { 职位: '初级销售员' },
                }],
                has_more: false,
                total: 1,
            }),
        };

        const response = await new LarkBitableRecordsTool(api as never).handle({
            app_token: 'bas1',
            table_id: 'tbl1',
            page_size: 50,
            filter: {
                conjunction: 'and',
                conditions: [{
                    field_name: '职位',
                    operator: 'is',
                    value: ['初级销售员'],
                }],
            },
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/lark-bitable-records:search', {
            app_token: 'bas1',
            table_id: 'tbl1',
            page_size: 50,
            filter: {
                conjunction: 'and',
                conditions: [{
                    field_name: '职位',
                    operator: 'is',
                    value: ['初级销售员'],
                }],
            },
        });
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text).result.items[0].record_id).toBe('rec1');
    });

    it('rejects missing table_id before calling backend', async () => {
        const api = { request: vi.fn() };
        const response = await new LarkBitableRecordsTool(api as never).handle({
            app_token: 'bas1',
        });
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});
