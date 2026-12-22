import { describe, expect, it, vi } from 'vitest';
import { NodeAssignTool } from './node-assign.tool';
import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES } from './tool-catalog';

const NODE_DESIGN = '2f1a6d4e-6c1e-4a5f-9b71-2c8d0f0a11bb';
const NODE_TEST = '7b3c5e21-9d44-4e07-8f10-a1c2d3e4f506';
const USER_A = 'aa11bb22-cc33-4d44-8e55-f6a7b8c9d0e1';
const USER_B = 'bb22cc33-dd44-4e55-8f66-a7b8c9d0e1f2';

function contextClient(nodes: Array<{ id: string; code: string }>) {
    return { request: vi.fn(async (_method: string, path: string, body?: { query: string; entity_types: string[] }) =>
        path.endsWith('/context') ? { nodes } : {
            resolution: 'resolved', candidates: [], entity: {
                entity_type: body?.entity_types[0], id: body?.query, display_name: `name-${body?.query}`,
            },
        }) };
}

describe('NodeAssignTool', () => {
    it('把 node_code 翻成稳定 ID，一次调用改派多个节点', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const api = contextClient([
            { id: NODE_DESIGN, code: 'design_2' },
            { id: NODE_TEST, code: 'test_1' },
        ]);
        const tool = new NodeAssignTool(executor as never, api as never);

        const result = await tool.handle({
            requirement: 'REQ-3774',
            assignments: [
                { node: 'design_2', member_user_ids: [USER_A, USER_B] },
                { node: 'test_1', member_user_ids: [USER_A] },
            ],
        });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/requirements/REQ-3774/context');
        expect(executor.execute).toHaveBeenCalledTimes(1);
        const request = executor.execute.mock.calls[0][0];
        expect(request.tool).toBe('codrive.node.assign');
        expect(request.method).toBe('POST');
        expect(request.path).toBe('/api/agent/requirements/REQ-3774/nodes:assign');
        expect(request.arguments).toEqual({
            requirement_id: 'REQ-3774',
            assignments: [
                { node_id: NODE_DESIGN, member_user_ids: [USER_A, USER_B] },
                { node_id: NODE_TEST, member_user_ids: [USER_A] },
            ],
        });
        expect(result).toBe(toolResult);
    });

    it('node_code 大小写不敏感', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const api = contextClient([{ id: NODE_DESIGN, code: 'design_2' }]);
        const tool = new NodeAssignTool(executor as never, api as never);

        await tool.handle({ requirement: 'REQ-3774', assignments: [{ node: 'DESIGN_2', member_user_ids: [USER_A] }] });

        expect(executor.execute.mock.calls[0][0].arguments.assignments[0].node_id).toBe(NODE_DESIGN);
    });

    it('入参全是稳定 ID 时不发那次上下文读请求', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const api = contextClient([]);
        const tool = new NodeAssignTool(executor as never, api as never);

        await tool.handle({
            requirement: 'REQ-3774',
            assignments: [{ node: NODE_DESIGN, member_user_ids: [USER_A] }],
        });

        expect(api.request.mock.calls.some((call) => call[1].endsWith('/context'))).toBe(false);
        expect(executor.execute.mock.calls[0][0].arguments.assignments).toEqual([
            { node_id: NODE_DESIGN, member_user_ids: [USER_A] },
        ]);
    });

    it('node_code 在该需求下不存在时不写入，并列出可用的 code', async () => {
        const executor = { execute: vi.fn() };
        const api = contextClient([
            { id: NODE_DESIGN, code: 'design_2' },
            { id: NODE_TEST, code: 'test_1' },
        ]);
        const tool = new NodeAssignTool(executor as never, api as never);

        const result = await tool.handle({
            requirement: 'REQ-3774',
            assignments: [{ node: 'design_9', member_user_ids: [USER_A] }],
        });

        expect(executor.execute).not.toHaveBeenCalled();
        expect(result.isError).toBe(true);
        const payload = JSON.parse((result.content[0] as { text: string }).text);
        expect(payload.error.code).toBe('VALIDATION_FAILED');
        expect(payload.error.details.unknown_nodes).toEqual(['design_9']);
        // 只说"找不到"会逼模型再猜一次，必须把这个需求真实可用的 code 一并给出。
        expect(payload.error.details.available_node_codes).toEqual(['design_2', 'test_1']);
    });

    it('清空成员是合法意图，空数组照常发出去', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const api = contextClient([{ id: NODE_DESIGN, code: 'design_2' }]);
        const tool = new NodeAssignTool(executor as never, api as never);

        await tool.handle({ requirement: 'REQ-3774', assignments: [{ node: 'design_2', member_user_ids: [] }] });

        expect(executor.execute.mock.calls[0][0].arguments.assignments[0].member_user_ids).toEqual([]);
        expect(executor.execute.mock.calls[0][0].confirmSummary.fields).toContainEqual({
            label: `节点 name-${NODE_DESIGN}`,
            value: '清空全部成员',
        });
    });

    it('确认卡逐节点列出改派后的成员，并写明是整体替换', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const api = contextClient([{ id: NODE_DESIGN, code: 'design_2' }]);
        const tool = new NodeAssignTool(executor as never, api as never);

        await tool.handle({
            requirement: 'REQ-3774',
            assignments: [{ node: 'design_2', member_user_ids: [USER_A, USER_B] }],
        });

        const summary = executor.execute.mock.calls[0][0].confirmSummary;
        expect(summary.action).toContain('整体替换');
        expect(summary.fields).toContainEqual({ label: '需求', value: 'name-REQ-3774' });
        expect(summary.fields).toContainEqual({
            label: `节点 name-${NODE_DESIGN}`,
            value: `成员整体替换为：name-${USER_A}、name-${USER_B}`,
        });
    });

    it('describe 必须写明整体替换，以及调用前先读现有成员', () => {
        const tool = new NodeAssignTool({ execute: vi.fn() } as never, contextClient([]) as never);
        // PRD 验收 17：不写这句，模型很可能理解成"加一个人"，一次调用把其他人顶掉。
        expect(tool.description).toContain('整体替换');
        expect(tool.description).toContain('codrive.requirement.context');
        expect(tool.description).toContain('before_member_user_ids');
    });

    it('对外声明可选的 confirm_token', () => {
        const tool = new NodeAssignTool({ execute: vi.fn() } as never, contextClient([]) as never);
        const field = (tool.inputSchema as Record<string, { isOptional?: () => boolean }>).confirm_token;
        expect(field?.isOptional?.()).toBe(true);
    });

    it.each([
        { requirement: 'REQ-3774' },
        { requirement: 'REQ-3774', assignments: [{ node: 'design_2' }] },
        { requirement: 'REQ-3774', assignments: [{ node: 'design_2', member_user_ids: [USER_A], extra: 1 }] },
        { requirement_id: 'REQ-3774', assignments: [{ node: 'design_2', member_user_ids: [USER_A] }] },
    ])('拒绝残缺或非契约入参：%o', async (input) => {
        const executor = { execute: vi.fn() };
        const tool = new NodeAssignTool(executor as never, contextClient([]) as never);

        const result = await tool.handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('已登记进主目录与写目录', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.node.assign');
        expect(AGENT_MCP_WRITE_TOOL_NAMES).toContain('codrive.node.assign');
    });
});
