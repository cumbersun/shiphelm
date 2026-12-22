import { describe, expect, it, vi } from 'vitest';
import { LarkSpreadsheetSheetsTool } from './lark-spreadsheet-sheets.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

describe('LarkSpreadsheetSheetsTool', () => {
    it('is registered as a read-only tool', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.lark.spreadsheet.sheets');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain('codrive.lark.spreadsheet.sheets');
    });

    it('forwards spreadsheet_token to backend', async () => {
        const api = {
            request: vi.fn().mockResolvedValue({
                spreadsheet_token: 'shtcn1',
                sheets: [{
                    sheet_id: 'sxj5ws',
                    title: 'Sheet1',
                    index: 0,
                    hidden: false,
                    resource_type: 'sheet',
                    grid_properties: {
                        frozen_row_count: 0,
                        frozen_column_count: 0,
                        row_count: 200,
                        column_count: 20,
                    },
                }],
                total: 1,
            }),
        };

        const response = await new LarkSpreadsheetSheetsTool(api as never).handle({
            spreadsheet_token: 'shtcn1',
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/lark-spreadsheet-sheets:search', {
            spreadsheet_token: 'shtcn1',
        });
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text).result.sheets[0].title).toBe('Sheet1');
    });

    it('rejects missing spreadsheet_token before calling backend', async () => {
        const api = { request: vi.fn() };
        const response = await new LarkSpreadsheetSheetsTool(api as never).handle({});
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});
