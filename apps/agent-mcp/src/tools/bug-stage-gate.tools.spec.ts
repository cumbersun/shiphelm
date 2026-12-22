import { describe, expect, it, vi } from 'vitest';
import { BugSearchTool } from './bug-search.tool';
import { GatePassTool } from './gate-pass.tool';
import { SaveBugTool } from './save-bug.tool';
import { StageAdvanceTool } from './stage-advance.tool';

const CREATE_BUG_ARGS = {
    title: 'Login fails',
    bug_info: '<p>Cannot sign in</p>',
    severity: 'critical',
    bug_type: 'functional',
    client_types: ['fe'],
    discovery_method: 'qc_test',
    discovery_phase: 'test',
    primary_business_id: 'business-1',
    assignee_user_ids: ['user-1'],
    reproducible: 'consistent',
};

describe('Bug and lifecycle MCP tools', () => {
    it('proxies an unpaged open Bug query to the Agent API', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, open_count: 0 }) };
        const tool = new BugSearchTool(api as never);
        await tool.handle({ requirement_id: 'req-1', open_only: true });
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/bugs:search', {
            requirement_id: 'req-1',
            open_only: true,
        });
    });

    it('delegates unscoped Bug query validation to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, open_count: 0 }) };
        const tool = new BugSearchTool(api as never);
        const result = await tool.handle({ open_only: true });
        expect(result.isError).toBeUndefined();
        expect(tool.description).toContain('按凭证的可见范围查询');
        expect(tool.description).toContain('需求、项目、负责人、创建人、创建时间范围、状态');
        expect(tool.description).not.toContain('指定需求或项目下');
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/bugs:search', { open_only: true });
    });

    it('delegates open_only/status compatibility to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, open_count: 0 }) };
        const tool = new BugSearchTool(api as never);
        const result = await tool.handle({
            requirement_id: 'req-1',
            open_only: true,
            statuses: ['closed'],
        });
        expect(result.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledOnce();
    });

    it('delegates duplicate Bug filters to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, open_count: 0 }) };
        const tool = new BugSearchTool(api as never);
        const filters = {
            requirement_id: 'req-1',
            statuses: ['new', 'new'],
            severities: ['major', 'major'],
        };

        const result = await tool.handle(filters);

        expect(result.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/bugs:search', filters);
    });

    it('routes Bug create and update through the confirmed write executor', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const save = new SaveBugTool(executor as never);
        expect(save.description).toContain('关联需求可选');
        expect(save.inputSchema.severity.description).toContain('codrive.enum.list');
        expect(save.inputSchema.severity.description).not.toContain('trivial=');
        expect(save.inputSchema.bug_type.description).toContain('bugType');
        expect(save.inputSchema.client_types.description).toContain('clientType');
        expect(save.inputSchema.discovery_method.description).toContain('discoveryMethod');
        expect(save.inputSchema.discovery_phase.description).toContain('discoveryPhase');
        expect(save.inputSchema.assignee_user_ids.description).toContain('codrive.user.search');

        await save.handle({ ...CREATE_BUG_ARGS, requirement_id: 'req-1' });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.bug.create', path: '/api/agent/bugs',
            target: { type: 'requirement', id: 'req-1' },
        }));

        expect(save.inputSchema.resolution.unwrap().shape.reason.description).toContain('fixed（已修复）');
        expect(save.inputSchema.resolution.unwrap().shape.reason.description).toContain('invalid（无效 Bug）');
        await save.handle({ id: 'bug-1', status: 'resolved', resolution: { reason: 'fixed' } });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.bug.update', path: '/api/agent/bugs/bug-1',
            target: { type: 'bug', id: 'bug-1' },
        }));
    });

    it('supports atomic Bug assignee add, replace, remove and replace_all updates', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const save = new SaveBugTool(executor as never);
        const changes = [
            { operation: 'add', user_ids: ['user-c'] },
            { operation: 'remove', user_ids: ['user-a'] },
            { operation: 'replace', remove_user_ids: ['user-a', 'user-b'], add_user_ids: ['user-c', 'user-d'] },
            { operation: 'replace_all', user_ids: ['user-c', 'user-d'] },
        ];

        for (const assignee_change of changes) {
            const result = await save.handle({ id: 'bug-1', assignee_change });
            expect(result.isError).toBeUndefined();
        }

        expect(executor.execute).toHaveBeenCalledTimes(4);
    });

    it('accepts the ordinary Bug metadata and watcher update fields', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const save = new SaveBugTool(executor as never);
        const watcherId = '00000000-0000-4000-8000-000000000091';

        const result = await save.handle({
            id: 'bug-1',
            title: '你好bug',
            bug_info: '<p>新描述</p>',
            severity: 'critical',
            bug_type: 'functional',
            client_types: ['fe', 'api'],
            discovery_method: 'qc_test',
            discovery_phase: 'test',
            reproducible: 'consistent',
            auto_source: 'api_test',
            expected_result: '期望成功',
            actual_result: '实际失败',
            requirement_id: '',
            primary_business_id: 'business-1',
            collaboration_business_ids: [],
            watcher_change: { operation: 'add', user_ids: [watcherId] },
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.bug.update',
            arguments: expect.objectContaining({
                patch: expect.objectContaining({
                    title: '你好bug',
                    watcher_change: { operation: 'add', user_ids: [watcherId] },
                }),
            }),
        }));
    });

    it('publishes canonical Bug status guidance without enforcing it in MCP', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const save = new SaveBugTool(executor as never);

        expect(save.inputSchema.status.description).toContain('handling, resolved, closed, reopened or suspended');
        expect(save.inputSchema.status.description).toContain('in_progress is a work-item status');
        const result = await save.handle({ id: 'bug-1', status: 'backend_owned_status' });
        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it('enforces the frontend reproducible values in the MCP schema', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const save = new SaveBugTool(executor as never);

        const accepted = await save.handle(CREATE_BUG_ARGS);
        expect(accepted.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenLastCalledWith(expect.objectContaining({
            target: { type: 'business', id: 'business-1' },
        }));

        const rejected = await save.handle({ ...CREATE_BUG_ARGS, reproducible: 'always' });
        expect(rejected.isError).toBe(true);
        expect(executor.execute).toHaveBeenCalledTimes(1);
    });

    it.each([
        ['missing bug_info', { bug_info: undefined }],
    ])('rejects structurally invalid Bug create input: %s', async (_name, override) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const input: Record<string, unknown> = { ...CREATE_BUG_ARGS, severity: 'major', ...override };
        for (const [key, value] of Object.entries(override)) {
            if (value === undefined) delete input[key];
        }

        const result = await new SaveBugTool(executor as never).handle(input);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it.each([
        ['empty client types', { client_types: [] }],
        ['empty assignees', { assignee_user_ids: [] }],
        ['title longer than frontend limit', { title: 'B'.repeat(121) }],
    ])('delegates backend-owned Bug create rule: %s', async (_name, override) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveBugTool(executor as never)
            .handle({ ...CREATE_BUG_ARGS, severity: 'major', ...override });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it.each([
        ['terminal status without resolution', { status: 'resolved' }],
        ['non-terminal status with resolution', { status: 'handling', resolution: { reason: 'investigating' } }],
        ['empty resolution', { status: 'closed', resolution: {} }],
    ])('delegates backend-owned Bug rule: %s', async (_name, patch) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveBugTool(executor as never).handle({ id: 'bug-1', ...patch });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it('routes stage advance and gate pass with distinct confirmation targets', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new StageAdvanceTool(executor as never).handle({
            requirement_id: 'req-1', phase_code: 'IMPLEMENT', node_id: 'node-last',
        });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.stage.advance', target: { type: 'requirement', id: 'req-1' },
        }));

        await new GatePassTool(executor as never).handle({
            requirement_id: 'req-1', node_id: 'node-gate', decision: 'pass',
        });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.gate.pass', target: { type: 'node', id: 'node-gate' },
        }));
    });
});
