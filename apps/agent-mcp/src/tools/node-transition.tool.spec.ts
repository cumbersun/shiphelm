import { describe, expect, it, vi } from 'vitest';
import { userContext } from '../auth/user-context';
import { AgentApiError } from '../backend/agent-api-error';
import { NodeTransitionTool } from './node-transition.tool';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { PendingConfirmationStore } from './confirmation/pending-confirmation.store';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';

// T29：这些用例验的是"写请求发出去之后"的信封处理，与确认门禁无关，
// 所以统一注入一个未配置密钥（=门禁关闭）的确认服务，保持原有断言语义不变。
// 门禁本身的行为由 confirmation/*.spec.ts 单独覆盖。
function gateOff(): never {
    return new WriteConfirmationService(new PendingConfirmationStore()) as never;
}

describe('NodeTransitionTool', () => {
    it('delegates only complete to the confirmed node endpoint', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new NodeTransitionTool(executor as never);

        const result = await tool.handle({
            requirement_id: 'req/1',
            node_id: 'node/1',
            transition: 'complete',
            completion_note: ' shipped ',
        });

        expect(executor.execute).toHaveBeenCalledWith({
            tool: 'codrive.node.transition',
            target: { type: 'node', id: 'node/1' },
            arguments: {
                requirement_id: 'req/1',
                node_id: 'node/1',
                transition: 'complete',
                completion_note: ' shipped ',
            },
            method: 'POST',
            path: '/api/agent/requirements/req%2F1/nodes/node%2F1:complete',
        });
        expect(result).toBe(toolResult);
    });

    it.each([
        { requirement_id: 'req-1', node_id: 'node-1', transition: 'skip' },
        { requirement_id: 'req-1', node_id: 'node-1', transition: 'rollback' },
        { requirement_id: 'req-1', node_id: 'node-1', transition: 'complete', force: true },
        { requirementId: 'req-1', node_id: 'node-1', transition: 'complete' },
    ])('rejects unsupported or non-snake-case input: %o', async (input) => {
        const executor = { execute: vi.fn() };
        const tool = new NodeTransitionTool(executor as never);

        const result = await tool.handle(input);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('delegates completion note limits to the backend', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const tool = new NodeTransitionTool(executor as never);

        const result = await tool.handle({
            requirement_id: 'req-1',
            node_id: 'node-1',
            transition: 'complete',
            completion_note: '😀'.repeat(2001),
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it('preserves structured business blockers from the shared executor', async () => {
        const blockers = [{ type: 'work_item', id: 'work-1', title: 'Fix blocker', reason: 'not complete', suggested_action: 'complete it' }];
        const executor = {
            execute: vi.fn().mockResolvedValue({
                content: [{ type: 'text' as const, text: JSON.stringify({
                    ok: false,
                    status: 'failed',
                    error: { code: 'BUSINESS_RULE_BLOCKED', message: 'blocked', details: { blockers } },
                }) }],
                isError: true,
            }),
        };
        const tool = new NodeTransitionTool(executor as never);

        const result = await tool.handle({ requirement_id: 'req-1', node_id: 'node-1', transition: 'complete' });

        expect(JSON.parse(result.content[0].text).error.details.blockers).toEqual(blockers);
    });

    it('keeps backend blockers in the standard final failed envelope', async () => {
        const blockers = [{ type: 'acceptance', id: 'smoke', title: 'Smoke test', reason: 'not passed', suggested_action: 'run smoke test' }];
        const api = { request: vi.fn(async (_method: string, path: string, body?: { query: string; entity_types: string[] }) => {
            if (path === '/api/agent/entities:resolve') return {
                resolution: 'resolved', candidates: [], entity: {
                    entity_type: body?.entity_types[0], id: body?.query, display_name: `name-${body?.query}`,
                },
            };
            throw new AgentApiError('BUSINESS_RULE_BLOCKED', 'node completion blocked', 409, { blockers }, 'act-9');
        }) };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-9' } as never, gateOff());
        const tool = new NodeTransitionTool(executor);

        const result = await userContext.run({
            token: 'user-token', clientId: 'agent-orchestrator', requestId: 'request-9',
        }, () => tool.handle({ requirement_id: 'req-1', node_id: 'node-1', transition: 'complete' }));

        expect(JSON.parse(result.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            action_id: 'act-9',
            error: { code: 'BUSINESS_RULE_BLOCKED', details: { blockers } },
        });
        expect(JSON.parse(result.content[0].text)).not.toHaveProperty('change_records');
        expect(JSON.parse(result.content[0].text)).not.toHaveProperty('next_chips');
        expect(result.isError).toBe(true);
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys when an unknown field is passed', async () => {
        const executor = { execute: vi.fn() };
        const tool = new NodeTransitionTool(executor as never);

        const result = await tool.handle({
            requirement_id: 'req-1', node_id: 'node-1', transition: 'complete', force: true,
        });

        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const issue = (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');
        expect(issue?.allowed_keys).toEqual(['requirement_id', 'node_id', 'transition', 'completion_note', 'preview_token', 'rollback_reason', 'reason_detail']);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T59：同 gate-pass 的守卫——防止"驳回/回退"诉求被模型偷换成终止需求等其他写操作。
    it('warns in its description that reject/rollback requests must not be substituted with another write', () => {
        const tool = new NodeTransitionTool({ execute: vi.fn() } as never);

        expect(tool.description).toContain('不得改用');
    });
});
