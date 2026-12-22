import { describe, expect, it, vi } from 'vitest';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { mcpOutputSchemaForTool } from './tool-output-schema';
import type { McpToolResult } from './mcp-tool.interface';
import { AgentApiError } from '../backend/agent-api-error';
import { RequirementListTool } from './requirement-list.tool';

describe('RequirementListTool', () => {
    const userID = '11111111-1111-4111-8111-111111111111';

    it('uses the stable name and posts the exact snake_case filters', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, requirements: [] }) };
        const tool = new RequirementListTool(api as never);

        const result = await tool.handle({
            user_id: ` ${userID} `,
            space_id: ' space-1 ',
            statuses: ['in_progress', 'completed'],
            priorities: ['P0', 'P1'],
            title: ' codr ',
            keyword: 'REQ-1744',
            project_id: ' project-1 ',
            available_for_project: ' project-target ',
            project_name: ' 工作台 ',
            limit: 10,
        });

        expect(tool.name).toBe('codrive.requirement.list');
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirements:search', {
            user_id: ` ${userID} `,
            space_id: ' space-1 ',
            statuses: ['in_progress', 'completed'],
            priorities: ['P0', 'P1'],
            title: ' codr ',
            keyword: 'REQ-1744',
            project_id: ' project-1 ',
            available_for_project: ' project-target ',
            project_name: ' 工作台 ',
            limit: 10,
        });
        const envelope = JSON.parse(result.content[0].text);
        expect(envelope).toMatchObject({ ok: true, status: 'succeeded' });
        expect(envelope).not.toHaveProperty('change_records');
        expect(envelope).not.toHaveProperty('next_chips');
    });

    // REQ-3774 G-2 R8：summary_only 透传，且 summary 形状被 schema 接受。
    it('forwards summary_only and accepts a summary-shaped result', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            total: 3, truncated: false, requirements: [],
            summary: {
                total: 3,
                by_status: [{ key: 'in_progress', label: '进行中', count: 2 }, { key: 'completed', label: '已完成', count: 1 }, { key: 'terminated', label: '已终止', count: 0 }],
                by_priority: [{ key: 'P0', label: 'P0', count: 0 }, { key: 'P1', label: 'P1', count: 3 }],
            },
        }) };
        const tool = new RequirementListTool(api as never);

        const result = await tool.handle({ space_id: 'space-1', summary_only: true });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirements:search', { space_id: 'space-1', summary_only: true });
        const envelope = JSON.parse(result.content[0].text);
        expect(envelope.ok).toBe(true);
        expect(envelope.result.summary.by_status[2]).toEqual({ key: 'terminated', label: '已终止', count: 0 });
    });

    // REQ-3732 8.4：默认条数只由后端一处定义（agentRequirementListDefaultLimit），
    // MCP 层不再硬塞 limit:10——两边各写一个默认值，改任何一处另一处都不会跟着动。
    it('leaves the default page size to the backend instead of injecting one', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, requirements: [] }) };
        const tool = new RequirementListTool(api as never);

        await tool.handle({});

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirements:search', {});
    });

    it('rejects the removed mine filter', async () => {
        const api = { request: vi.fn() };
        const tool = new RequirementListTool(api as never);

        const invalid = await tool.handle({ mine: true });
        expect(JSON.parse(invalid.content[0].text)).toMatchObject({
            ok: false, error: { code: 'VALIDATION_FAILED' },
        });
        expect(api.request).not.toHaveBeenCalled();
    });

    it('forwards distinct updated-at and expected-go-live ranges', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, requirements: [] }) };
        const tool = new RequirementListTool(api as never);
        const input = {
            updated_at_from: '2026-06-01',
            updated_at_to: '2026-06-30',
            expected_go_live_from: '2026-07-01',
            expected_go_live_to: '2026-07-31',
        };

        await tool.handle(input);
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirements:search', { ...input });

        const reversed = {
            expected_go_live_from: '2026-08-01',
            expected_go_live_to: '2026-07-31',
        };
        await tool.handle(reversed);
        expect(api.request).toHaveBeenNthCalledWith(2, 'POST', '/api/agent/requirements:search', { ...reversed });
    });

    it('rejects unknown transport fields', async () => {
        const api = { request: vi.fn() };
        const tool = new RequirementListTool(api as never);
        for (const input of [{ page: 1 }, { page_size: 20 }, { pageSize: 20 }]) {
            const response = await tool.handle(input);
            expect(JSON.parse(response.content[0].text)).toMatchObject({
                ok: false,
                error: { code: 'VALIDATION_FAILED' },
            });
        }
        expect(api.request).not.toHaveBeenCalled();
    });

    it('delegates candidate limit bounds to the Agent backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, requirements: [] }) };
        const tool = new RequirementListTool(api as never);

        await tool.handle({ available_for_project: 'project-1', limit: 0 });
        await tool.handle({ available_for_project: 'project-1', limit: 101 });

        expect(api.request).toHaveBeenNthCalledWith(1, 'POST', '/api/agent/requirements:search', {
            available_for_project: 'project-1', limit: 0,
        });
        expect(api.request).toHaveBeenNthCalledWith(2, 'POST', '/api/agent/requirements:search', {
            available_for_project: 'project-1', limit: 101,
        });
    });

    it('rejects unsupported requirement statuses before calling the backend', async () => {
        const api = { request: vi.fn() };
        const tool = new RequirementListTool(api as never);

        for (const statuses of [['进行中'], ['blocked']]) {
            const response = await tool.handle({ statuses });
            expect(JSON.parse(response.content[0].text)).toMatchObject({
                ok: false,
                error: { code: 'VALIDATION_FAILED' },
            });
        }
        expect(api.request).not.toHaveBeenCalled();
    });

    it('delegates requirement filter limits to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, requirements: [] }) };
        const tool = new RequirementListTool(api as never);
        const inputs = [
            { statuses: [] },
            { statuses: ['in_progress', 'completed', 'terminated', 'completed'] },
            { priorities: [] },
            { priorities: ['P9'] },
            { priorities: ['P0', 'P1', 'P2', 'P3', 'P0'] },
            { user_id: ' ' },
            { user_id: '测试-PM' },
            { project_id: 'p'.repeat(129) },
            { title: '题'.repeat(201) },
            { project_name: '项'.repeat(201) },
        ];

        for (const input of inputs) {
            const response = await tool.handle(input);
            expect(response.isError).toBeUndefined();
        }
        expect(api.request).toHaveBeenCalledTimes(inputs.length);
    });
});

