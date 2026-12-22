import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { AjvJsonSchemaValidator } from '@modelcontextprotocol/sdk/validation/ajv-provider.js';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { userContext } from '../auth/user-context';
import { AgentApiError } from '../backend/agent-api-error';
import type { AppConfigService } from '../config/config.service';
import { PendingConfirmationStore } from '../tools/confirmation/pending-confirmation.store';
import { WriteConfirmationService } from '../tools/confirmation/write-confirmation.service';
import { GrantBugBatchTool } from '../tools/grant-bug-batch.tool';
import type { McpTool, McpToolResult } from '../tools/mcp-tool.interface';
import { toToolResult } from '../tools/result';
import { SaveBugTool } from '../tools/save-bug.tool';
import { SaveRequirementTool } from '../tools/save-requirement.tool';
import { AGENT_MCP_WRITE_TOOL_NAMES } from '../tools/tool-catalog';
import { AgentWriteExecutor } from '../tools/write-tool-executor.service';
import { McpServerFactory } from './mcp-server.factory';

const config = {
    writeConfirmationEnabled: true,
    mcpWriteConfirmTtlMs: 60_000,
    mcpServer: { name: 'confirmation-output-test', version: '1.0.0' },
    mcpMaxResponseBytes: 1024 * 1024,
    mcpToolSlowMs: 0,
    mcpToolTimeoutMs: 0,
} as AppConfigService;
const cases = [
    ['codrive.bug.save', { title: 'Bug', bug_info: '<p>Description</p>' }],
    ['codrive.bug.batch_grant', { object_type: 'bug', rows: [{ title: 'Bug' }] }],
] as const;

async function setup(name: string) {
    const confirmation = new WriteConfirmationService(new PendingConfirmationStore(), config);
    const api = { request: vi.fn().mockResolvedValue({
        ok: true, status: 'succeeded', action_id: 'action-1',
        result_ref: '/api/agent/actions/action-1/result', error: null, change_records: [],
        result: { id: 'bug-1', bug_no: 'BUG-1', title: 'Bug', status: 'new',
            severity: 'major', created_by_user_id: 'user-1', backend_added_field: { version: 2 } },
    }) };
    const ids = { create: vi.fn().mockReturnValue('action-1') };
    const executor = new AgentWriteExecutor(api as never, ids as never, confirmation);
    const tool = name === 'codrive.bug.save' ? new SaveBugTool(executor)
        : name === 'codrive.requirement.save' ? new SaveRequirementTool(executor) : new GrantBugBatchTool(confirmation);
    return { ...await connect([tool]), api, ids };
}

async function connect(tools: McpTool[]) {
    const observer = { start: vi.fn().mockReturnValue(Date.now()), finish: vi.fn(), exception: vi.fn() };
    const server = userContext.run({ userId: 'user-1', token: '', requestId: 'request-1' },
        () => new McpServerFactory(config, observer as never, tools).create());
    const [clientTransport, serverTransport] = InMemoryTransport.createLinkedPair();
    await server.connect(serverTransport);
    const client = new Client({ name: 'strict-output-client', version: '1.0.0' });
    await client.connect(clientTransport);
    // listTools installs the SDK's JSON Schema output validators. Omitting it hides this regression.
    const listed = await client.listTools();
    return { client, listed, close: async () => { await client.close(); await server.close(); } };
}

function envelope(result: unknown) {
    const toolResult = result as McpToolResult;
    expect(JSON.parse(toolResult.content[0].text)).toEqual(toolResult.structuredContent);
    return toolResult.structuredContent as {
        ok: boolean;
        resultType?: string;
        result: Record<string, unknown> | null;
        error: { code: string; details: { confirm_token: string } } | null;
    };
}

