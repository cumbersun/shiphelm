import { describe, expect, it, vi } from 'vitest';
import { RequirementContextTool } from './requirement-context.tool';
import { requirementContextResult } from './read-result';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { mcpOutputSchemaForTool } from './tool-output-schema';
import { toToolResult } from './result';

describe('RequirementContextTool', () => {
    it('uses the stable tool name and reads requirement context', async () => {
        const api = {
            request: vi.fn().mockResolvedValue(requirementContext()),
        };
        const tool = new RequirementContextTool(api as never);

        expect(tool.name).toBe('codrive.requirement.context');
        const response = await tool.handle({ requirement_id: 'req-1' });

        expect(api.request).toHaveBeenCalledWith(
            'GET',
            '/api/agent/requirements/req-1/context',
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            status: 'succeeded',
            result: { requirement: { id: 'req-1' } },
        });
    });

    it('forwards allowlisted include sections as one encoded query value', async () => {
        const api = {
            request: vi.fn().mockResolvedValue(requirementContext()),
        };
        const tool = new RequirementContextTool(api as never);

        await tool.handle({
            requirement_id: 'r1',
            include_sections: ['nodes', 'work_items'],
        });

        expect(api.request).toHaveBeenCalledWith(
            'GET',
            '/api/agent/requirements/r1/context?include_sections=nodes%2Cwork_items',
        );
    });

    it('rejects unknown include sections before calling the backend', async () => {
        const api = {
            request: vi.fn(),
        };
        const tool = new RequirementContextTool(api as never);

        const response = await tool.handle({
            requirement_id: 'r1',
            include_sections: ['raw_extra'],
        });

        expect(api.request).not.toHaveBeenCalled();
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'VALIDATION_FAILED' },
        });
    });

    it('rejects unknown top-level fields before calling the backend', async () => {
        const api = { request: vi.fn() };
        const tool = new RequirementContextTool(api as never);
        const response = await tool.handle({ requirement_id: 'r1', raw_context: true });
        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('passes through current_node_title/current_node_status when the backend provides them (T87)', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            requirement: {
                ...context.requirement,
                current_node_title: '需求信息审查',
                current_node_status: 'active',
            },
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: 'req-1' });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { requirement: { current_node_title: '需求信息审查', current_node_status: 'active' } },
        });
    });

    // 2026-09-11：线上反馈"MCP 说待办、页面显示进行中"。平台口径是"节点下有任务在进行中，
    // 节点才是进行中"，所以 pending 表示"流程已到这一节点、还没有任务启动"。
    // 只给一个状态码模型只能二选一，必须把执行证据一并透出。
    it('透出当前节点的执行证据与状态标签，让模型能区分"流程到了"和"真的开工了"', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            requirement: {
                ...context.requirement,
                current_node_title: '需求开发',
                current_node_status: 'pending',
                current_node_status_label: '待开始',
                current_node: {
                    title: '需求开发',
                    status: 'pending',
                    status_label: '待开始',
                    node_id: 'node-dev',
                    node_code: 'design_2',
                    started_at: '',
                    execution: { tasks_total: 2, tasks_pending: 2, tasks_in_progress: 0, tasks_completed: 0 },
                    planned_start: '2026-09-07',
                    planned_end: '2026-09-17',
                    tasks: [{ id: 'task-dev', title: '开发任务', status: 'pending', assignee_user_id: 'bill', assignee_name: 'Bill-BE-TST', planned_start: '2026-09-07', planned_end: '2026-09-17' }],
                },
                flow_nodes: [
                    { title: '需求新建', status: 'done', status_label: '已完成' },
                    { title: '需求开发', status: 'pending', status_label: '待开始', is_current: true },
                ],
            },
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: 'req-1' });
        const payload = JSON.parse(response.content[0].text);

        expect(payload.ok).toBe(true);
        const current = payload.result.requirement.current_node;
        // 执行计数必须原样透出：全 0 的 in_progress 正是"流程到了但没人开工"的证据。
        expect(current.execution).toEqual({ tasks_total: 2, tasks_pending: 2, tasks_in_progress: 0, tasks_completed: 0 });
        expect(current.planned_start).toBe('2026-09-07');
        expect(requirementContextResult.parse(payload.result).requirement.current_node?.tasks).toEqual([{ id: 'task-dev', title: '开发任务', status: 'pending', assignee_user_id: 'bill', assignee_name: 'Bill-BE-TST', planned_start: '2026-09-07', planned_end: '2026-09-17' }]);
        expect(current.status_label).toBe('待开始');
        // 当前节点要在流程序列里标出来，模型不必自己找"第一个非 done"。
        expect(payload.result.requirement.flow_nodes[1].is_current).toBe(true);
        expect(payload.result.requirement.flow_nodes[0].status_label).toBe('已完成');
    });

    it('REQ-10096: SDK discovery and call preserve task dates and readable owners', async () => {
        const task = { id: 'task-dev', requirement_id: 'req-1', node_id: 'node-dev', type: 'operation', title: '开发任务', assignee_user_id: 'bill', assignee_name: 'Bill-BE-TST', status: 'pending', planned_start_at: '2026-11-09T16:00:00Z', planned_end_at: '2026-11-11T15:59:59Z', planned_start_date: '2026-11-10', planned_end_date: '2026-11-11', estimate_days: 2, started_at: null, completed_at: null, updated_at: '2026-11-01T00:00:00Z' };
        const tool = new RequirementContextTool({ request: vi.fn().mockResolvedValue({ ...requirementContext(), work_items: [task] }) } as never);
        const server = new McpServer({ name: 'schedule-test', version: '1' });
        const register = server.registerTool.bind(server) as unknown as (name: string, config: { inputSchema: typeof tool.inputSchema; outputSchema: ReturnType<typeof mcpOutputSchemaForTool> }, handler: () => Promise<ReturnType<typeof toToolResult>>) => void;
        register(tool.name, { inputSchema: tool.inputSchema, outputSchema: mcpOutputSchemaForTool(tool.name) }, () => tool.handle({ requirement_id: 'req-1', include_sections: ['work_items'] }));
        const client = new Client({ name: 'schedule-client', version: '1' });
        const [st, ct] = InMemoryTransport.createLinkedPair();
        try {
            await server.connect(st); await client.connect(ct);
            await client.listTools();
            const result = await client.callTool({ name: tool.name, arguments: { requirement_id: 'req-1', include_sections: ['work_items'] } });
            expect(result.isError).not.toBe(true);
            expect(result.structuredContent).toMatchObject({ ok: true, result: { work_items: [task] } });
        } finally { await client.close(); await server.close(); }
    });

    it('describe 要求把流程位置、是否开工、排期分开讲', () => {
        const describe = new RequirementContextTool({} as never).description;
        expect(describe).toContain('tasks_in_progress>0');
        expect(describe).toContain('current_node.title');
        expect(describe).toContain('status_label');
    });

    // REQ-2847：后端 resolveAgentRequirementRef 允许直接传 REQ-XXXX，
    // 返回体里的 requirement.id 是换算后的稳定 ID。回参校验若还拿它跟入参比，
    // 一条完全合法的响应会被判成串号，编号入参等于白开。
    it('accepts a REQ-XXXX number and does not mistake the resolved id for a mismatch', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            requirement: { ...context.requirement, id: 'uuid-2847', requirement_no: 'REQ-2847' },
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: 'REQ-2847' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/requirements/REQ-2847/context');
        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { requirement: { id: 'uuid-2847', requirement_no: 'REQ-2847' } },
        });
    });

    // 用户口语里常常只报数字；后端能解析，回参校验也必须认，否则合法响应被判成串号。
    it('accepts a bare number and matches it against the requirement number', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            requirement: { ...context.requirement, id: 'uuid-2065', requirement_no: 'REQ-2065' },
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: '2065' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/requirements/2065/context');
        expect(response.isError).toBeUndefined();
    });

    it('matches the requirement number case-insensitively', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            requirement: { ...context.requirement, id: 'uuid-2847', requirement_no: 'REQ-2847' },
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: 'req-2847' });

        expect(response.isError).toBeUndefined();
    });

    // 编号入参放开后，串号保护不能跟着失效：返回的是另一条需求就必须报错。
    it('still fails closed when the backend answers with a different requirement number', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            requirement: { ...context.requirement, id: 'uuid-9999', requirement_no: 'REQ-9999' },
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: 'REQ-2847' });

        expect(response.isError).toBe(true);
    });

    // 稳定 ID 入参的串号保护保持原样：ID 和编号都对不上才算串号。
    it('still fails closed when the backend answers with a different stable id', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            requirement: { ...context.requirement, id: 'req-other', requirement_no: 'REQ-OTHER' },
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: 'req-1' });

        expect(response.isError).toBe(true);
    });

    it('documents that the requirement number is accepted', () => {
        const tool = new RequirementContextTool({} as never);

        expect(tool.inputSchema.requirement_id.description).toContain('REQ-XXXX');
        expect(tool.description).toContain('REQ-XXXX');
    });

    it('fails closed when the backend omits stable node ids', async () => {
        const context = requirementContext();
        const api = { request: vi.fn().mockResolvedValue({
            ...context,
            phases: [{
                id: 'phase-1', code: 'BUILD', name: 'Build', status: 'active', progress_percent: 0,
                cards: [{ id: '', code: 'V1', name: 'Review', status: 'pending' }],
            }],
        }) };

        const response = await new RequirementContextTool(api as never).handle({ requirement_id: 'req-1' });

        expect(response.isError).toBe(true);
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            error: { code: 'INTERNAL_ERROR' },
        });
    });
});