describe('REQ-3732 8.2/8.3：翻页与完成时间过滤', () => {
    it('forwards cursor and the completed/released ranges untouched', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, requirements: [], next_cursor: 'next-token' }) };
        const tool = new RequirementListTool(api as never);
        const input = {
            completed_at_from: '2026-07-01',
            completed_at_to: '2026-09-30',
            released_at_from: '2026-07-01',
            released_at_to: '2026-09-30',
            cursor: 'prev-token',
            limit: 100,
        };

        const result = await tool.handle(input);

        // zod 会把 schema 里没声明的字段静默剥掉，所以这条断言同时也是
        // "四个新入参与 cursor 都真的进了 schema" 的守卫。
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirements:search', { ...input });

        // next_cursor 必须能回到模型手里，否则翻页永远停在第一页。
        const envelope = JSON.parse(result.content[0].text);
        expect(envelope.result.next_cursor).toBe('next-token');
    });

    it('documents the date format with a concrete example', () => {
        const tool = new RequirementListTool({ request: vi.fn() } as never);
        const describe = (tool.inputSchema as Record<string, { description?: string }>);
        for (const field of ['completed_at_from', 'completed_at_to', 'released_at_from', 'released_at_to', 'updated_at_from', 'expected_go_live_to']) {
            const text = describe[field]?.description ?? (describe[field] as never as { _def?: { description?: string } })?._def?.description ?? '';
            expect(text, `${field} 的 describe 必须带格式样例，否则模型会拿 2026/07/01 去猜`).toContain('2026-07-01');
        }
    });
});


describe('RequirementListTool PMO statistics', () => {
    it('forwards cross-space dimension filters and preserves cross-tab counts without detail rows', async () => {
        const input = { summary_only: true, all_visible_spaces: true,
            complexities: ['L2', 'L3'], workflow_statuses: ['预发测试中', '发布中', 'completed'],
            group_by: ['lead_business', 'complexity', 'workflow_status'],
            released_date_from: '2026-10-23', released_date_to: '2026-11-05' };
        const groups = [{ dimensions: { lead_business: { key: 'biz-a', label: '业务A' },
            complexity: { key: 'L2', label: 'L2' }, workflow_status: { key: 'completed', label: '已完成' } }, count: 153 }];
        const api = { request: vi.fn().mockResolvedValue({ total: 153, requirements: [], truncated: false,
            summary: { total: 153, by_status: [], group_by: input.group_by, groups } }) };
        const result = await new RequirementListTool(api as never).handle(input);
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirements:search', input);
        const envelope = JSON.parse(result.content[0].text);
        expect(envelope.result.requirements).toEqual([]);
        expect(envelope.result.summary.groups).toEqual(groups);
        expect(envelope.result.summary.group_by).toEqual(input.group_by);
    });
});