describe('strict client write confirmation output contract', () => {
    afterEach(() => vi.restoreAllMocks());

    it('supports explicitly preauthorized summary updates without changing business arguments or the default gate', async () => {
        const session = await setup('codrive.requirement.save');
        const args = { id: 'd31242e3-b59e-4798-8ed1-30608b190291', summary: '本周已完成联调' };
        try {
            const first = envelope(await session.client.callTool({ name: 'codrive.requirement.save', arguments: args }));
            expect(first.error?.code).toBe('CONFIRM_REQUIRED');
            expect(session.api.request).not.toHaveBeenCalled();
            session.api.request.mockResolvedValue({ ok: true, status: 'succeeded', action_id: 'action-1',
                result_ref: '/api/agent/actions/action-1/result', error: null, change_records: [],
                result: { id: args.id, requirement_no: 'REQ-1', title: '测试需求', summary: args.summary, description: '', priority: 'P2', owner_user_id: '', updated_at: '2026-11-18T00:00:00Z' } });
            const preauthorized = { ...args, confirmation_mode: 'preauthorized', authorization_note: '用户明确授权本需求日报摘要自动更新，无需逐次确认' };
            // 安全复核整改：调用方声明本身不写入，先出确认卡；用户确认后带原票重调才执行。
            const requested = envelope(await session.client.callTool({ name: 'codrive.requirement.save', arguments: preauthorized }));
            expect(requested).toMatchObject({ ok: false, resultType: 'input_required', error: { code: 'CONFIRM_REQUIRED' } });
            expect(session.api.request).not.toHaveBeenCalled();
            const grant = requested.error!.details.confirm_token;
            const written = envelope(await session.client.callTool({ name: 'codrive.requirement.save', arguments: { ...preauthorized, confirm_token: grant } }));
            expect(written.ok, JSON.stringify(written)).toBe(true);
            expect(session.api.request).toHaveBeenCalledTimes(1);
            const body = session.api.request.mock.calls[0][2];
            expect(body.arguments).toEqual({ requirement_id: args.id, patch: { summary: args.summary } });
            expect(body.mcp_context).toMatchObject({ confirmation_mode: 'preauthorized', authorization_note: '用户明确授权本需求日报摘要自动更新，无需逐次确认' });
            const again = envelope(await session.client.callTool({ name: 'codrive.requirement.save', arguments: args }));
            expect(again.error?.code).toBe('CONFIRM_REQUIRED');
            expect(session.api.request).toHaveBeenCalledTimes(1);
            // 同一目标的后续写入带同一张授权票即可，输出仍通过严格客户端的 schema 校验。
            const followUp = envelope(await session.client.callTool({ name: 'codrive.requirement.save', arguments: { ...preauthorized, summary: '周三已提测', confirm_token: grant } }));
            expect(followUp.ok, JSON.stringify(followUp)).toBe(true);
            expect(session.api.request).toHaveBeenCalledTimes(2);
            expect(session.api.request.mock.calls[1][2].arguments).toEqual({ requirement_id: args.id, patch: { summary: '周三已提测' } });
            for (const control of [
                { confirmation_mode: 'preauthorized' },
                { confirmation_mode: 'preauthorized', authorization_note: '   ' },
                { confirmation_mode: 'preauthorized', authorization_note: '已授权', confirm_token: 'invented' },
            ]) {
                const rejected = await session.client.callTool({ name: 'codrive.requirement.save', arguments: { ...args, ...control } });
                expect(rejected.isError).toBe(true);
            }
            expect(session.api.request).toHaveBeenCalledTimes(2);
            const catalog = session.listed.tools.find(tool => tool.name === 'codrive.requirement.save');
            expect(catalog?.inputSchema.properties).toHaveProperty('confirmation_mode');
            expect(catalog?.description).toContain('preauthorized');
        } finally { await session.close(); }
    });

    it.each(cases)('%s preserves confirmation, execution and rejection responses after tools/list', async (name, args) => {
        const session = await setup(name);
        try {
            const first = envelope(await session.client.callTool({ name, arguments: args }));
            expect(first).toMatchObject({ ok: false, resultType: 'input_required', error: { code: 'CONFIRM_REQUIRED' } });
            expect(session.api.request).not.toHaveBeenCalled();
            expect(session.ids.create).not.toHaveBeenCalled();
            const confirmed = { ...args, confirm_token: first.error!.details.confirm_token };
            const changed = name === 'codrive.bug.save'
                ? { ...confirmed, title: 'Changed' } : { ...confirmed, rows: [{ title: 'Changed' }] };
            expect(envelope(await session.client.callTool({ name, arguments: changed })).error?.code)
                .toBe('CONFIRM_PARAMS_DRIFTED');
            expect(session.api.request).not.toHaveBeenCalled();

            const second = envelope(await session.client.callTool({ name, arguments: confirmed }));
            expect(second.ok).toBe(true);
            if (name === 'codrive.bug.save') {
                expect(second.result).toMatchObject({ id: 'bug-1', backend_added_field: { version: 2 } });
                expect(session.api.request).toHaveBeenCalledWith('POST', '/api/agent/bugs',
                    expect.objectContaining({ arguments: { title: 'Bug', description: '<p>Description</p>' } }),
                    expect.objectContaining({ actionId: 'action-1' }));
            } else {
                expect(second.result).toMatchObject({ granted_rows: 1, batch_token: expect.any(String) });
            }
            expect(envelope(await session.client.callTool({ name, arguments: confirmed })).error?.code)
                .toBe('CONFIRM_TOKEN_ALREADY_USED');
            expect(session.api.request).toHaveBeenCalledTimes(name === 'codrive.bug.save' ? 1 : 0);
        } finally { await session.close(); }
    });

    it.each(cases)('%s returns an expired-ticket error without a backend write', async (name, args) => {
        const session = await setup(name);
        try {
            const first = envelope(await session.client.callTool({ name, arguments: args }));
            const expiredAt = Date.now() + config.mcpWriteConfirmTtlMs + 1;
            vi.spyOn(Date, 'now').mockReturnValue(expiredAt);
            const expired = envelope(await session.client.callTool({ name,
                arguments: { ...args, confirm_token: first.error!.details.confirm_token } }));
            expect(expired.error?.code).toBe('CONFIRM_TOKEN_EXPIRED');
            expect(session.api.request).not.toHaveBeenCalled();
        } finally { await session.close(); }
    });

    it('preserves a backend business rejection through strict output validation', async () => {
        const session = await setup('codrive.bug.save');
        try {
            const name = 'codrive.bug.save';
            const args = cases[0][1];
            const first = envelope(await session.client.callTool({ name, arguments: args }));
            session.api.request.mockRejectedValueOnce(new AgentApiError(
                'BUSINESS_RULE_BLOCKED', 'backend rejected the operation', 409, { field: 'status' }, 'action-1'));
            const rejected = envelope(await session.client.callTool({ name,
                arguments: { ...args, confirm_token: first.error!.details.confirm_token } }));
            expect(rejected).toMatchObject({ ok: false, error: {
                code: 'BUSINESS_RULE_BLOCKED', details: { field: 'status' },
            } });
            expect(session.api.request).toHaveBeenCalledOnce();
        } finally { await session.close(); }
    });

    it('publishes the shared confirmation envelope for every confirmation-gated write schema', async () => {
        const confirmation = new WriteConfirmationService(new PendingConfirmationStore(), config);
        const tools = AGENT_MCP_WRITE_TOOL_NAMES
            .filter(name => name !== 'codrive.image.upload' && name !== 'codrive.artifact.upload.prepare')
            .map(name => ({ name, description: name, inputSchema: {},
                handle: async () => toToolResult(confirmation.inspect({ tool: name, args: {} })!),
            }));
        const session = await connect(tools);
        try {
            const provider = new AjvJsonSchemaValidator();
            for (const tool of session.listed.tools) {
                const body = envelope(await session.client.callTool({ name: tool.name, arguments: {} }));
                expect(body.resultType).toBe('input_required');
                const validate = provider.getValidator(tool.outputSchema!);
                expect(validate(body).valid).toBe(true);
                expect(validate({ ...body, resultType: 'unknown' }).valid).toBe(false);
                expect(validate({ ...body, unexpected: true }).valid).toBe(false);
                expect(validate({ ok: true, status: 'succeeded', result: null, error: null,
                    resultType: 'complete' }).valid).toBe(true);
            }
        } finally { await session.close(); }
    });
});
