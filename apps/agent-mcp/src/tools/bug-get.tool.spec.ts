import { describe, expect, it, vi } from 'vitest';
import { BugGetTool } from './bug-get.tool';
import { AGENT_MCP_TOOL_NAMES } from './tool-catalog';

describe('BugGetTool', () => {
    it('is registered as a read tool under a stable name', () => {
        const tool = new BugGetTool({} as never);

        expect(tool.name).toBe('codrive.bug.get');
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.bug.get');
    });

    it('reads a bug by its stable id', async () => {
        const api = { request: vi.fn().mockResolvedValue(bugDetail()) };

        const response = await new BugGetTool(api as never).handle({ bug: 'bug-1' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/bugs/bug-1');
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { id: 'bug-1', bug_no: 'BUG-101', description: '登录后白屏，控制台报 500' },
        });
    });

    it('reads a bug by its BUG-XXXX number', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            ...bugDetail(), status: 'closed', resolution_reason: 'duplicate', note: '筛选缓存未失效',
        }) };

        const response = await new BugGetTool(api as never).handle({ bug: 'BUG-101' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/bugs/BUG-101');
        expect(response.isError).toBeUndefined();
        expect(response.structuredContent?.result).toMatchObject({
            resolution_reason: 'duplicate', note: '筛选缓存未失效',
        });
    });

    it('accepts a bare number and matches it against the bug number', async () => {
        const api = { request: vi.fn().mockResolvedValue(bugDetail()) };

        const response = await new BugGetTool(api as never).handle({ bug: '101' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/bugs/101');
        expect(response.isError).toBeUndefined();
    });

    it('rejects a malformed resolution result from the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ ...bugDetail(), resolution_reason: 42 }) };

        const response = await new BugGetTool(api as never).handle({ bug: 'bug-1' });

        expect(response.isError).toBe(true);
    });

    it('matches the bug number case-insensitively', async () => {
        const api = { request: vi.fn().mockResolvedValue(bugDetail()) };

        const response = await new BugGetTool(api as never).handle({ bug: 'bug-101' });

        expect(response.isError).toBeUndefined();
    });

    // 串号保护：ID 和编号都对不上才算串号，任一对得上都是合法响应。
    it('fails closed when the backend answers with a different bug', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            ...bugDetail(), id: 'bug-999', bug_no: 'BUG-999',
        }) };

        const response = await new BugGetTool(api as never).handle({ bug: 'BUG-101' });

        expect(response.isError).toBe(true);
    });

    // 正文字段是本工具存在的全部理由，缺了就必须失败而不是静默返回半份数据。
    it('fails closed when the backend omits the description body', async () => {
        const { description: _dropped, ...withoutDescription } = bugDetail();
        const api = { request: vi.fn().mockResolvedValue(withoutDescription) };

        const response = await new BugGetTool(api as never).handle({ bug: 'bug-1' });

        expect(response.isError).toBe(true);
    });

    it('rejects unknown top-level fields before calling the backend', async () => {
        const api = { request: vi.fn() };

        const response = await new BugGetTool(api as never).handle({ bug: 'bug-1', raw: true });

        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('warns the model away from answering content questions out of bug.search', () => {
        const tool = new BugGetTool({} as never);

        expect(tool.description).toContain('BUG-XXXX');
        expect(tool.description).toContain('codrive.bug.search');
    });
});

function bugDetail() {
    return {
        id: 'bug-1', bug_no: 'BUG-101', title: '登录失败',
        severity: 'critical', severity_label: '严重',
        bug_type: 'function', bug_type_label: '功能',
        status: 'new', status_label: '新建',
        description: '登录后白屏，控制台报 500',
        expected_result: '正常进入首页', actual_result: '白屏',
        client_type: ['web'],
        created_at: '2026-09-01T00:00:00Z', updated_at: '2026-09-02T00:00:00Z',
        attachments: [{ id: 'att-1', file_name: 'screenshot.png', created_at: '2026-09-01T00:00:00Z' }],
    };
}
