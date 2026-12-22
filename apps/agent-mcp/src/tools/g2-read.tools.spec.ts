import { describe, expect, it, vi } from 'vitest';
import { ScheduleQueryTool } from './schedule-query.tool';
import { TaskSearchTool } from './task-search.tool';
import { EnumListTool } from './enum-list.tool';
import { IterationListTool } from './reference-extra.tools';
import { RequirementContextTool } from './requirement-context.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

const WORK_ITEM = '2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb';

describe('TaskSearchTool', () => {
    const listPayload = {
        items: [{ task_id: 't-1', task_no: 'TASK-1', status: 'failed', status_label: '执行失败' }],
        page: 1, page_size: 20, total: 1,
    };

    it('按工作项列时透传状态与分页', async () => {
        const api = { request: vi.fn().mockResolvedValue(listPayload) };
        await new TaskSearchTool(api as never).handle({
            work_item: WORK_ITEM, status: 'failed', page: 2, page_size: 50,
        });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/tasks:search', {
            work_item: WORK_ITEM, status: 'failed', page: 2, page_size: 50,
        });
    });

    it('按任务号查单条时只发 task', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], page: 1, page_size: 1, total: 0 }) };
        await new TaskSearchTool(api as never).handle({ task: 'TASK-1' });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/tasks:search', { task: 'TASK-1' });
    });

    it.each([
        {},
        // 两个都传说明模型没想清楚要哪一种用法，两种返回体本来就不同。
        { work_item: WORK_ITEM, task: 'TASK-1' },
        // 单条查询不接受分页。
        { task: 'TASK-1', page: 2 },
    ])('拒绝含糊的用法：%o', async (input) => {
        const api = { request: vi.fn() };
        const result = await new TaskSearchTool(api as never).handle(input as Record<string, unknown>);
        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('describe 说明只有单条查询才给报错正文，并指路产物正文', () => {
        const tool = new TaskSearchTool({ request: vi.fn() } as never);
        expect(tool.description).toContain('error_message');
        expect(tool.description).toContain('codrive.artifact.get');
    });
});

describe('ScheduleQueryTool', () => {
    const payload = (scope: string) => ({ scope, items: [], dates: [] });

    it('my_nodes 不接受任何指定别人的参数', async () => {
        const api = { request: vi.fn().mockResolvedValue(payload('my_nodes')) };
        await new ScheduleQueryTool(api as never).handle({ scope: 'my_nodes' });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/schedules:query', { scope: 'my_nodes' });
    });

    it('requirement_nodes 透传需求引用', async () => {
        const api = { request: vi.fn().mockResolvedValue(payload('requirement_nodes')) };
        await new ScheduleQueryTool(api as never).handle({ scope: 'requirement_nodes', requirement: 'REQ-3774' });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/schedules:query', {
            scope: 'requirement_nodes', requirement: 'REQ-3774',
        });
    });

    it('逐负责人排期、东八区日期和逐任务明细完整透传', async () => {
        const items = [{
            node: { node_id: 'node-1', node_code: 'P2', title: '竞品分析' },
            assignee: { id: 'owner-1', name: 'Bill' },
            planned_start: '2026-05-10T16:00:00Z', planned_end: '2026-05-12T15:59:59Z',
            planned_start_date: '2026-05-11', planned_end_date: '2026-05-12',
            tasks: [{ id: 'task-1', title: '分析', status: 'pending',
                assignee_user_id: 'owner-1', assignee_name: 'Bill',
                planned_start: '2026-05-11', planned_end: '2026-05-12' },
            { id: 'task-2', title: '尚未排期', status: 'pending',
                assignee_user_id: 'owner-1', assignee_name: 'Bill', planned_start: '', planned_end: '' }],
        }];
        const api = { request: vi.fn().mockResolvedValue({ scope: 'requirement_nodes', items, dates: [] }) };
        const result = await new ScheduleQueryTool(api as never).handle({ scope: 'requirement_nodes', requirement: 'REQ-51' });
        expect(result.isError).not.toBe(true);
        expect(result.structuredContent).toMatchObject({ result: { items } });
        expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({ result: { items } });
    });

    it('拒绝类型错误的逐任务排期，避免把坏数据交给模型', async () => {
        const api = { request: vi.fn().mockResolvedValue({ scope: 'requirement_nodes', dates: [],
            items: [{ tasks: [{ id: 'task-1', planned_start: 123 }] }] }) };
        const result = await new ScheduleQueryTool(api as never).handle({ scope: 'requirement_nodes', requirement: 'REQ-51' });
        expect(result.isError).toBe(true);
    });

    it('user_busy 带上日期区间', async () => {
        const api = { request: vi.fn().mockResolvedValue(payload('user_busy')) };
        await new ScheduleQueryTool(api as never).handle({
            scope: 'user_busy', user: 'u-1', from: '2026-09-01', to: '2026-09-30',
        });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/schedules:query', {
            scope: 'user_busy', user: 'u-1', from: '2026-09-01', to: '2026-09-30',
        });
    });

    it('返回的 scope 与请求对不上时拒绝', async () => {
        const api = { request: vi.fn().mockResolvedValue(payload('my_nodes')) };
        const result = await new ScheduleQueryTool(api as never).handle({
            scope: 'requirement_nodes', requirement: 'REQ-3774',
        });
        expect(result.isError).toBe(true);
    });

    it.each([
        // PRD 验收 29：缺必填参数当场报错，不打到后端才发现。
        { scope: 'requirement_nodes' },
        { scope: 'user_busy' },
        // my_nodes 没有"看别人"的入口。
        { scope: 'my_nodes', user: 'u-1' },
        { scope: 'unknown' },
    ])('拒绝缺参或越权形状的入参：%o', async (input) => {
        const api = { request: vi.fn() };
        const result = await new ScheduleQueryTool(api as never).handle(input as Record<string, unknown>);
        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('describe 说明「我的」由服务端定', () => {
        const tool = new ScheduleQueryTool({ request: vi.fn() } as never);
        expect(tool.description).toContain('由服务端按登录用户定');
    });
});

describe('G-2 扩参', () => {
    it('enum.list 可以带 tags 与 space_id', async () => {
        const api = { request: vi.fn().mockResolvedValue({ fields: [], tags: [] }) };
        await new EnumListTool(api as never).handle({
            entity_type: 'requirement', keys: ['tags'], space_id: 'sp-1',
        });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/enums:search', {
            entity_type: 'requirement', keys: ['tags'], space_id: 'sp-1',
        });
    });

    it('iteration.list 可以带 include_phases', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, iterations: [] }) };
        await new IterationListTool(api as never).handle({ include_phases: true });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/iterations:search', { include_phases: true });
    });

    it('requirement.context 的 extended 不需要配 node', async () => {
        const api = { request: vi.fn().mockResolvedValue({ requirement: { id: 'req-1', requirement_no: 'REQ-1' } }) };
        await new RequirementContextTool(api as never).handle({
            requirement_id: 'req-1', include_sections: ['extended'],
        });
        const [, path] = api.request.mock.calls[0];
        expect(path).toContain('include_sections=extended');
        expect(path).not.toContain('node=');
    });

    it('两个新工具都是只读，登记在主目录不在写目录', () => {
        for (const name of ['codrive.task.search', 'codrive.schedule.query']) {
            expect(AGENT_MCP_TOOL_NAMES).toContain(name);
            expect(AGENT_MCP_WRITE_TOOL_NAMES).not.toContain(name);
        }
    });
});
