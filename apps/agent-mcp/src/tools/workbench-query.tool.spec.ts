import { describe, expect, it, vi } from 'vitest';
import { WorkbenchQueryTool } from './workbench-query.tool';
import { WorkItemGetTool } from './work-item-get.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

const boardPayload = {
    columns: [{
        status: 'in_progress',
        status_label: '进行中',
        count: 1,
        rows: [{
            kind: 'bug',
            title: '登录报错',
            status: 'in_progress',
            status_label: '进行中',
            overdue_hint: false,
            has_materials: false,
            bug_no: 'BUG-2741',
            severity: 'major',
            severity_label: '主要',
            group_key: 'REQ-3774',
            requirement: { id: 'req-1', no: 'REQ-3774', title: 'MCP 优化' },
        }],
    }],
    generated_at: '2026-09-10T04:00:00Z',
};

const mentionsPayload = {
    items: [{
        comment_id: 'c-1',
        object: { type: 'requirement', id: 'req-1', no: 'REQ-3774', title: 'MCP 优化' },
        author: { id: 'u-1', name: 'Jory' },
        excerpt: '@我 看一下',
        created_at: '2026-09-10T04:00:00Z',
        read: false,
    }],
    unread_count: 1,
};

describe('WorkbenchQueryTool', () => {
    it('part=board 不传 status 时请求体为空，取的是页面打开时的四列', async () => {
        const api = { request: vi.fn().mockResolvedValue(boardPayload) };
        const tool = new WorkbenchQueryTool(api as never);

        const result = await tool.handle({ part: 'board' });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/workbench/board:query', {});
        expect(result.isError).toBeFalsy();
    });

    it('part=board 带 status/cursor/page_size 时逐字透传', async () => {
        const api = { request: vi.fn().mockResolvedValue(boardPayload) };
        const tool = new WorkbenchQueryTool(api as never);

        await tool.handle({ part: 'board', status: 'in_progress', cursor: 'cur-1', page_size: 50 });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/workbench/board:query', {
            status: 'in_progress', cursor: 'cur-1', page_size: 50,
        });
    });

    it('Bug 卡的编号与严重级别已经摊到行上，不必再下钻一层', async () => {
        const api = { request: vi.fn().mockResolvedValue(boardPayload) };
        const tool = new WorkbenchQueryTool(api as never);

        const result = await tool.handle({ part: 'board' });
        const payload = JSON.parse((result.content[0] as { text: string }).text);

        expect(payload.result.columns[0].rows[0]).toMatchObject({
            kind: 'bug', bug_no: 'BUG-2741', severity_label: '主要', group_key: 'REQ-3774',
        });
    });

    it('part=mentions 走另一条只读端点', async () => {
        const api = { request: vi.fn().mockResolvedValue(mentionsPayload) };
        const tool = new WorkbenchQueryTool(api as never);

        const result = await tool.handle({ part: 'mentions' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/workbench/mentions');
        const payload = JSON.parse((result.content[0] as { text: string }).text);
        expect(payload.result.unread_count).toBe(1);
    });

    it('看板参数传给 mentions 是入参错误，不静默忽略', async () => {
        const api = { request: vi.fn() };
        const tool = new WorkbenchQueryTool(api as never);

        const result = await tool.handle({ part: 'mentions', status: 'in_progress' });

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it.each([
        {},
        { part: 'unknown' },
        { part: 'board', status: 'archived' },
        // 「我的」由服务端定，本工具没有 user_id 这个入参。
        { part: 'board', user_id: 'u-1' },
    ])('拒绝非契约入参：%o', async (input) => {
        const api = { request: vi.fn() };
        const tool = new WorkbenchQueryTool(api as never);

        const result = await tool.handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('describe 写明「我的」由服务端定，并指路查别人用哪个工具', () => {
        const tool = new WorkbenchQueryTool({ request: vi.fn() } as never);
        expect(tool.description).toContain('没有 user_id 参数');
        expect(tool.description).toContain('codrive.work_item.search');
    });
});

describe('WorkItemGetTool', () => {
    const detail = {
        work_item_id: 'wi-1',
        title: '写技术方案',
        description: '正文',
        work_item_type: 'task',
        status: 'in_progress',
        status_label: '进行中',
        readiness: 'ready',
        node: { node_id: 'node-1', node_code: 'design_2', title: '方案设计' },
        blocked_by: [],
        final_artifacts: [{ artifact_id: 'art-1', file_name: 'design.md' }],
    };

    it('按稳定 ID 直读，路径经过转义', async () => {
        const api = { request: vi.fn().mockResolvedValue(detail) };
        const tool = new WorkItemGetTool(api as never);

        const result = await tool.handle({ work_item: 'wi-1' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/work-items/wi-1');
        const payload = JSON.parse((result.content[0] as { text: string }).text);
        expect(payload.result.node).toEqual({ node_id: 'node-1', node_code: 'design_2', title: '方案设计' });
    });

    it('返回的不是请求指名的那一条时拒绝，不把别的工作项当成本次结果', async () => {
        const api = { request: vi.fn().mockResolvedValue({ ...detail, work_item_id: 'wi-other' }) };
        const tool = new WorkItemGetTool(api as never);

        const result = await tool.handle({ work_item: 'wi-1' });

        expect(result.isError).toBe(true);
    });

    it('describe 指明产物正文要走 artifact.get', () => {
        const tool = new WorkItemGetTool({ request: vi.fn() } as never);
        expect(tool.description).toContain('codrive.artifact.get');
    });

    it('两个新工具都登记在主目录、且都不在写目录', () => {
        for (const name of ['codrive.work_item.get', 'codrive.workbench.query']) {
            expect(AGENT_MCP_TOOL_NAMES).toContain(name);
            expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain(name);
        }
    });
});
