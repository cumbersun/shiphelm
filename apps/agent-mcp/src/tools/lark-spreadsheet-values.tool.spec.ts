import { describe, expect, it, vi } from 'vitest';
import { LarkSpreadsheetValuesTool } from './lark-spreadsheet-values.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

describe('LarkSpreadsheetValuesTool', () => {
    it('is registered as a read-only tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.lark.spreadsheet.values');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.lark.spreadsheet.values');
    });

    it('forwards spreadsheet_token, range and render options to backend', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({
                spreadsheet_token: 'shtcn1',
                revision: 3,
                value_range: {
                    major_dimension: 'ROWS',
                    range: 'sxj5ws!A1:B2',
                    revision: 3,
                    values: [['name', 'age'], ['alice', '18']],
                },
            }),
        };

        const response = await new LarkSpreadsheetValuesTool(api as never).handle({
            spreadsheet_token: 'shtcn1',
            range: 'sxj5ws!A1:B2',
            value_render_option: 'ToString',
            date_time_render_option: 'FormattedString',
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/lark-spreadsheet-values:search', {
            spreadsheet_token: 'shtcn1',
            range: 'sxj5ws!A1:B2',
            value_render_option: 'ToString',
            date_time_render_option: 'FormattedString',
        });
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text).result.value_range.values[1][0]).toBe('alice');
    });

    it('rejects missing range before calling backend', async () => {
        const api = { request: vi.fn() };
        const response = await new LarkSpreadsheetValuesTool(api as never).handle({
            spreadsheet_token: 'shtcn1',
        });
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});
