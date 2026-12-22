import { describe, expect, it, vi } from 'vitest';
import { userContext } from '../auth/user-context';
import { AgentApiError } from '../backend/agent-api-error';
import { AgentWriteExecutor } from './write-tool-executor.service';
import { toolCallContext } from '../mcp/tool-call-context';
import { fingerprintArguments, PendingConfirmationStore } from './confirmation/pending-confirmation.store';
import { WriteConfirmationService } from './confirmation/write-confirmation.service';

const request = {
    tool: 'codrive.requirement.update',
    target: { type: 'requirement', id: 'r1' },
    arguments: { requirement_id: 'r1', patch: { priority: 'P1' } },
    method: 'PATCH' as const,
    path: '/api/agent/requirements/r1',
};

// T29：这些用例验的是"写请求发出去之后"的信封处理，与确认门禁无关，
// 所以统一注入一个未配置密钥（=门禁关闭）的确认服务，保持原有断言语义不变。
// 门禁本身的行为由 confirmation/*.spec.ts 单独覆盖。
function gateOff(): never {
    return new WriteConfirmationService(new PendingConfirmationStore()) as never;
}

describe('AgentWriteExecutor', () => {
    it('builds named confirmation fields for writes without a custom summary', async () => {
        const api = { request: vi.fn(async (_method: string, _path: string, body?: { query: string; entity_types: string[] }) => ({
            resolution: 'resolved', candidates: [], entity: {
                entity_type: body?.entity_types[0], id: body?.query, display_name: `name-${body?.query}`,
            },
        })) };
        const gate = { inspectWithBatch: vi.fn((_input: { summary?: { fields: Array<{ label: string; value: string }> } }) =>
            ({ blocked: { ok: false, status: 'failed', error: { code: 'CONFIRM_REQUIRED' } } })) };
        const executor = new AgentWriteExecutor(api as never, { create: vi.fn() } as never, gate as never);
        await executor.execute({ tool: 'codrive.project.requirements.link', target: { type: 'project', id: 'project-1' },
            arguments: { project_id: 'project-1', requirement_ids: ['req-1'] }, method: 'POST', path: '/unused' });
        const summary = gate.inspectWithBatch.mock.calls[0]?.[0].summary;
        expect(summary?.fields).toContainEqual({ label: '项目', value: 'name-project-1' });
        expect(summary?.fields).toContainEqual({ label: '需求', value: 'name-req-1' });
    });

    it('writes the direct backend contract with tracing metadata', async () => {
        const api = {
            request: vi.fn().mockResolvedValueOnce({
                    ok: true,
                    status: 'succeeded',
                    action_id: 'act_1000_00000000-0000-4000-8000-000000000001',
                    result: {
                        id: 'r1',
                        requirement_no: 'REQ-1',
                        title: 'Requirement',
                        description: 'Description',
                        priority: 'P1',
                        owner_user_id: 'u1',
                        updated_at: '2026-07-16T00:00:00Z',
                    },
                    result_ref: '/api/agent/actions/act_1000_00000000-0000-4000-8000-000000000001/result',
                    error: null,
                    change_records: [],
                }),
        };
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';
        const executor = new AgentWriteExecutor(api as never, { create: () => actionId } as never, gateOff());

        const result = await userContext.run({
            token: 'user-token',
            clientId: 'agent-orchestrator',
            runId: 'run-1',
            requestId: 'request-1',
        }, () => toolCallContext.run({ rpcRequestId: 'rpc-1', signal: new AbortController().signal }, () => executor.execute(request)));

        expect(api.request).toHaveBeenNthCalledWith(
            1,
            'PATCH',
            '/api/agent/requirements/r1',
            {
                arguments: request.arguments,
                mcp_context: {
                    action_id: actionId,
                    source_app: 'agent-mcp',
                    mcp_client_id: 'agent-orchestrator',
                    run_id: 'run-1',
                    request_id: 'request-1',
                    mcp_tool: request.tool,
                    idempotency_key: fingerprintArguments({ tool: request.tool, arguments: request.arguments }),
                },
            },
            { actionId, deliveryMayHaveOccurred: true },
        );
        const writeBody = api.request.mock.calls[0][2];
        expect(writeBody).not.toHaveProperty('tool');
        expect(writeBody).not.toHaveProperty('target');
        expect(writeBody).not.toHaveProperty('confirmation');
        expect(JSON.parse(result.content[0].text)).toEqual({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result: {
                id: 'r1',
                requirement_no: 'REQ-1',
                title: 'Requirement',
                description: 'Description',
                priority: 'P1',
                owner_user_id: 'u1',
                updated_at: '2026-07-16T00:00:00Z',
            },
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: null,
            change_records: [],
        });
    });

    // T57（P0-2）：单条写工具在 backend 层完全没有 action_id 级幂等检查（已用
    // mcp-stress.integration.spec.ts 实测复现两轮独立确认各建出一条记录）。这里钉死
    // idempotency_key 的三条基本性质，backend 那边才谈得上真正查得到重复。
    it('sends a deterministic idempotency_key that only depends on tool + arguments', async () => {
        const api = { request: vi.fn().mockResolvedValue({ content: [] }) };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-a' } as never, gateOff());

        await executor.execute(request);
        await executor.execute({ ...request, target: { type: 'requirement', id: 'different-target-object' } });

        const [firstCallKey, secondCallKey] = api.request.mock.calls.map(
            (call) => (call[2] as { mcp_context: { idempotency_key: string } }).mcp_context.idempotency_key,
        );
        expect(firstCallKey).toBe(secondCallKey);
        expect(firstCallKey).toMatch(/^[0-9a-f]{32}$/);
    });

    it('changes the idempotency_key when the arguments content changes', async () => {
        const api = { request: vi.fn().mockResolvedValue({ content: [] }) };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-a' } as never, gateOff());

        await executor.execute(request);
        await executor.execute({ ...request, arguments: { ...request.arguments, patch: { priority: 'P0' } } });

        const [firstCallKey, secondCallKey] = api.request.mock.calls.map(
            (call) => (call[2] as { mcp_context: { idempotency_key: string } }).mcp_context.idempotency_key,
        );
        expect(firstCallKey).not.toBe(secondCallKey);
    });

    it('changes the idempotency_key when only the tool name differs, even with identical arguments', async () => {
        // 防止两个不同写工具因为参数形状恰好一样而撞出同一个幂等键——那会导致 backend
        // 把工具 A 的一次写误判成工具 B 的重放。
        const api = { request: vi.fn().mockResolvedValue({ content: [] }) };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-a' } as never, gateOff());

        await executor.execute(request);
        await executor.execute({ ...request, tool: 'codrive.bug.save' });

        const [firstCallKey, secondCallKey] = api.request.mock.calls.map(
            (call) => (call[2] as { mcp_context: { idempotency_key: string } }).mcp_context.idempotency_key,
        );
        expect(firstCallKey).not.toBe(secondCallKey);
    });

    it('treats an HTTP-success null backend result as a successful write', async () => {
        const api = {
            request: vi.fn().mockResolvedValueOnce(null),
        };
        const actionId = 'act-1';
        const executor = new AgentWriteExecutor(api as never, { create: () => actionId } as never, gateOff());

        const result = await executor.execute(request);

        expect(result.isError).toBeUndefined();
        expect(JSON.parse(result.content[0].text)).toEqual({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result: null,
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: null,
            change_records: [],
        });
    });

    it('preserves the action reference when the final write envelope is malformed', async () => {
        const api = {
            request: vi.fn().mockResolvedValueOnce({ ok: false, status: 'failed', result: null }),
        };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, gateOff());

        const result = await executor.execute(request);

        expect(JSON.parse(result.content[0].text)).toEqual({
            ok: false,
            status: 'failed',
            action_id: 'act-1',
            result: null,
            result_ref: '/api/agent/actions/act-1/result',
            error: {
                code: 'DELIVERY_STATUS_UNKNOWN',
                message: 'action result is temporarily unavailable; query codrive.action.result',
                details: null,
            },
        });
    });

    it('rejects a successful write envelope without change_records as unconfirmed delivery', async () => {
        const actionId = 'act-1';
        const api = {
            request: vi.fn().mockResolvedValueOnce({
                    ok: true,
                    status: 'succeeded',
                    action_id: actionId,
                    result: { id: 'r1' },
                    result_ref: `/api/agent/actions/${actionId}/result`,
                    error: null,
                }),
        };
        const executor = new AgentWriteExecutor(api as never, { create: () => actionId } as never, gateOff());

        const result = await executor.execute(request);

        expect(JSON.parse(result.content[0].text)).toMatchObject({
            ok: false,
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    it('preserves a queryable action reference when the final write is rejected', async () => {
        const api = {
            request: vi.fn().mockRejectedValue(new AgentApiError(
                'BUSINESS_RULE_BLOCKED',
                'requirement is locked',
                422,
                { lock_owner: 'u1' },
                'act-1',
            )),
        };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, gateOff());

        const result = await executor.execute(request);
        const envelope = JSON.parse(result.content[0].text);

        expect(envelope).toMatchObject({
            ok: false,
            status: 'failed',
            error: {
                code: 'BUSINESS_RULE_BLOCKED',
                message: 'requirement is locked',
                details: { lock_owner: 'u1' },
            },
        });
        expect(envelope).toMatchObject({
            action_id: 'act-1',
            result_ref: '/api/agent/actions/act-1/result',
        });
    });

    it('returns sanitized field-level details when backend validation fails', async () => {
        const api = {
            request: vi.fn().mockRejectedValue(new AgentApiError(
                'VALIDATION_FAILED',
                'request validation failed',
                400,
                [{
                    code: 'backend_validation',
                    message: 'business is not available in project space',
                    path: ['business_id'],
                }],
                'act-1',
            )),
        };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, gateOff());

        const result = await executor.execute(request);
        const envelope = JSON.parse(result.content[0].text);

        expect(envelope).toEqual({
            ok: false,
            status: 'failed',
            action_id: 'act-1',
            result: null,
            result_ref: '/api/agent/actions/act-1/result',
            error: {
                code: 'VALIDATION_FAILED',
                message: 'request validation failed',
                details: [{
                    code: 'backend_validation',
                    message: 'business is not available in project space',
                    path: ['business_id'],
                }],
            },
        });
        expect(result.structuredContent).toEqual(envelope);
    });

    it('preserves backend business errors in the failed final envelope', async () => {
        const api = {
            request: vi.fn().mockRejectedValueOnce(new AgentApiError(
                    'BUSINESS_RULE_BLOCKED',
                    'requirement is locked',
                    422,
                    { lock_owner: 'u1' },
                    'act-1',
                )),
        };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, gateOff());

        const result = await executor.execute(request);

        expect(JSON.parse(result.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            action_id: 'act-1',
            error: {
                code: 'BUSINESS_RULE_BLOCKED',
                message: 'requirement is locked',
                details: { lock_owner: 'u1' },
            },
        });
        expect(JSON.parse(result.content[0].text)).not.toHaveProperty('change_records');
        expect(JSON.parse(result.content[0].text)).not.toHaveProperty('next_chips');
    });

    it('exposes internal error causes in the final MCP result', async () => {
        const secretMarker = 'password=secret SQLSTATE 23505 audit_logs';
        const api = {
            request: vi.fn().mockRejectedValueOnce(new AgentApiError(
                    'AUDIT_WRITE_FAILED',
                    secretMarker,
                    500,
                    { dsn: secretMarker },
                    'act-1',
                )),
        };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, gateOff());

        const result = await executor.execute(request);
        const text = result.content[0].text;

        expect(JSON.parse(text)).toMatchObject({
            ok: false,
            status: 'failed',
            error: {
                code: 'AUDIT_WRITE_FAILED',
                message: secretMarker,
                details: { dsn: secretMarker },
            },
        });
        expect(text).toContain(secretMarker);
    });

    it('preserves a resolved HTTP 200 failed envelope before MCP serialization', async () => {
        const secretMarker = 'password=secret SQLSTATE 23505 audit_logs';
        const api = {
            request: vi.fn().mockResolvedValueOnce({
                    ok: false,
                    status: 'failed',
                    action_id: 'act-1',
                    result: null,
                    result_ref: '/api/agent/actions/act-1/result',
                    error: {
                        code: 'INTERNAL_ERROR',
                        message: secretMarker,
                        details: { dsn: secretMarker },
                    },
                    change_records: [],
                }),
        };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, gateOff());

        const result = await executor.execute(request);
        const text = result.content[0].text;

        expect(JSON.parse(text).error).toEqual({
            code: 'INTERNAL_ERROR',
            message: secretMarker,
            details: { dsn: secretMarker },
        });
        expect(text).toContain(secretMarker);
    });

    // F28：批次内的逐条写入必须把"哪一批 + 是不是最后一条"透传给后端，
    // 后端据此把逐条飞书通知压成整批一条汇总。这个字段丢了就会退回炸群。
    it('批次票放行时把 batch_token / batch_final 透传进 mcp_context', async () => {
        const store = new PendingConfirmationStore();
        const config = {
            mcpWriteConfirmSecret: 'test-secret-value',
            mcpWriteConfirmTtlMs: 30 * 60 * 1000,
            get writeConfirmationEnabled() { return this.mcpWriteConfirmSecret !== ''; },
        };
        const gate = new WriteConfirmationService(store, config as never);
        const grant = userContext.run({ userId: 'u1' } as never, () => gate.grantBatch({ grantTool: request.tool, size: 2 }))!;

        const api = { request: vi.fn().mockResolvedValue(null) };
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000009';
        const executor = new AgentWriteExecutor(api as never, { create: () => actionId } as never, gate as never);

        const call = (title: string) => userContext.run({ token: 'user-token', userId: 'u1', requestId: 'request-1' } as never,
            () => toolCallContext.run({ rpcRequestId: 'rpc-1', signal: new AbortController().signal },
                () => executor.execute({ ...request, arguments: { title }, confirmToken: grant.token })));

        await call('第 1 条');
        await call('第 2 条');

        const first = api.request.mock.calls[0][2].mcp_context;
        const second = api.request.mock.calls[1][2].mcp_context;
        expect(first.batch_token).toBe(grant.token);
        expect(first.batch_final).toBe(false);
        expect(second.batch_token).toBe(grant.token);
        expect(second.batch_final).toBe(true);
    });

    // 非批次调用一个字节都不该多带，否则等于改了所有单条写工具的对后端契约。
    it('非批次调用不出现 batch_token / batch_final', async () => {
        const api = { request: vi.fn().mockResolvedValue(null) };
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000010';
        const executor = new AgentWriteExecutor(api as never, { create: () => actionId } as never, gateOff());

        await userContext.run({ token: 'user-token', requestId: 'request-1' } as never,
            () => toolCallContext.run({ rpcRequestId: 'rpc-1', signal: new AbortController().signal },
                () => executor.execute(request)));

        const context = api.request.mock.calls[0][2].mcp_context;
        expect(context).not.toHaveProperty('batch_token');
        expect(context).not.toHaveProperty('batch_final');
    });
});