function requirementContext() {
    return {
        requirement: {
            id: 'req-1', requirement_no: 'REQ-1', title: 'Requirement', description: '',
            priority: 'P1', status: 'in_progress', current_phase_code: 'BUILD',
            project: { id: 'project-1', name: 'Project' },
            space: { id: 'space-1', name: 'Space' },
            business: { id: 'business-1', name: 'Business' },
            creator: { id: 'user-1', name: 'User' }, updated_at: '2026-07-16T00:00:00Z',
        },
        members: [], phases: [], nodes: [], work_items: [], blockers: [], recent_changes: [],
    };
}

// REQ-3774 G-1：node 参数与四个节点分段。
describe('RequirementContextTool node sections', () => {
    it('不传 node 时请求串与本次改动之前完全一致', async () => {
        const api = { request: vi.fn().mockResolvedValue(requirementContext()) };
        const tool = new RequirementContextTool(api as never);

        await tool.handle({ requirement_id: 'req-1', include_sections: ['nodes'] });

        expect(api.request).toHaveBeenCalledWith(
            'GET', '/api/agent/requirements/req-1/context?include_sections=nodes');
    });

    it('完全不给参数时也不多出一个空查询串', async () => {
        const api = { request: vi.fn().mockResolvedValue(requirementContext()) };
        const tool = new RequirementContextTool(api as never);

        await tool.handle({ requirement_id: 'req-1' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/requirements/req-1/context');
    });

    it('传 node 时随节点分段一起下发', async () => {
        const api = { request: vi.fn().mockResolvedValue(requirementContext()) };
        const tool = new RequirementContextTool(api as never);

        await tool.handle({
            requirement_id: 'req-1',
            node: 'design_2',
            include_sections: ['nodes', 'node_progress'],
        });

        const [, path] = api.request.mock.calls[0];
        expect(path).toContain('include_sections=nodes%2Cnode_progress');
        expect(path).toContain('node=design_2');
    });

    it('describe 指明改派前先读 node_progress', () => {
        const tool = new RequirementContextTool({ request: vi.fn() } as never);
        // codrive.node.assign 是整体替换语义，不先读现有成员就会把原有的人顶掉。
        expect(tool.description).toContain('node_progress');
        expect(tool.description).toContain('codrive.node.assign');
    });
});