describe('RequirementListTool generic and historical statistics', () => {
    it('preserves generic filters, entered-stage range and separate grouping basis', async () => {
        const input = { summary_only: true, all_visible_spaces: true,
            filter: { logic: 'AND', children: [
                { field: 'info_review_complexity', operator: 'in', value: ['L2', 'L3'] },
                { field: 'priority', operator: 'equals', value: 'P1' },
            ] },
            entered_stages: { from: '2026-10-23', to: '2026-11-05', statuses: ['预发测试中', '发布中', 'completed'] },
            group_by: ['initiator_business', 'entered_workflow_status'] };
        const api = { request: vi.fn().mockResolvedValue({ total: 1, requirements: [],
            summary: { total: 1, by_status: [], count_basis: '跨阶段去重需求数' } }) };
        const result = await new RequirementListTool(api as never).handle(input);
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirements:search', input);
        expect(JSON.parse(result.content[0].text).result.summary.count_basis).toBe('跨阶段去重需求数');
    });
    it('returns registered field capabilities without entity rows', async () => {
        const fields = [{ key: 'created_at', label: '创建时间', data_type: 'timestamptz', filterable: true, groupable: false, operators: ['between'] }];
        const api = { request: vi.fn().mockResolvedValue({ total: 0, requirements: [], statistics_fields: fields }) };
        const result = await new RequirementListTool(api as never).handle({ describe_statistics: true });
        expect(JSON.parse(result.content[0].text).result.statistics_fields).toEqual(fields);
    });
});


it('publishes and executes statistics through actual MCP SDK list/call validation', async () => {
    const api = { request: vi.fn().mockResolvedValue({ total: 1, truncated: false, requirements: [],
        summary: { total: 1, by_status: [], group_by: ['entered_workflow_status'], count_basis: 'distinct',
            groups: [{ dimensions: { entered_workflow_status: { key: 'completed', label: '已完成' } }, count: 1 }] } }) };
    const tool = new RequirementListTool(api as never);
    const server = new McpServer({ name: 'statistics-contract', version: '1.0.0' });
    const client = new Client({ name: 'statistics-contract', version: '1.0.0' });
    const register = server.registerTool.bind(server) as unknown as (name: string,
        config: { inputSchema: typeof tool.inputSchema; outputSchema: ReturnType<typeof mcpOutputSchemaForTool> },
        handler: (args: Record<string, unknown>) => Promise<McpToolResult>) => void;
    register('codrive_requirement_list', { inputSchema: tool.inputSchema, outputSchema: mcpOutputSchemaForTool(tool.name) }, args => tool.handle(args));
    const [st, ct] = InMemoryTransport.createLinkedPair();
    try {
        await server.connect(st); await client.connect(ct);
        const listed = await client.listTools();
        expect(listed.tools[0].inputSchema.properties).toHaveProperty('entered_stages');
        const result = await client.callTool({ name: 'codrive_requirement_list', arguments: {
            summary_only: true, all_visible_spaces: true, group_by: ['entered_workflow_status'],
            entered_stages: { from: '2026-10-23', to: '2026-11-05', statuses: ['completed'] },
            filter: { logic: 'AND', children: [{ field: 'info_review_complexity', operator: 'in', value: ['L2', 'L3'] }] },
        } });
        expect(result.isError).not.toBe(true);
        expect(result.structuredContent).toMatchObject({ result: { total: 1, requirements: [], summary: { count_basis: 'distinct' } } });
    } finally { await client.close(); await server.close(); }
});


describe('statistics timeout guidance', () => {
    it('keeps the failure and tells the agent to stop automatic statistics retries', async () => {
        const api = { request: vi.fn().mockRejectedValue(new AgentApiError('MCP_TIMEOUT', 'request timed out', 504, { timeout_ms: 10000 })) };
        const result = await new RequirementListTool(api as never).handle({ summary_only: true, all_visible_spaces: true });
        expect(result.isError).toBe(true);
        expect(result.structuredContent).toMatchObject({ ok: false, result: null, error: {
            code: 'MCP_TIMEOUT', details: { retryable: false, timeout_ms: 10000 },
        } });
        expect(JSON.parse(result.content[0].text).error.message).toContain('不要自动重试');
        expect(api.request).toHaveBeenCalledTimes(1);
    });
    it('does not change ordinary list errors', async () => {
        const api = { request: vi.fn().mockRejectedValue(new AgentApiError('MCP_TIMEOUT', 'request timed out', 504)) };
        const result = await new RequirementListTool(api as never).handle({ limit: 3 });
        expect(result.structuredContent).toMatchObject({ error: { code: 'MCP_TIMEOUT', message: 'request timed out', details: null } });
    });
});

it('forwards the opt-in workflow status detail projection', async () => {
    const api = { request: vi.fn().mockResolvedValue({ total:0, requirements:[] }) };
    const result = await new RequirementListTool(api as never).handle({ include_workflow_status:true, limit:3 });
    expect(result.isError).toBeUndefined();
    expect(api.request).toHaveBeenCalledWith('POST','/api/agent/requirements:search',{ include_workflow_status:true, limit:3 });
});
