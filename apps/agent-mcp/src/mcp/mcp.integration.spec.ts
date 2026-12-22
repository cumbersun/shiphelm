import { AGENT_MCP_TOOL_NAMES, AGENT_MCP_WRITE_TOOL_NAMES, AGENT_MCP_CASE_TOOL_NAMES } from '../tools/tool-catalog';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { NestFactory } from '@nestjs/core';
import { FastifyAdapter, type NestFastifyApplication } from '@nestjs/platform-fastify';
import { request as httpRequest, createServer, type IncomingMessage, type Server, type ServerResponse } from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { AppConfigService } from '../config/config.service';
import { AGENT_MCP_HTTP_PREFIX } from './mcp-routes';
import { McpServerFactory } from './mcp-server.factory';
import { WriteConfirmationService } from '../tools/confirmation/write-confirmation.service';
import { fingerprintArguments } from '../tools/confirmation/pending-confirmation.store';

const e36Title = 'Synthetic E36 requirement';
const e36Cursor = 'e36-opaque-cursor';

interface BackendRequest {
    method: string;
    path: string;
    authorization: string;
    serviceToken: string;
    clientId: string;
    requestId: string;
    body: Record<string, unknown> | null;
}

const screenshotUploadId = '11111111-1111-4111-8111-111111111112';
const screenshotAttachment = {
    id: '11111111-1111-4111-8111-111111111113', file_name: 'screen.png', created_at: '2026-11-20T09:00:00Z',
};

describe('Agent MCP Streamable HTTP', () => {
    let app: NestFastifyApplication;
    let backend: Server;
    let backendListening = false;
    let baseUrl: string;
    const backendRequests: BackendRequest[] = [];
    const statsBatches = vi.fn<(batch: Record<string, unknown> | null) => void>();
    let statsStatus = 204;
    const previousEnv = {
        MCP_STATS_INGEST_URL: process.env.MCP_STATS_INGEST_URL,
        NODE_ENV: process.env.NODE_ENV,
        BACKEND_API_URL: process.env.BACKEND_API_URL,
        BACKEND_MCP_SERVICE_TOKEN: process.env.BACKEND_MCP_SERVICE_TOKEN,
        MCP_ALLOWED_ORIGINS: process.env.MCP_ALLOWED_ORIGINS,
    };

    beforeAll(async () => {
        delete process.env.MCP_STATS_INGEST_URL;
        backend = createServer((request, response) => {
            if (request.method === 'POST' && request.url === '/api/agent/mcp-statistics') {
                void readJSONBody(request).then((batch) => {
                    statsBatches(batch);
                    response.writeHead(request.headers['x-mcp-service-token'] === 'service-token' ? statsStatus : 401).end();
                });
                return;
            }
            void handleBackendRequest(request, response, backendRequests);
        });
        await listen(backend);
        backendListening = true;
        const backendAddress = backend.address() as AddressInfo;

        process.env.NODE_ENV = 'test';
        process.env.BACKEND_API_URL = `http://127.0.0.1:${backendAddress.port}`;
        process.env.BACKEND_MCP_SERVICE_TOKEN = 'service-token';
        process.env.MCP_ALLOWED_ORIGINS = '*';

        const { AppModule } = await import('../app.module');
        app = await NestFactory.create<NestFastifyApplication>(
            AppModule,
            new FastifyAdapter({ logger: false }),
            { logger: false },
        );
        app.setGlobalPrefix(AGENT_MCP_HTTP_PREFIX);
        await app.listen({ port: 0, host: '127.0.0.1' });
        const address = app.getHttpServer().address() as AddressInfo;
        baseUrl = `http://127.0.0.1:${address.port}`;
    });

    afterAll(async () => {
        await app?.close();
        if (backendListening) await close(backend);
        restoreEnv('MCP_STATS_INGEST_URL', previousEnv.MCP_STATS_INGEST_URL);
        restoreEnv('NODE_ENV', previousEnv.NODE_ENV);
        restoreEnv('BACKEND_API_URL', previousEnv.BACKEND_API_URL);
        restoreEnv('BACKEND_MCP_SERVICE_TOKEN', previousEnv.BACKEND_MCP_SERVICE_TOKEN);
        restoreEnv('MCP_ALLOWED_ORIGINS', previousEnv.MCP_ALLOWED_ORIGINS);
    });

    it('serves external tool calls and retries default telemetry after a collector outage', async () => {
        statsStatus = 503;
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-read' }, '/agent-mcp/external/mcp');
        try {
            const response = await client.callTool({ name: 'codrive.user.me', arguments: {} });
            expect(toolEnvelope(response)).toMatchObject({ ok: true });
            const batch = expect.objectContaining({ calls: expect.arrayContaining([
                expect.objectContaining({ tool_key: 'codrive.user.me', outcome: 'success' }),
            ]) });
            await vi.waitFor(() => expect(statsBatches).toHaveBeenCalledWith(batch), { timeout: 4000 });
            statsBatches.mockClear();
            statsStatus = 204;
            await vi.waitFor(() => expect(statsBatches).toHaveBeenCalledWith(batch), { timeout: 4000 });
        } finally {
            statsStatus = 204;
            await client.close();
        }
    });

    it.each(['/agent-mcp/mcp', '/agent-mcp/cursor/mcp', '/agent-mcp/context/mcp'].flatMap((path) => [1, 2, 4].map((mib) => ({ path, mib }))))('rejects $mib MiB at $path with an explicit 413 before backend calls', async ({ path, mib }) => {
        const before = backendRequests.length;
        const response = await fetch(`${baseUrl}${path}`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
            body: JSON.stringify({
                jsonrpc: '2.0', id: 5209, method: 'tools/call',
                params: { name: 'codrive.image.upload', arguments: { content_base64: 'A'.repeat(mib * 1024 * 1024) } },
            }),
        });
        expect(response.status).toBe(413);
        expect(await response.json()).toMatchObject({
            jsonrpc: '2.0', id: null, error: { message: expect.any(String), data: { code: 'REQUEST_TOO_LARGE' } },
        });
        expect(backendRequests.length).toBe(before);
    });

    it.each([false, true].flatMap((withLength) => [false, true].map((close) => ({ withLength, close }))))('delivers 413 while draining a streamed upload (content-length=$withLength, close=$close)', async ({ withLength, close }) => {
        const before = backendRequests.length;
        const chunks = 32;
        const chunk = Buffer.alloc(64 * 1024, 'x');
        let outgoing!: ReturnType<typeof httpRequest>;
        const result = new Promise<{ status: number; body: string }>((resolve, reject) => {
            outgoing = httpRequest(`${baseUrl}/agent-mcp/mcp`, {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                    ...(withLength ? { 'Content-Length': String(chunks * chunk.length) } : {}),
                    ...(close ? { Connection: 'close' } : {}),
                },
            }, (incoming) => {
                let body = '';
                incoming.on('data', (data) => { body += data; });
                incoming.on('end', () => resolve({ status: incoming.statusCode!, body }));
                incoming.on('error', reject);
            });
            outgoing.on('error', reject);
        });
        const upload = (async () => {
            for (let i = 0; i < chunks; i += 1) {
                await new Promise<void>((resolve, reject) => outgoing.write(chunk, (error) => error ? reject(error) : resolve()));
                await new Promise((resolve) => setTimeout(resolve, 1));
            }
            outgoing.end();
        })();
        const [response] = await Promise.all([result, upload]);
        expect(response.status).toBe(413);
        expect(JSON.parse(response.body).error.data.code).toBe('REQUEST_TOO_LARGE');
        expect(backendRequests.length).toBe(before);
    });

    it('confirms Mission result before forwarding a versioned write', async () => {
        const gate = vi.spyOn(app.get(WriteConfirmationService), 'enabled', 'get').mockReturnValue(true);
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-write' });
        const before = backendRequests.length;
        const args = {mission_id: '11111111-1111-4111-8111-111111111111', action: 'save_result', result: 'passed', expected_result_version: 0};
        try {
            const advertised = (await client.listTools()).tools.find(tool => tool.name === 'codrive.mission.act');
            expect(advertised?.inputSchema).toMatchObject({properties: {
                expected_result_version: {type: 'integer', minimum: 0, maximum: Number.MAX_SAFE_INTEGER},
            }});
            for (const invalid of [{expected_result_version: Number.MAX_SAFE_INTEGER + 1}]) {
                const rejected = await client.callTool({name: 'codrive.mission.act', arguments: {...args, ...invalid}});
                expect(rejected.isError).toBe(true);
                expect(JSON.stringify(rejected)).not.toContain('CONFIRM_REQUIRED');
            }
            const first = toolEnvelope(await client.callTool({name: 'codrive.mission.act', arguments: args})) as {error: {code: string; details: {confirm_token: string}}};
            expect(first.error.code).toBe('CONFIRM_REQUIRED');
            expect(backendRequests.slice(before).filter(row => row.path.includes('/acceptance/'))).toHaveLength(0);
            const token = first.error.details.confirm_token;
            const drift = toolEnvelope(await client.callTool({name: 'codrive.mission.act', arguments: {...args, result: 'failed', confirm_token: token}}));
            expect(drift).toMatchObject({ok: false, error: {code: 'CONFIRM_PARAMS_DRIFTED'}});
            const result = toolEnvelope(await client.callTool({name: 'codrive.mission.act', arguments: {...args, confirm_token: token}}));
            expect(result).toMatchObject({ok: true, result: {mission_id: args.mission_id, action: 'save_result', result: 'passed', status: 'pending', result_version: 1}});
            const writes = backendRequests.slice(before).filter(row => row.path.includes('/acceptance/'));
            expect(writes).toHaveLength(1);
            expect(writes[0]).toMatchObject({method: 'POST', path: `/api/agent/missions/${args.mission_id}/acceptance/result`, authorization: 'Bearer amcp-write', body: {arguments: args, mcp_context: {mcp_tool: 'codrive.mission.act', idempotency_key: fingerprintArguments({tool: 'codrive.mission.act', arguments: args})}}});
        } finally {gate.mockRestore(); await client.close();}
    });

    it('reads Mission capabilities through tools/call with caller identity and reports backend failure', async () => {
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-readonly', 'X-MCP-Client-ID': 'cursor' });
        try {
            expect((await client.listTools()).tools.map(tool => tool.name)).toContain('codrive.mission.get');
            const missionId = '11111111-1111-4111-8111-111111111111';
            const result = await client.callTool({ name: 'codrive.mission.get', arguments: { mission_id: missionId } });
            expect(toolEnvelope(result)).toMatchObject({ ok: true, result: { id: missionId, taskType: 'acceptance', acceptance: { resultVersion: 3, canComplete: false, canSubmitAcceptance: false } } });
            expect(backendRequests.find(request => request.path === '/api/agent/missions/' + missionId)).toMatchObject({ method: 'GET', authorization: 'Bearer amcp-readonly', serviceToken: 'service-token', body: null });
            const failed = await client.callTool({ name: 'codrive.mission.get', arguments: { mission_id: '22222222-2222-4222-8222-222222222222' } });
            expect(failed.isError).toBe(true);
        } finally { await client.close(); }
    });

    it('advertises original-file upload by default for local Bug screenshots', async () => {
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-write' });
        try {
            const { tools } = await client.listTools();
            const save = tools.find(tool => tool.name === 'codrive.bug.save');
            const inline = tools.find(tool => tool.name === 'codrive.image.upload');
            const prepare = tools.find(tool => tool.name === 'codrive.artifact.upload.prepare');

            expect(save?.description).toContain('新 Bug 先创建并取得 result.id');
            expect(save?.description).toContain('codrive.artifact.upload.prepare');
            expect(save?.description).toContain('codrive.artifact.upload.complete');
            expect(save?.inputSchema.properties?.attachment_upload_ids).toMatchObject({
                description: expect.stringContaining('Only for inline base64'),
            });
            expect(inline?.description).toContain('For local Bug screenshots, use codrive.artifact.upload.prepare');
            expect(inline?.inputSchema.properties?.content_base64).toMatchObject({
                description: expect.stringContaining('at most 512 KiB'),
            });
            expect(JSON.stringify(inline)).not.toMatch(/resize or compress before calling/i);
            expect(prepare?.description).toContain('use the original file at any supported size');
            expect(prepare?.description).toContain('--upload-file');
        } finally {
            await client.close();
        }
    });

    it('carries a screenshot upload through Bug confirmation and attachment readback', async () => {
        const gate = vi.spyOn(app.get(WriteConfirmationService), 'enabled', 'get').mockReturnValue(true);
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-write' });
        try {
            const advertised = (await client.listTools()).tools.find(tool => tool.name === 'codrive.bug.save');
            expect(advertised?.inputSchema.properties).toHaveProperty('attachment_upload_ids');
            const uploaded = toolEnvelope(await client.callTool({
                name: 'codrive.image.upload', arguments: { file_name: 'screen.png', content_base64: 'aW1hZ2U=' },
            })) as { result: { upload_id: string } };
            expect(uploaded.result.upload_id).toBe(screenshotUploadId);
            const args = { id: 'BUG-900001', attachment_upload_ids: [uploaded.result.upload_id] };
            const first = toolEnvelope(await client.callTool({ name: 'codrive.bug.save', arguments: args })) as {
                error: { code: string; details: { confirm_token: string } };
            };
            expect(first.error.code).toBe('CONFIRM_REQUIRED');
            expect(backendRequests.some(request => request.method === 'PATCH' && request.path.endsWith('BUG-900001'))).toBe(false);
            const saved = toolEnvelope(await client.callTool({
                name: 'codrive.bug.save', arguments: { ...args, confirm_token: first.error.details.confirm_token },
            }));
            expect(saved).toMatchObject({ ok: true, result: { attachments: [screenshotAttachment] } });
            expect(backendRequests.find(request => request.method === 'PATCH' && request.path.endsWith('BUG-900001'))?.body)
                .toMatchObject({ arguments: { bug_id: args.id, patch: { attachment_upload_ids: args.attachment_upload_ids } } });
            expect(toolEnvelope(await client.callTool({ name: 'codrive.bug.get', arguments: { bug: args.id } })))
                .toMatchObject({ ok: true, result: { attachments: [screenshotAttachment] } });
        } finally {
            gate.mockRestore();
            await client.close();
        }
    });

    it('initializes and exposes the main catalog including daily submission and Lark read tools', async () => {
        expect(() => app.get(McpServerFactory).create()).not.toThrow();
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-a',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'request-a',
        });
        try {
            expect(client.getServerVersion()).toMatchObject({
                name: 'gateai-aicp-agent-mcp',
            });
            const listed = await client.listTools();
            for (const tool of listed.tools) {
                expect(JSON.stringify({ description: tool.description, inputSchema: tool.inputSchema }), tool.name)
                    .not.toMatch(/SKILL\.md|skill_root|read_file|ask_user_input|Abee must|conversation context envelope|the UI sends it|\/mnt\//i);
            }
            const names = listed.tools.map((tool) => tool.name).sort();
            expect(names).toEqual([
                'codrive.abee.daily.submit',
                'codrive.abee.daily_summaries',
                'codrive.abee.todos',
                'codrive.action.result',
                'codrive.activity.attachment.get',
                'codrive.activity.list',
                'codrive.activity.save',
                'codrive.artifact.get',
                'codrive.artifact.save',
            'codrive.artifact.upload.complete',
            'codrive.artifact.upload.prepare',
                'codrive.audit.list',
                'codrive.bug.batch_get',
                'codrive.bug.batch_grant',
                'codrive.bug.get',
                'codrive.bug.remind',
                'codrive.bug.remind_candidates',
                'codrive.bug.save',
                'codrive.bug.search',
                'codrive.business.list',
                    'codrive.context.browse',
                'codrive.context.read',
                'codrive.context.search',
                'codrive.discussion.save',
                'codrive.entity.resolve',
                'codrive.enum.list',
                'codrive.feedback.act',
                'codrive.feedback.get',
                'codrive.feedback.list',
                'codrive.feedback.save',
                'codrive.gate.pass',
                'codrive.image.upload',
                'codrive.iteration.calendar.preview',
                'codrive.iteration.list',
                'codrive.iteration.save',
                'codrive.lark.bitable.records',
                'codrive.lark.document.blocks',
                'codrive.lark.spreadsheet.sheets',
                'codrive.lark.spreadsheet.values',
                'codrive.lark.wiki.node',
                'codrive.lark_chat.get',
                'codrive.lark_chat.save',
                'codrive.mission.act',
                'codrive.mission.delete',
                'codrive.mission.get',
                'codrive.mission.list',
                'codrive.mission.save',
                'codrive.node.assign',
                'codrive.node.transition',
                'codrive.project.get',
                'codrive.project.list',
                'codrive.project.requirements.link',
                'codrive.project.save',
                'codrive.release.query',
                'codrive.requirement.artifacts',
                'codrive.requirement.batch_get',
                'codrive.requirement.context',
                'codrive.requirement.list',
                'codrive.requirement.save',
                'codrive.requirement_node.search',
                'codrive.review.act',
                'codrive.review.get',
                'codrive.schedule.query',
                'codrive.space.list',
                'codrive.stage.advance',
                'codrive.task.search',
                'codrive.template.list',
                'codrive.topic.get',
  'codrive.topic.list',
  'codrive.topic.save',
  'codrive.user.me',
                'codrive.user.search',
                'codrive.view.query',
                'codrive.work_item.delete',
                'codrive.work_item.get',
                'codrive.work_item.save',
                'codrive.work_item.search',
                'codrive.workbench.query',
                'codrive.workload.query',
            ]);
            expect(new Set(names).size).toBe(79);
            expect(names).not.toContain('codrive.action.precheck');
            // 用例管理工具按会话 case_capabilities 放量；本会话未放量，四个 case 工具都不可见
            //（放量会话的可见面见下方 "exposes the four case tools..." 用例）。
            expect(names).not.toContain('codrive.case_set.save');
            expect(names).not.toContain('codrive.case_set.get');
            expect(names).not.toContain('codrive.case_write_request.get');
            expect(names).not.toContain('codrive.case_field_rule.list');
            // 主端点是能力全集，Context 对外只保留无版本的三个工具。
            expect(names).toContain('codrive.context.browse');
            expect(names).toContain('codrive.context.search');
            expect(names).toContain('codrive.context.read');
            expect(names).not.toContain('codrive.context.v1.read');
            expect(names).not.toContain('codrive.context.v2.read');
            expect(listed.tools.every((tool) => tool.outputSchema !== undefined)).toBe(true);
            const delivered = await client.callTool({
                name: 'codrive.abee.daily.submit',
                arguments: { decision: 'publish', markdown: '**联调进展**：明日回归。' },
            });
            expect(toolEnvelope(delivered)).toMatchObject({ ok: true, status: 'succeeded', result: { accepted: true } });
            expect(JSON.stringify(delivered)).not.toContain('联调进展');
            const artifactGet = listed.tools.find(
                (tool) => tool.name === 'codrive.artifact.get',
            );
            const artifactGetInput = artifactGet?.inputSchema as {
                properties?: Record<string, { description?: string }>;
            } | undefined;
            expect(artifactGet?.description).toContain(
                'Retrieve an existing Codrive artifact by its stable artifact ID',
            );
            expect(artifactGet?.description).toContain('Do not use it to search for artifacts or upload files');
            // REQ-3774 A：产物入参改成双接受（稳定 ID 或 ART-123）。
            // 这里断言的是这条 describe 必须**同时**说清两件事：接受编号、以及别传错种类——
            // 只说"接受编号"会让模型以为随便哪个编号都行，那正是本子需求要消掉的误用。
            expect(artifactGetInput?.properties?.artifact_id?.description).toContain('ART-123');
            expect(artifactGetInput?.properties?.artifact_id?.description).toContain('不要传');
            expect(artifactGetInput?.properties?.content_mode?.description).toContain(
                'auto (default)',
            );
            expect(artifactGetInput?.properties?.content_mode?.description).toContain(
                'LINK artifacts return source_url without fetching the external resource',
            );
            const contextOutput = listed.tools.find(
                (tool) => tool.name === 'codrive.requirement.context',
            )?.outputSchema;
            const updateOutput = listed.tools.find(
                (tool) => tool.name === 'codrive.requirement.save',
            )?.outputSchema;
            const createInput = listed.tools.find(
                (tool) => tool.name === 'codrive.requirement.save',
            )?.inputSchema;
            const templateListInput = listed.tools.find(
                (tool) => tool.name === 'codrive.template.list',
            )?.inputSchema;
            const requirementNodeSearchInput = listed.tools.find(
                (tool) => tool.name === 'codrive.requirement_node.search',
            )?.inputSchema;
            const requirementListInput = listed.tools.find(
                (tool) => tool.name === 'codrive.requirement.list',
            )?.inputSchema;
            const serializedContextOutput = JSON.stringify(contextOutput);
            expect(serializedContextOutput).toContain('requirement_no');
            expect(serializedContextOutput).toContain('additionalProperties');
            const serializedUpdateOutput = JSON.stringify(updateOutput);
            expect(serializedUpdateOutput).toContain('owner_user_id');
            expect(serializedUpdateOutput).toContain('"required":["code","message","details"]');
            expect(serializedUpdateOutput).toContain('"required":["field","before","after"]');
            const serializedCreateInput = JSON.stringify(createInput);
            expect(serializedCreateInput).toContain('backend validates');
            // members 的描述一度声称 backend validates required roles per template，但后端只校验 role_key 非空、
            // member_type 合法、角色+人不重复（agent_mcp_validation_logic.go）。平台里根本没有「模板必填角色」
            // 这个概念，这句假承诺会把模型逼去查一个查不到的事实，实测导致建需求的长任务在确认点卡死。
            expect(serializedCreateInput).not.toContain('required roles per template');
            // T66：同一个卡死病灶的根治——members 不再必填，描述必须明说"默认省略、服务端补齐"，
            // 否则模型仍会为了填满这个字段去猜角色组结构，实测连续校验失败把对话卡死十几分钟
            // （QC 2026-08-24）。这条守卫盯的是"别再把模型逼去凭空构造 members"。
            expect(serializedCreateInput).toContain('**Omit it by default**');
            expect(serializedCreateInput).toContain('the server fills the same participant role groups');
            expect(serializedCreateInput).toContain('Do NOT invent a role group');
            // members 不能重新变回必填：required 数组里出现它就说明 .nonempty()/必填被改回去了。
            expect((createInput as { required?: string[] } | undefined)?.required ?? []).not.toContain('members');
            expect(JSON.stringify(templateListInput)).toContain('"space_id"');
            expect(JSON.stringify(templateListInput)).not.toContain('maxLength');
            const serializedRequirementNodeSearchInput = JSON.stringify(requirementNodeSearchInput);
            expect(serializedRequirementNodeSearchInput).toContain('"enum":["pending","in_progress","blocked"]');
            expect(serializedRequirementNodeSearchInput).not.toContain('maxLength');
            expect(serializedRequirementNodeSearchInput).not.toContain('minimum');
            expect(JSON.stringify(requirementListInput)).toContain(
                '"enum":["in_progress","completed","terminated"]',
            );
            expect(JSON.stringify(requirementListInput)).toContain('"available_for_project"');
            expect(JSON.stringify(requirementListInput)).toContain('"limit"');
        } finally {
            await client.close();
        }
    });

    it('reads an inline Artifact through the registered MCP tool', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-a',
            'X-MCP-Client-ID': 'codex',
            'X-Request-ID': 'artifact-get-request',
        });
        try {
            const result = await client.callTool({
                name: 'codrive.artifact.get',
                arguments: { artifact_id: 'artifact-1' },
            });
            expect(toolEnvelope(result)).toMatchObject({
                ok: true,
                status: 'succeeded',
                result: {
                    artifact_id: 'artifact-1',
                    artifact_kind: 'FILE',
                    content: { encoding: 'utf-8', text: '# PRD' },
                },
            });
            expect(backendRequests.at(-1)).toEqual(expect.objectContaining({
                method: 'GET',
                path: '/api/agent/artifacts/artifact-1?content_mode=auto',
            }));
        } finally {
            await client.close();
        }
    });

    it('returns server instructions plus empty resource and prompt catalogs for compatibility-focused clients', async () => {
        const headers = {
            Accept: 'application/json, text/event-stream',
            Authorization: 'Bearer user-token-a',
            'Content-Type': 'application/json',
            'MCP-Protocol-Version': '2025-11-25',
        };

        const initialize = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers,
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 41,
                method: 'initialize',
                params: {
                    protocolVersion: '2025-11-25',
                    capabilities: {},
                    clientInfo: { name: 'codex-compat-test', version: '1.0.0' },
                },
            }),
        });
        expect(initialize.status).toBe(200);
        await expect(initialize.json()).resolves.toMatchObject({
            jsonrpc: '2.0',
            id: 41,
            result: {
                instructions: expect.stringContaining('Codrive Agent MCP exposes codrive.* tools'),
            },
        });

        const contextInitialize = await fetch(`${baseUrl}/agent-mcp/context/mcp`, {
            method: 'POST',
            headers,
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 411,
                method: 'initialize',
                params: {
                    protocolVersion: '2025-11-25',
                    capabilities: {},
                    clientInfo: { name: 'codex-context-test', version: '1.0.0' },
                },
            }),
        });
        expect(contextInitialize.status).toBe(200);
        const contextInitializeBody = await contextInitialize.json();
        expect(contextInitializeBody).toMatchObject({
            jsonrpc: '2.0',
            id: 411,
            result: {
                instructions: expect.stringContaining(
                    'Codrive Context MCP exposes exactly three tools',
                ),
            },
        });
        expect(JSON.stringify(contextInitializeBody)).not.toContain('codrive.user.me');

        const resources = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers,
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 42,
                method: 'resources/list',
                params: {},
            }),
        });
        expect(resources.status).toBe(200);
        await expect(resources.json()).resolves.toEqual({
            jsonrpc: '2.0',
            id: 42,
            result: { resources: [] },
        });

        const resourceTemplates = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers,
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 43,
                method: 'resources/templates/list',
                params: {},
            }),
        });
        expect(resourceTemplates.status).toBe(200);
        await expect(resourceTemplates.json()).resolves.toEqual({
            jsonrpc: '2.0',
            id: 43,
            result: { resourceTemplates: [] },
        });

        const prompts = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers,
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 44,
                method: 'prompts/list',
                params: {},
            }),
        });
        expect(prompts.status).toBe(200);
        await expect(prompts.json()).resolves.toEqual({
            jsonrpc: '2.0',
            id: 44,
            result: { prompts: [] },
        });
    });

    /**
     * 默认**不提供**常驻 SSE 通道：我们的 MCP 是单向的（agent 读写 Codrive），服务端没有
     * 东西要主动推，这条流一个字节都不传，客户端却会一直挂着——2026-09-21 生产 41 条常驻
     * 连接全是它。按 MCP 规范回 405 + Allow: POST；客户端按规范不再重试。
     * 要恢复旧行为用 MCP_SSE_STREAM_ENABLED=true（单测覆盖了打开的路径）。
     */
    it('refuses the standalone GET SSE stream with 405 by default (spec-compliant)', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'GET',
            headers: {
                Accept: 'text/event-stream',
                Authorization: 'Bearer user-token-a',
                'MCP-Protocol-Version': '2025-11-25',
            },
        });

        expect(response.status).toBe(405);
        expect(response.headers.get('allow')).toBe('POST');
        await response.body?.cancel();
    });

    it('keeps canonical tool names on the standard endpoint even for Cursor clients', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer amcp-readonly',
            'X-MCP-Client-ID': 'cursor',
            'X-Request-ID': 'amcp-readonly-tools-list',
        });
        try {
            const listed = await client.listTools();
            for (const tool of listed.tools) {
                expect(JSON.stringify({ description: tool.description, inputSchema: tool.inputSchema }), tool.name)
                    .not.toMatch(/SKILL\.md|skill_root|read_file|ask_user_input|Abee must|conversation context envelope|the UI sends it|\/mnt\//i);
            }
            const names = listed.tools.map((tool) => tool.name).sort();
            expect(names).not.toContain('codrive_requirement_save');
            expect(names).not.toContain('codrive_bug_save');
            expect(names).not.toContain('codrive_work_item_save');
            expect(names).toContain('codrive.requirement.context');
            expect(names).toContain('codrive.requirement.list');
            expect(names).toContain('codrive.user.me');
            expect(names).toContain('codrive.action.result');
            // Context 三个工具都是只读能力，只读凭证也应看得到（治理靠 scope，不靠端点）。
            expect(names).toContain('codrive.context.browse');
            expect(names).toContain('codrive.context.search');
            expect(names).toContain('codrive.context.read');
            expect(names).toContain('codrive.artifact.get');
            // 2026-09-22 MCP 周审查第三轮补只读工具 codrive.project.get 后 33 → 34；
            // 再补只读的 codrive.lark_chat.get 后 34 → 35（.save 是写工具，只读凭证看不到）。
            // 2026-10-21 用例管理四个工具按会话 case_capabilities 放量；本凭证会话未放量，
            // 可见面不变（放量只读凭证的 45 见 "exposes the four case tools..." 用例）。
            expect(names).toContain('codrive.project.get');
            expect(names).toContain('codrive.lark_chat.get');
            expect(names).not.toContain('codrive.case_set.get');
            expect(names).toContain('codrive.abee.todos');
            expect(names).toHaveLength(52);

            const principal = await client.callTool({
                name: 'codrive.user.me',
                arguments: {},
            });
            expect(toolEnvelope(principal)).toMatchObject({
                ok: true,
                result: {
                    user_id: 'user-1',
                    auth_mode: 'api_credential',
                    credential_id: 'cred-read-1',
                    scopes: ['codrive:read'],
                },
            });

            const result = await client.callTool({
                name: 'codrive.requirement.context',
                arguments: { requirement_id: 'req-1' },
            });
            assertSuccessfulEnvelope(toolEnvelope(result));

        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual(expect.objectContaining({
            path: '/api/agent/requirements/req-1/context',
            authorization: 'Bearer amcp-readonly',
            serviceToken: 'service-token',
            clientId: 'cursor',
            requestId: 'amcp-readonly-tools-list',
        }));
    });

    it('exposes Cursor-compatible aliases on the dedicated compatibility endpoint', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer amcp-readonly',
            'X-MCP-Client-ID': 'cursor',
            'X-Request-ID': 'cursor-compat-tools-list',
        }, '/agent-mcp/cursor/mcp');
        try {
            const listed = await client.listTools();
            for (const tool of listed.tools) {
                expect(JSON.stringify({ description: tool.description, inputSchema: tool.inputSchema }), tool.name)
                    .not.toMatch(/SKILL\.md|skill_root|read_file|ask_user_input|Abee must|conversation context envelope|the UI sends it|\/mnt\//i);
            }
            const names = listed.tools.map((tool) => tool.name).sort();
            expect(names.every((name) => /^[a-zA-Z0-9_-]+$/.test(name))).toBe(true);
            expect(names).toContain('codrive_requirement_context');
            expect(names).toContain('codrive_requirement_list');
            expect(names).toContain('codrive_user_me');
            // Cursor 兼容面同步暴露三个统一工具的下划线别名。
            expect(names).toContain('codrive_context_browse');
            expect(names).toContain('codrive_context_search');
            expect(names).toContain('codrive_context_read');
            expect(names).toContain('codrive_artifact_get');
            // 同上：只读凭证看得到的工具多了一个，Cursor 别名面同步 +1。
            expect(names).toContain('codrive_project_get');
            expect(names).toContain('codrive_lark_chat_get');
            expect(names).toContain('codrive_abee_todos');
            expect(names).toHaveLength(52);

            const result = await client.callTool({
                name: 'codrive_requirement_context',
                arguments: { requirement_id: 'req-1' },
            });
            assertSuccessfulEnvelope(toolEnvelope(result));
        } finally {
            await client.close();
        }
    });

    it('keeps the full tool catalog for API credentials with codrive:write scope', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer amcp-write',
            'X-MCP-Client-ID': 'codex',
            'X-Request-ID': 'amcp-write-tools-list',
        });
        try {
            const listed = await client.listTools();
            for (const tool of listed.tools) {
                expect(JSON.stringify({ description: tool.description, inputSchema: tool.inputSchema }), tool.name)
                    .not.toMatch(/SKILL\.md|skill_root|read_file|ask_user_input|Abee must|conversation context envelope|the UI sends it|\/mnt\//i);
            }
            const names = listed.tools.map((tool) => tool.name).sort();
            // 写 scope 的"全集"不含 case 工具：那组按会话 case_capabilities 放量，本会话未放量。
            expect(names).toHaveLength(AGENT_MCP_TOOL_NAMES.length - AGENT_MCP_CASE_TOOL_NAMES.length);
            // write scope 拿到的是全集，包含 Context 三个只读工具。
            expect(names).toContain('codrive.context.browse');
            expect(names).toContain('codrive.context.search');
            expect(names).toContain('codrive.context.read');
            expect(names).toContain('codrive.requirement.save');
            expect(names).toContain('codrive.work_item.save');
            expect(names).not.toContain('codrive.case_set.save');
        } finally {
            await client.close();
        }
    });

    it('exposes case management tools only to sessions with case capabilities enabled', async () => {
        // 放量的平台会话可见完整用例工具目录。
        const enabled = await connectClient(baseUrl, {
            Authorization: 'Bearer amcp-case-enabled',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'case-enabled-tools-list',
        });
        try {
            const names = (await enabled.listTools()).tools.map((tool) => tool.name).sort();
            expect(names).toContain('codrive.case_field_rule.list');
            expect(names).toContain('codrive.case_set.get');
            expect(names).toContain('codrive.case_set.save');
            expect(names).toContain('codrive.case_write_request.get');
            expect(names.filter(name => name.startsWith('codrive.case_'))).toEqual([
                'codrive.case_field_rule.list', 'codrive.case_markdown.import', 'codrive.case_review.act', 'codrive.case_review.query',
                'codrive.case_set.act', 'codrive.case_set.get', 'codrive.case_set.list', 'codrive.case_set.save',
                'codrive.case_write_request.get',
            ]);
            expect([...names].sort()).toEqual([...AGENT_MCP_TOOL_NAMES].sort());

            // 全链路走一遍读工具，证明注册、wire 与输出契约是通的。
            const rules = await enabled.callTool({
                name: 'codrive.case_field_rule.list',
                arguments: { business_id: 'business-1' },
            });
            expect(toolEnvelope(rules)).toMatchObject({
                ok: true,
                status: 'succeeded',
                result: { business_id: 'business-1', max_cases_per_set: 1000 },
            });
        } finally {
            await enabled.close();
        }

        // 放量 + 只读凭证：capability 过滤之上仍叠加 scope 过滤，case_set.save（写）不可见。
        const readonly = await connectClient(baseUrl, {
            Authorization: 'Bearer amcp-case-readonly',
            'X-MCP-Client-ID': 'cursor',
            'X-Request-ID': 'case-readonly-tools-list',
        });
        try {
            const names = (await readonly.listTools()).tools.map((tool) => tool.name).sort();
            expect(names).toContain('codrive.case_field_rule.list');
            expect(names).toContain('codrive.case_set.get');
            expect(names).toContain('codrive.case_write_request.get');
            expect(names).not.toContain('codrive.case_set.save');
            expect(names).toContain('codrive.case_review.query');
            expect(names).toContain('codrive.case_set.list');
            expect(names).not.toContain('codrive.case_review.act');
            expect(names).not.toContain('codrive.case_markdown.import');
            expect(names).not.toContain('codrive.case_set.act');
            expect([...names].sort()).toEqual(AGENT_MCP_TOOL_NAMES.filter(name => !(AGENT_MCP_WRITE_TOOL_NAMES as readonly string[]).includes(name)));
        } finally {
            await readonly.close();
        }
    });

    it('accepts any browser origin when MCP_ALLOWED_ORIGINS is a wildcard', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: {
                Accept: 'application/json, text/event-stream',
                Authorization: 'Bearer wildcard-origin-user',
                'Content-Type': 'application/json',
                Origin: 'https://arbitrary-client.example.com',
                'MCP-Protocol-Version': '2025-03-26',
            },
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 33,
                method: 'tools/list',
                params: {},
            }),
        });

        expect(response.status).toBe(200);
        await expect(response.json()).resolves.toMatchObject({
            jsonrpc: '2.0',
            id: 33,
            result: {
                tools: expect.any(Array),
            },
        });
    });

    it('calls a read tool and forwards isolated bearer users plus the service credential', async () => {
        const first = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-a',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'request-a',
        });
        const second = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-b',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'request-b',
        });
        try {
            const firstResult = await first.callTool({
                name: 'codrive.requirement.context',
                arguments: { requirement_id: 'req-1' },
            });
            const secondResult = await second.callTool({
                name: 'codrive.requirement.context',
                arguments: { requirement_id: 'req-1' },
            });
            assertSuccessfulEnvelope(toolEnvelope(firstResult));
            assertSuccessfulEnvelope(toolEnvelope(secondResult));
            expect(firstResult.structuredContent).toEqual(toolEnvelope(firstResult));
        } finally {
            await first.close();
            await second.close();
        }

        expect(backendRequests.slice(-2)).toEqual([
            expect.objectContaining({
                authorization: 'Bearer user-token-a',
                serviceToken: 'service-token',
                clientId: 'agent-orchestrator',
                requestId: 'request-a',
            }),
            expect.objectContaining({
                authorization: 'Bearer user-token-b',
                serviceToken: 'service-token',
                clientId: 'agent-orchestrator',
                requestId: 'request-b',
            }),
        ]);
    });

    it('initializes the Context endpoint with exactly three versionless Context tools', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer context-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'context-list-request',
        }, '/agent-mcp/context/mcp');
        try {
            expect(client.getServerVersion()).toMatchObject({
                name: 'gateai-aicp-context-mcp',
            });
            const listed = await client.listTools();
            for (const tool of listed.tools) {
                expect(JSON.stringify({ description: tool.description, inputSchema: tool.inputSchema }), tool.name)
                    .not.toMatch(/SKILL\.md|skill_root|read_file|ask_user_input|Abee must|conversation context envelope|the UI sends it|\/mnt\//i);
            }
            const names = listed.tools.map((tool) => tool.name).sort();
            expect(names).toEqual([
                'codrive.context.browse',
                'codrive.context.read',
                'codrive.context.search',
            ]);
            expect(listed.tools.every((tool) => tool.outputSchema !== undefined)).toBe(true);
            const contextBrowse = listed.tools.find(
                (tool) => tool.name === 'codrive.context.browse',
            );
            const contextRead = listed.tools.find(
                (tool) => tool.name === 'codrive.context.read',
            );
            const contextSearch = listed.tools.find(
                (tool) => tool.name === 'codrive.context.search',
            );
            expect(JSON.stringify(contextBrowse?.inputSchema)).toContain('bcur1');
            expect(JSON.stringify(contextSearch?.inputSchema)).toContain('query_variants');
            expect(JSON.stringify(contextRead?.inputSchema)).toContain('evh2');
            expect(JSON.stringify(contextBrowse?.outputSchema)).toContain('returned_count');
            expect(JSON.stringify(contextSearch?.outputSchema)).toContain('evidence_handle');
            expect(JSON.stringify(contextRead?.outputSchema)).toContain('content');
        } finally {
            await client.close();
        }
    });

    it('exposes the isolated Context catalog to read-scoped API credentials', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer amcp-readonly',
            'X-MCP-Client-ID': 'codex',
            'X-Request-ID': 'context-api-credential',
        }, '/agent-mcp/context/mcp');
        try {
            const listed = await client.listTools();
            expect(listed.tools.map((tool) => tool.name).sort()).toEqual([
                'codrive.context.browse',
                'codrive.context.read',
                'codrive.context.search',
            ]);

            const result = await client.callTool({
                name: 'codrive.context.browse',
                arguments: {
                    scope: {
                        object_type: 'requirement',
                        object_id: '11111111-1111-4111-8111-111111111111',
                    },
                    limit: 20,
                },
            });
            assertSuccessfulEnvelope(toolEnvelope(result));
        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual(expect.objectContaining({
            path: '/api/agent/context/v1/browse',
            authorization: 'Bearer amcp-readonly',
            serviceToken: '',
            clientId: 'codex',
            requestId: 'context-api-credential',
        }));
    });

    it('calls Context browse, search, and read with the current user but no service credential', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer context-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Agent-Run-ID': 'context-run',
            'X-Request-ID': 'context-request',
        }, '/agent-mcp/context/mcp');
        try {
            const browse = await client.callTool({
                name: 'codrive.context.browse',
                arguments: {
                    scope: {
                        object_type: 'requirement',
                        object_id: '11111111-1111-4111-8111-111111111111',
                    },
                    limit: 20,
                },
            });
            const search = await client.callTool({
                name: 'codrive.context.search',
                arguments: {
                    query: 'Payment PRD',
                    scope: {
                        object_type: 'requirement',
                        object_id: '11111111-1111-4111-8111-111111111111',
                    },
                },
            });
            const read = await client.callTool({
                name: 'codrive.context.read',
                arguments: {
                    evidence_handle: 'evh2_test-evidence',
                    range: { start_line: 1, end_line: 3 },
                },
            });
            assertSuccessfulEnvelope(toolEnvelope(browse));
            assertSuccessfulEnvelope(toolEnvelope(search));
            assertSuccessfulEnvelope(toolEnvelope(read));
            expect(browse.structuredContent).toEqual(toolEnvelope(browse));
            expect(search.structuredContent).toEqual(toolEnvelope(search));
            expect(read.structuredContent).toEqual(toolEnvelope(read));
        } finally {
            await client.close();
        }

        expect(backendRequests.slice(-3)).toEqual([
            expect.objectContaining({
                path: '/api/agent/context/v1/browse',
                authorization: 'Bearer context-user-token',
                serviceToken: '',
                clientId: 'agent-orchestrator',
                requestId: 'context-request',
            }),
            expect.objectContaining({
                path: '/api/agent/context/v2/search',
                authorization: 'Bearer context-user-token',
                serviceToken: '',
                clientId: 'agent-orchestrator',
                requestId: 'context-request',
            }),
            expect.objectContaining({
                path: '/api/agent/context/v2/read',
                authorization: 'Bearer context-user-token',
                serviceToken: '',
                clientId: 'agent-orchestrator',
                requestId: 'context-request',
            }),
        ]);
    });

    it('rejects a non-Context tool on the Context endpoint as unknown', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer context-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'context-unknown-tool',
        }, '/agent-mcp/context/mcp');
        try {
            const result = await client.callTool({
                name: 'codrive.requirement.context',
                arguments: { requirement_id: 'req-1' },
            });
            expect(result).toMatchObject({ isError: true });
            expect((result.content as Array<{ text?: string }>)[0]?.text).toContain('MCP error -32602');
        } finally {
            await client.close();
        }
    });

    it('does not expose or accept the four versioned Context tool names', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer context-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'context-versioned-tools-retired',
        }, '/agent-mcp/context/mcp');
        try {
            const retiredNames = [
                'codrive.context.v1.browse',
                'codrive.context.v1.read',
                'codrive.context.v2.search',
                'codrive.context.v2.read',
            ];
            const listedNames = (await client.listTools()).tools.map((tool) => tool.name);
            for (const name of retiredNames) {
                expect(listedNames).not.toContain(name);
                const result = await client.callTool({ name, arguments: {} });
                expect(result).toMatchObject({ isError: true });
                expect((result.content as Array<{ text?: string }>)[0]?.text)
                    .toContain('MCP error -32602');
            }
        } finally {
            await client.close();
        }
    });

    // T18-1.1：原用例断言"主端点调 Context 工具 = unknown(-32602)"，该契约已被有意推翻。
    // 现在主端点就是能力全集，同一个工具实例在两个端点上行为一致（含"不带服务凭证、
    // 只用当前用户身份"这一点，见下方 serviceToken 断言）。
    it('serves Context browse on the main endpoint with the same user-credential-only wiring', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-a',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'main-context-tool',
        });
        try {
            const result = await client.callTool({
                name: 'codrive.context.browse',
                arguments: {
                    scope: {
                        object_type: 'requirement',
                        object_id: '11111111-1111-4111-8111-111111111111',
                    },
                },
            });
            expect(result).not.toMatchObject({ isError: true });
        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual(expect.objectContaining({
            path: '/api/agent/context/v1/browse',
            serviceToken: '',
            clientId: 'agent-orchestrator',
            requestId: 'main-context-tool',
        }));
    });

    it('returns AUTH_REQUIRED on the Context endpoint without a user credential', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/context/mcp`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 1,
                method: 'initialize',
                params: {
                    protocolVersion: '2025-11-25',
                    capabilities: {},
                    clientInfo: { name: 'unauthenticated-context-test', version: '1.0.0' },
                },
            }),
        });

        expect(response.status).toBe(401);
        await expect(response.json()).resolves.toEqual({
            code: 'AUTH_REQUIRED',
            message: '缺少平台用户身份',
            data: null,
        });
    });

    it('rejects an invalid platform session on the Context endpoint before tools/list', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/context/mcp`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                Authorization: 'Bearer invalid-or-expired',
            },
            body: JSON.stringify({
                jsonrpc: '2.0', id: 2, method: 'tools/list', params: {},
            }),
        });

        expect(response.status).toBe(401);
        await expect(response.json()).resolves.toMatchObject({
            code: 'AUTH_REQUIRED',
            data: null,
        });
    });

    it('shares the in-flight concurrency budget with the Context endpoint', async () => {
        const { McpConcurrencyService } = await import('./mcp-concurrency.service');
        const concurrency = app.get(McpConcurrencyService);
        const acquired: number[] = [];
        try {
            for (;;) {
                const slotId = concurrency.acquire();
                if (slotId === null) break;
                acquired.push(slotId);
            }
            const response = await fetch(`${baseUrl}/agent-mcp/context/mcp`, {
                method: 'POST',
                headers: {
                    Authorization: 'Bearer context-user-token',
                    'Content-Type': 'application/json',
                    Accept: 'application/json, text/event-stream',
                    'MCP-Protocol-Version': '2025-11-25',
                },
                body: JSON.stringify({
                    jsonrpc: '2.0',
                    id: 51,
                    method: 'tools/list',
                    params: {},
                }),
            });
            expect(response.status).toBe(503);
            await expect(response.json()).resolves.toMatchObject({
                jsonrpc: '2.0',
                id: 51,
                error: { code: -32001, message: 'MCP server is busy' },
            });
        } finally {
            for (const slotId of acquired) concurrency.release(slotId);
        }
    });

    it('returns 429 on the Context endpoint when the main endpoint used the shared credential quota', async () => {
        const config = app.get(AppConfigService);
        const maxRequests = vi.spyOn(config, 'mcpRateLimitMaxRequests', 'get')
            .mockReturnValue(1);
        const headers = {
            Accept: 'application/json, text/event-stream',
            Authorization: 'Bearer shared-endpoint-rate-limit-user',
            'Content-Type': 'application/json',
            'MCP-Protocol-Version': '2025-11-25',
        };
        try {
            const mainResponse = await fetch(`${baseUrl}/agent-mcp/mcp`, {
                method: 'POST',
                headers,
                body: JSON.stringify({
                    jsonrpc: '2.0',
                    id: 61,
                    method: 'tools/list',
                    params: {},
                }),
            });
            expect(mainResponse.status).toBe(200);

            const contextResponse = await fetch(`${baseUrl}/agent-mcp/context/mcp`, {
                method: 'POST',
                headers,
                body: JSON.stringify({
                    jsonrpc: '2.0',
                    id: 62,
                    method: 'tools/list',
                    params: {},
                }),
            });

            expect(contextResponse.status).toBe(429);
            expect(Number(contextResponse.headers.get('retry-after'))).toBeGreaterThan(0);
            await expect(contextResponse.json()).resolves.toEqual({
                jsonrpc: '2.0',
                id: 62,
                error: {
                    code: -32002,
                    message: 'MCP request rate limit exceeded',
                },
            });
        } finally {
            maxRequests.mockRestore();
        }
    });

    // 六个旧的单类型 resolve 工具已删除，由能力超集 entity.resolve 统一覆盖。
    it('resolves six named entity types through the shared entity.resolve tool', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer resolve-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'named-resolve-request',
        });
        const calls = [
            ['space', { query: '研发' }],
            ['project', { query: '工作台', space_id: 'space-1' }],
            ['requirement', { query: 'Lark', project_id: 'project-1' }],
            ['business', { query: 'Agent', space_id: 'space-1' }],
            ['bug', { query: '登录失败', requirement_id: 'req-1' }],
            ['template', { query: '标准研发' }],
        ] as const;
        try {
            for (const [entityType, args] of calls) {
                const result = await client.callTool({
                    name: 'codrive.entity.resolve',
                    arguments: { ...args, entity_types: [entityType] },
                });
                expect(toolEnvelope(result)).toMatchObject({
                    ok: true,
                    result: { resolution: 'resolved', entity: { entity_type: entityType } },
                });
            }
        } finally {
            await client.close();
        }

        expect(backendRequests.slice(-6).map((request) => ({ path: request.path, body: request.body }))).toEqual(
            calls.map(([entityType, args]) => ({
                path: '/api/agent/entities:resolve',
                body: { ...args, entity_types: [entityType] },
            })),
        );
    });

    it('calls requirement list and forwards every allowlisted filter', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer list-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'requirement-list-request',
        });
        try {
            const result = await client.callTool({
                name: 'codrive.requirement.list',
                arguments: {
                    user_id: '11111111-1111-4111-8111-111111111111',
                    statuses: ['in_progress', 'completed'],
                    priorities: ['P0', 'P1'],
                    title: 'codr',
                    project_id: 'project-1',
                    available_for_project: 'project-target',
                    project_name: '工作台',
                    expected_go_live_from: '2026-07-01',
                    expected_go_live_to: '2026-07-31',
                    limit: 10,
                },
            });
            expect(toolEnvelope(result)).toMatchObject({
                ok: true,
                status: 'succeeded',
                result: { total: 1, requirements: [{ id: 'req-list-1' }] },
            });
            expect(toolEnvelope(result)).not.toHaveProperty('result.requirements.0.created_at');
        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual({
            method: 'POST',
            path: '/api/agent/requirements:search',
            authorization: 'Bearer list-user-token',
            serviceToken: 'service-token',
            clientId: 'agent-orchestrator',
            requestId: 'requirement-list-request',
            body: {
                user_id: '11111111-1111-4111-8111-111111111111',
                statuses: ['in_progress', 'completed'],
                priorities: ['P0', 'P1'],
                title: 'codr',
                project_id: 'project-1',
                available_for_project: 'project-target',
                project_name: '工作台',
                expected_go_live_from: '2026-07-01',
                expected_go_live_to: '2026-07-31',
                limit: 10,
            },
        });
    });

    it('calls project list and forwards every allowlisted filter', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer project-list-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'project-list-request',
        });
        const args = {
            view: 'participating',
            statuses: ['planning', 'in_progress'],
            project_levels: ['S', 'A'],
            name: '工作台',
            project_id: 'project-1',
            space_id: 'space-1',
            business_id: 'business-1',
        };
        try {
            const result = await client.callTool({
                name: 'codrive.project.list',
                arguments: args,
            });
            expect(toolEnvelope(result)).toMatchObject({
                ok: true,
                status: 'succeeded',
                result: { total: 1, projects: [{ id: 'project-1' }] },
            });
        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual({
            method: 'POST',
            path: '/api/agent/projects:search',
            authorization: 'Bearer project-list-user-token',
            serviceToken: 'service-token',
            clientId: 'agent-orchestrator',
            requestId: 'project-list-request',
            body: args,
        });
    });

    it('calls requirement node search and forwards every allowlisted filter', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer node-search-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'requirement-node-search-request',
        });
        const args = {
            assignee_user_id: '11111111-1111-4111-8111-111111111111',
            role_keys: ['PD'],
            statuses: ['pending', 'in_progress', 'blocked'],
            node_code: 'P3',
            page: 1,
            page_size: 20,
        };
        try {
            const result = await client.callTool({
                name: 'codrive.requirement_node.search',
                arguments: args,
            });
            expect(toolEnvelope(result)).toMatchObject({
                ok: true,
                status: 'succeeded',
                result: { total: 1, items: [{ id: 'node-1', status: 'blocked' }] },
            });
        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual({
            method: 'POST',
            path: '/api/agent/requirement-nodes:search',
            authorization: 'Bearer node-search-user-token',
            serviceToken: 'service-token',
            clientId: 'agent-orchestrator',
            requestId: 'requirement-node-search-request',
            body: args,
        });
    });

    it('calls the template, space and business list tools through dedicated Agent endpoints', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer reference-list-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'reference-list-request',
        });
        try {
            await client.callTool({
                name: 'codrive.template.list',
                arguments: { keyword: '标准', template_id: 'template-1', space_id: 'space-1' },
            });
            await client.callTool({
                name: 'codrive.space.list',
                arguments: { keyword: '研发', status: 'ACTIVE' },
            });
            await client.callTool({
                name: 'codrive.business.list',
                arguments: { space_id: 'space-1', status: 'ACTIVE' },
            });
        } finally {
            await client.close();
        }

        expect(backendRequests.slice(-3).map(({ method, path, body }) => ({ method, path, body }))).toEqual([
            {
                method: 'POST', path: '/api/agent/templates:search',
                body: { keyword: '标准', template_id: 'template-1', space_id: 'space-1' },
            },
            {
                method: 'POST', path: '/api/agent/spaces:search',
                body: { keyword: '研发', status: 'ACTIVE' },
            },
            {
                method: 'POST', path: '/api/agent/businesses:search',
                body: { space_id: 'space-1', status: 'ACTIVE' },
            },
        ]);
    });

    it.each([
        ['/agent-mcp/mcp', 'codrive.requirement.list'],
        ['/agent-mcp/cursor/mcp', 'codrive_requirement_list'],
    ])('publishes and forwards requirement creation time on %s', async (path, name) => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer list-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
        }, path);
        const args = { title: e36Title, limit: 1 };
        try {
            const { tools } = await client.listTools();
            const tool = tools.find((entry) => entry.name === name);
            const envelopeResult = tool?.outputSchema?.properties?.result as {
                anyOf: Array<{ properties?: { requirements?: { items: {
                    properties: Record<string, unknown>; required: string[];
                } } } }>;
            } | undefined;
            const row = envelopeResult?.anyOf.find((variant) => variant.properties?.requirements)
                ?.properties?.requirements?.items;
            expect(row?.properties.created_at).toMatchObject({ type: 'string', format: 'date-time' });
            expect(row?.required).not.toContain('created_at');
            const first = await client.callTool({ name, arguments: args });
            const firstEnvelope = toolEnvelope(first) as { result: { next_cursor: string } };
            expect(firstEnvelope).toMatchObject({ ok: true, result: {
                total: 2, truncated: true, next_cursor: e36Cursor,
                requirements: [{ requirement_no: 'REQ-101', created_at: '2026-01-01T00:00:00.123457Z' }],
            } });
            expect(first.structuredContent).toEqual(firstEnvelope);

            const last = await client.callTool({ name, arguments: { ...args, cursor: firstEnvelope.result.next_cursor } });
            expect(toolEnvelope(last)).toMatchObject({ ok: true, result: {
                total: 2, truncated: false,
                requirements: [{ requirement_no: 'REQ-102', created_at: '2026-01-01T00:00:00.123456Z' }],
            } });
            expect(toolEnvelope(last)).not.toHaveProperty('result.next_cursor');
            expect(last.structuredContent).toEqual(toolEnvelope(last));
        } finally {
            await client.close();
        }
        expect(backendRequests.filter(({ path }) => path === '/api/agent/requirements:search').slice(-2)
            .map(({ authorization, body }) => ({ authorization, body }))).toEqual([
            { authorization: 'Bearer list-user-token', body: args },
            { authorization: 'Bearer list-user-token', body: { ...args, cursor: e36Cursor } },
        ]);
    });

    it('rejects a malformed requirement creation time instead of reporting a successful page', async () => {
        const client = await connectClient(baseUrl, { Authorization: 'Bearer list-user-token' });
        try {
            const result = await client.callTool({
                name: 'codrive.requirement.list', arguments: { title: `${e36Title} invalid timestamp`, limit: 1 },
            });
            expect(result.isError).toBe(true);
            expect(toolEnvelope(result)).toMatchObject({
                ok: false, result: null, error: { code: 'INTERNAL_ERROR' },
            });
        } finally {
            await client.close();
        }
    });

    it('rejects unsupported requirement list fields before backend proxying', async () => {
        const requestCount = backendRequests.length;
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer list-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'requirement-list-invalid',
        });
        try {
            const result = await client.callTool({
                name: 'codrive.requirement.list',
                arguments: { page: 1 },
            });
            expect(result).toMatchObject({ isError: true });
            expect((result.content as Array<{ text?: string }>)[0]?.text).toContain('MCP error -32602');
        } finally {
            await client.close();
        }

        expect(backendRequests).toHaveLength(requestCount);
    });

    it('does not emit a response for an invalid tools/call notification', async () => {
        const requestCount = backendRequests.length;
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: {
                Authorization: 'Bearer list-user-token',
                'Content-Type': 'application/json',
                Accept: 'application/json, text/event-stream',
                'MCP-Protocol-Version': '2025-11-25',
            },
            body: JSON.stringify({
                jsonrpc: '2.0',
                method: 'tools/call',
                params: {
                    name: 'codrive.requirement.list',
                    arguments: { page: 1 },
                },
            }),
        });

        expect(response.status).toBe(202);
        expect(await response.text()).toBe('');
        expect(backendRequests).toHaveLength(requestCount);
    });

    it('returns a JSON-RPC parse error when Fastify rejects malformed JSON', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: {
                Authorization: 'Bearer list-user-token',
                'Content-Type': 'application/json',
                Accept: 'application/json, text/event-stream',
            },
            body: '{"jsonrpc":"2.0","id":1,"method":',
        });

        expect(response.status).toBe(400);
        await expect(response.json()).resolves.toEqual({
            jsonrpc: '2.0',
            id: null,
            error: { code: -32700, message: 'Parse error' },
        });
    });

    it('rejects unsupported tool arguments inside legacy JSON-RPC batch before backend proxying', async () => {
        const requestCount = backendRequests.length;
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: {
                Authorization: 'Bearer list-user-token',
                'Content-Type': 'application/json',
                Accept: 'application/json, text/event-stream',
                'MCP-Protocol-Version': '2025-03-26',
            },
            body: JSON.stringify([{
                jsonrpc: '2.0',
                id: 201,
                method: 'tools/call',
                params: {
                    name: 'codrive.requirement.list',
                    arguments: { page: 1 },
                },
            }]),
        });

        expect(response.status).toBe(200);
        const payload = await response.json() as {
            result?: { isError?: boolean; content?: Array<{ type?: string; text?: string }> };
        };
        expect(payload.result?.isError).toBe(true);
        expect(payload.result?.content?.[0]?.text).toContain('MCP error -32602');
        expect(backendRequests).toHaveLength(requestCount);
    });

    it('rejects a legacy batch containing a write tool before backend execution', async () => {
        const businessRequestCount = backendRequests.filter((request) => request.path !== '/api/agent/session').length;
        const response = await fetch(`${baseUrl}/agent-mcp/cursor/mcp`, {
            method: 'POST',
            headers: {
                Authorization: 'Bearer batch-user-token',
                'Content-Type': 'application/json',
                Accept: 'application/json, text/event-stream',
                'MCP-Protocol-Version': '2025-03-26',
            },
            body: JSON.stringify([
                {
                    jsonrpc: '2.0', id: 301, method: 'tools/call',
                    params: { name: 'codrive.requirement.list', arguments: {} },
                },
                {
                    jsonrpc: '2.0', id: 302, method: 'tools/call',
                    params: {
                        name: 'codrive.requirement.save',
                        arguments: { requirement_id: 'req-1', patch: { priority: 'P1' } },
                    },
                },
            ]),
        });

        expect(response.status).toBe(400);
        await expect(response.json()).resolves.toEqual([
            { jsonrpc: '2.0', id: 301, error: { code: -32600, message: 'Write tools must be called outside JSON-RPC batch' } },
            { jsonrpc: '2.0', id: 302, error: { code: -32600, message: 'Write tools must be called outside JSON-RPC batch' } },
        ]);
        expect(backendRequests.filter((request) => request.path !== '/api/agent/session')).toHaveLength(businessRequestCount);
    });

    it('rejects a Cursor alias batch containing a write tool before backend execution', async () => {
        const businessRequestCount = backendRequests.filter((request) => request.path !== '/api/agent/session').length;
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: {
                Authorization: 'Bearer batch-user-token',
                'Content-Type': 'application/json',
                Accept: 'application/json, text/event-stream',
                'MCP-Protocol-Version': '2025-03-26',
                'X-MCP-Client-ID': 'cursor',
            },
            body: JSON.stringify([
                {
                    jsonrpc: '2.0', id: 303, method: 'tools/call',
                    params: { name: 'codrive_requirement_list', arguments: {} },
                },
                {
                    jsonrpc: '2.0', id: 304, method: 'tools/call',
                    params: {
                        name: 'codrive_requirement_save',
                        arguments: { requirement_id: 'req-1', patch: { priority: 'P1' } },
                    },
                },
            ]),
        });

        expect(response.status).toBe(400);
        await expect(response.json()).resolves.toEqual([
            { jsonrpc: '2.0', id: 303, error: { code: -32600, message: 'Write tools must be called outside JSON-RPC batch' } },
            { jsonrpc: '2.0', id: 304, error: { code: -32600, message: 'Write tools must be called outside JSON-RPC batch' } },
        ]);
        expect(backendRequests.filter((request) => request.path !== '/api/agent/session')).toHaveLength(businessRequestCount);
    });

    it('rejects a legacy JSON-RPC batch above the configured maximum', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: {
                Authorization: 'Bearer batch-user-token',
                'Content-Type': 'application/json',
                Accept: 'application/json, text/event-stream',
                'MCP-Protocol-Version': '2025-03-26',
            },
            body: JSON.stringify(Array.from({ length: 21 }, (_, index) => ({
                jsonrpc: '2.0', id: 400 + index, method: 'tools/list', params: {},
            }))),
        });

        expect(response.status).toBe(400);
        const payload = await response.json() as Array<{ error: { code: number; message: string } }>;
        expect(payload).toHaveLength(21);
        expect(payload.every(({ error }) => error.code === -32600
            && error.message === 'Batch size must not exceed 20')).toBe(true);
    });

    it('accepts the current user cookie without replacing it with the service identity', async () => {
        const client = await connectClient(baseUrl, {
            Cookie: 'theme=dark; aicp_token=cookie-user-token',
            'X-MCP-Client-ID': 'cookie-client',
            'X-Request-ID': 'cookie-request',
        });
        try {
            const result = await client.callTool({
                name: 'codrive.requirement.context',
                arguments: { requirement_id: 'req-1' },
            });
            assertSuccessfulEnvelope(toolEnvelope(result));
        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual(expect.objectContaining({
            authorization: 'Bearer cookie-user-token',
            serviceToken: 'service-token',
            clientId: 'cookie-client',
            requestId: 'cookie-request',
        }));
    });

    it('does not forward unsafe caller trace identifiers', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-a',
            'X-MCP-Client-ID': 'client=Bearer-secret',
            'X-Request-ID': 'request with spaces',
        });
        try {
            const result = await client.callTool({
                name: 'codrive.requirement.context',
                arguments: { requirement_id: 'req-1' },
            });
            assertSuccessfulEnvelope(toolEnvelope(result));
        } finally {
            await client.close();
        }

        expect(backendRequests.at(-1)).toEqual(expect.objectContaining({
            clientId: '',
            requestId: expect.stringMatching(
                /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/,
            ),
        }));
    });

    it.each(['PRJ-0944', 'prj-0944', 'PRJ-944', '944', '0944'])(
        'confirms project %s before writing and accepts the stable-ID receipt', async (ref) => {
            const gate = vi.spyOn(app.get(WriteConfirmationService), 'enabled', 'get').mockReturnValue(true);
            const client = await connectClient(baseUrl, { Authorization: 'Bearer project-write-user-token' });
            const before = backendRequests.length;
            try {
                const preview = toolEnvelope(await client.callTool({ name: 'codrive.project.save',
                    arguments: { id: ref, project_level: 'B' } })) as {
                    error: { code: string; details: { confirm_token: string; summary: unknown } };
                };
                expect(preview).toMatchObject({ ok: false, error: { code: 'CONFIRM_REQUIRED', details: {
                    summary: { action: '更新项目', fields: [
                        { label: '项目', value: '项目等级验证' }, { label: '项目等级', value: 'B' },
                    ] },
                } } });
                expect(backendRequests.slice(before).some((item) => item.method === 'PATCH')).toBe(false);
                const confirmToken = preview.error.details.confirm_token;
                const drift = toolEnvelope(await client.callTool({ name: 'codrive.project.save',
                    arguments: { id: ref, project_level: 'A', confirm_token: confirmToken } }));
                expect(drift).toMatchObject({ ok: false, error: { code: 'CONFIRM_PARAMS_DRIFTED' } });
                expect(backendRequests.slice(before).some((item) => item.method === 'PATCH')).toBe(false);
                const result = toolEnvelope(await client.callTool({ name: 'codrive.project.save',
                    arguments: { id: ref, project_level: 'B', confirm_token: confirmToken } }));
                expect(result).toMatchObject({ ok: true, status: 'succeeded', result: {
                    id: '879c6f84-515a-4ae1-989d-eb4c765382b3', project_no: 'PRJ-0944', project_level: 'B',
                } });
                const writes = backendRequests.slice(before).filter((item) => item.method === 'PATCH');
                expect(writes).toHaveLength(1);
                expect(writes[0]).toMatchObject({ path: `/api/agent/projects/${encodeURIComponent(ref)}`,
                    body: { arguments: { project_id: ref, patch: { project_level: 'B' } }, mcp_context: {
                        mcp_tool: 'codrive.project.update', idempotency_key: fingerprintArguments({
                            tool: 'codrive.project.update', arguments: { project_id: ref, patch: { project_level: 'B' } },
                        }),
                    } },
                });
            } finally {
                gate.mockRestore();
                await client.close();
            }
        },
    );

    it.each([
        {name:'codrive.feedback.get',args:{id:'FB-12'}},
        {name:'codrive.feedback.list',args:{limit:10}},
        {name:'codrive.release.query',args:{mode:'overview'}},
    ])('calls $name over read-only MCP HTTP',async({name,args})=>{
        const client=await connectClient(baseUrl,{Authorization:'Bearer amcp-readonly'});
        try{const result=toolEnvelope(await client.callTool({name,arguments:args}));expect(result).toMatchObject({ok:true});}finally{await client.close();}
    });
    it('confirms typed document creation over MCP HTTP and validates receipt owner',async()=>{
        const gate=vi.spyOn(app.get(WriteConfirmationService),'enabled','get').mockReturnValue(true);
        const client=await connectClient(baseUrl,{Authorization:'Bearer amcp-write'});
        const before=backendRequests.length;const args={target:{type:'mission',id:httpMissionFixture().id},title:'文档',artifact_info:'# 正文'};
        try{
            const preview=toolEnvelope(await client.callTool({name:'codrive.artifact.save',arguments:args})) as {error:{details:{confirm_token:string}}};
            expect(preview).toMatchObject({error:{code:'CONFIRM_REQUIRED'}});
            expect(backendRequests.slice(before).filter(r=>r.path.endsWith('/artifacts')&&r.method==='POST')).toHaveLength(0);
            const result=toolEnvelope(await client.callTool({name:'codrive.artifact.save',arguments:{...args,confirm_token:preview.error.details.confirm_token}}));
            expect(result).toMatchObject({ok:true,status:'succeeded',result:{target:args.target,artifact_kind:'FILE'}});
            const writes=backendRequests.slice(before).filter(r=>r.path.endsWith('/artifacts')&&r.method==='POST');expect(writes).toHaveLength(1);
            expect(writes[0].body?.arguments).toMatchObject(args);expect(writes[0].body?.mcp_context).toMatchObject({mcp_tool:'codrive.artifact.save'});
        }finally{gate.mockRestore();await client.close();}
    });

    it.each([
        {name:'codrive.feedback.save',args:{id:'FB-12',title:'修订反馈'}},
        {name:'codrive.feedback.act',args:{id:'FB-12',action:'accept'}},
        {name:'codrive.iteration.save',args:{iteration_type:'week',sequence:1,start_date:'2037-01-05'}},
    ])('confirms $name and emits one typed write over HTTP',async({name,args})=>{
        const gate=vi.spyOn(app.get(WriteConfirmationService),'enabled','get').mockReturnValue(true);
        const client=await connectClient(baseUrl,{Authorization:'Bearer amcp-write'});const before=backendRequests.length;
        try{const preview=toolEnvelope(await client.callTool({name,arguments:args})) as {error:{details:{confirm_token:string}}};expect(preview).toMatchObject({error:{code:'CONFIRM_REQUIRED'}});
            const writes=()=>backendRequests.slice(before).filter(r=>r.method!=='GET'&&!r.path.endsWith(':search'));expect(writes()).toHaveLength(0);
            const result=toolEnvelope(await client.callTool({name,arguments:{...args,confirm_token:preview.error.details.confirm_token}}));expect(result).toMatchObject({ok:true,status:'succeeded'});expect(writes()).toHaveLength(1);expect(writes()[0].body?.mcp_context).toMatchObject({mcp_tool:name});
        }finally{gate.mockRestore();await client.close();}
    });
    it.each([
        {name:'codrive.topic.save',args:{id:'top_a',title:'标题'}},
        {name:'codrive.discussion.save',args:{topic_id:'top_a',content:'只记录讨论'}},
    ])('confirms $name once over real HTTP',async({name,args})=>{
        const gate=vi.spyOn(app.get(WriteConfirmationService),'enabled','get').mockReturnValue(true);
        const client=await connectClient(baseUrl,{Authorization:'Bearer amcp-write'});const before=backendRequests.length;
        const writes=()=>backendRequests.slice(before).filter(r=>r.method!=='GET'&&!r.path.endsWith(':preview'));
        try{const preview=toolEnvelope(await client.callTool({name,arguments:args})) as {error:{details:{confirm_token:string}}};expect(preview).toMatchObject({error:{code:'CONFIRM_REQUIRED'}});expect(writes()).toHaveLength(0);
            const result=toolEnvelope(await client.callTool({name,arguments:{...args,confirm_token:preview.error.details.confirm_token}}));expect(result).toMatchObject({ok:true,status:'succeeded'});expect(writes()).toHaveLength(1);
        }finally{gate.mockRestore();await client.close();}
    });
    it('does not expose excluded Nexus material import over MCP HTTP', async () => {
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-write' });
        const before = backendRequests.length;
        try {
            const listed = await client.listTools();
            expect(listed.tools.map(tool => tool.name)).not.toContain('codrive.knowledge.material.save');
            const result = await client.callTool({ name: 'codrive.knowledge.material.save', arguments: { wiki_id: 'wiki_a', items: [{ url: 'https://example.com/a' }] } });
            expect(result.isError).toBe(true);
            expect(backendRequests.slice(before).filter(request => request.path.includes('/knowledge/'))).toHaveLength(0);
        } finally { await client.close(); }
    });
    it.each([{name:'codrive.topic.list',args:{kind:'rooms'}},{name:'codrive.topic.get',args:{id:'top_a'}}])('reads $name with a read-only credential',async({name,args})=>{
        const client=await connectClient(baseUrl,{Authorization:'Bearer amcp-readonly'});try{expect(toolEnvelope(await client.callTool({name,arguments:args}))).toMatchObject({ok:true});}finally{await client.close();}
    });
    it('previews an iteration calendar over read-only HTTP without writing',async()=>{
        const client=await connectClient(baseUrl,{Authorization:'Bearer amcp-readonly'});
        try{expect(toolEnvelope(await client.callTool({name:'codrive.iteration.calendar.preview',arguments:{type:'week',startDate:'2037-01-05',count:1}}))).toMatchObject({ok:true,result:{preview_token:'preview'}});}finally{await client.close();}
    });

    it('queries unified workload over the real read-only MCP protocol', async () => {
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-readonly' });
        const before = backendRequests.length;
        try {
            const result = toolEnvelope(await client.callTool({ name: 'codrive.workload.query', arguments: { group_by: ['state'] } }));
            expect(result).toMatchObject({ ok: true, result: { summary: { total: 153, completion_denominator: 151 }, down_drill: { mode: 'detail' } } });
            expect(backendRequests.slice(before).filter(item => item.path === '/api/agent/workload:query')).toHaveLength(1);
        } finally { await client.close(); }
    });

    it('routes mission statistics through one aggregate request with read scope', async () => {
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-readonly' });
        const before = backendRequests.length;
        try {
            const result = toolEnvelope(await client.callTool({ name: 'codrive.mission.list',
                arguments: { summary_only: true, group_by: ['assignee_user'] } }));
            expect(result).toMatchObject({ ok: true, result: { summary: { total: 0 } } });
            expect(backendRequests.slice(before).filter(item => item.path === '/api/agent/missions:search')).toHaveLength(1);
        } finally { await client.close(); }
    });

    it.each(['create', 'update', 'delete'])('confirms mission %s over HTTP and preserves wire version and audit tool', async operation => {
        const gate = vi.spyOn(app.get(WriteConfirmationService), 'enabled', 'get').mockReturnValue(true);
        const client = await connectClient(baseUrl, { Authorization: 'Bearer amcp-write' });
        const before = backendRequests.length;
        const fixture = httpMissionFixture();
        const name = operation === 'delete' ? 'codrive.mission.delete' : 'codrive.mission.save';
        const args = operation === 'create' ? { title: '验收', lead_business_id: fixture.businesses[0].businessId }
            : operation === 'update' ? { id: 'mis-1', priority: 'P1' } : { id: 'MIS-0001' };
        try {
            const preview = toolEnvelope(await client.callTool({ name, arguments: args })) as {
                error: { code: string; details: { confirm_token: string } };
            };
            expect(preview).toMatchObject({ ok: false, error: { code: 'CONFIRM_REQUIRED' } });
            const mutations = () => backendRequests.slice(before).filter(item => item.path.startsWith('/api/agent/missions') && item.method !== 'GET');
            expect(mutations()).toHaveLength(0);
            const result = toolEnvelope(await client.callTool({ name, arguments: { ...args, confirm_token: preview.error.details.confirm_token } }));
            expect(result).toMatchObject({ ok: true, status: 'succeeded', result: { id: fixture.id } });
            expect(mutations()).toHaveLength(1);
            const write = mutations()[0];
            expect(write.body?.mcp_context).toMatchObject({ mcp_tool: `codrive.mission.${operation}` });
            expect(write.body?.arguments).not.toHaveProperty('confirm_token');
            if (operation !== 'create') {
                expect(write.body?.arguments).toMatchObject({ mission_id: fixture.id, expected_updated_at: fixture.updatedAt });
                expect(write.method).toBe(operation === 'update' ? 'PATCH' : 'DELETE');
                if (operation === 'update') expect(write.body?.arguments).toMatchObject({ patch: { priority: 'P1' } });
            } else expect(write.body?.arguments).toEqual({ title: '验收', lead_business_id: fixture.businesses[0].businessId });
        } finally { gate.mockRestore(); await client.close(); }
    });

    it('executes a direct write then retrieves its final action result', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer write-user-token',
            'X-MCP-Client-ID': 'write-client',
            'X-Request-ID': 'write-request',
        });
        try {
            // 合并后模型只传扁平的 id + 字段；wire 层必须仍是旧的
            // {requirement_id, patch} 形状与旧 mcp_tool 名，后端才无需任何改动。
            const writeResult = await client.callTool({
                name: 'codrive.requirement.save',
                arguments: { id: 'req-1', priority: 'P1' },
            });
            const writeEnvelope = toolEnvelope(writeResult) as { ok: boolean; status: string; action_id: string };
            expect(writeEnvelope).toMatchObject({ ok: true, status: 'succeeded' });
            expect(writeEnvelope.action_id).toMatch(/^act_\d+_[0-9a-f-]{36}$/);

            const write = [...backendRequests].reverse()
                .find((request) => request.path === '/api/agent/requirements/req-1');
            expect(write).toEqual(expect.objectContaining({
                method: 'PATCH',
                authorization: 'Bearer write-user-token',
                serviceToken: 'service-token',
            }));
            expect(write?.body).toEqual(expect.objectContaining({
                arguments: { requirement_id: 'req-1', patch: { priority: 'P1' } },
                mcp_context: expect.objectContaining({
                    action_id: writeEnvelope.action_id,
                    mcp_tool: 'codrive.requirement.update',
                }),
            }));
            expect(write?.body).not.toHaveProperty('confirmation');

            const actionResult = await client.callTool({
                name: 'codrive.action.result',
                arguments: { action_id: writeEnvelope.action_id },
            });
            expect(toolEnvelope(actionResult)).toEqual(finalAction(writeEnvelope.action_id));
        } finally {
            await client.close();
        }
    });

    it('returns the stable auth envelope without a user credential', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                jsonrpc: '2.0',
                id: 1,
                method: 'initialize',
                params: {
                    protocolVersion: '2025-11-25',
                    capabilities: {},
                    clientInfo: { name: 'unauthenticated-test', version: '1.0.0' },
                },
            }),
        });

        expect(response.status).toBe(401);
        await expect(response.json()).resolves.toEqual({
            jsonrpc: '2.0',
            id: 1,
            error: {
                code: -32001,
                message: '缺少平台用户身份',
                data: { code: 'AUTH_REQUIRED', details: null },
            },
        });
    });

    it('returns an explicit JSON-RPC auth error for unauthenticated standard GET session setup', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'GET',
            headers: {
                Accept: 'text/event-stream',
                'MCP-Protocol-Version': '2025-11-25',
            },
        });

        expect(response.status).toBe(401);
        await expect(response.json()).resolves.toEqual({
            jsonrpc: '2.0',
            id: null,
            error: {
                code: -32001,
                message: '缺少平台用户身份',
                data: { code: 'AUTH_REQUIRED', details: null },
            },
        });
    });

    it('rejects an invalid platform session before initialize or tools/list', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/mcp`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                Authorization: 'Bearer invalid-or-expired',
            },
            body: JSON.stringify({
                jsonrpc: '2.0', id: 2, method: 'initialize',
                params: {
                    protocolVersion: '2025-11-25', capabilities: {},
                    clientInfo: { name: 'invalid-session-test', version: '1.0.0' },
                },
            }),
        });

        expect(response.status).toBe(401);
        await expect(response.json()).resolves.toMatchObject({
            jsonrpc: '2.0',
            id: 2,
            error: {
                code: -32001,
                data: { code: 'AUTH_REQUIRED', details: null },
            },
        });
    });

    it('publishes both endpoint catalogs from the management listing', async () => {
        const response = await fetch(`${baseUrl}/agent-mcp/catalog/tools`);
        expect(response.status).toBe(200);
        const catalog = await response.json() as {
            summary: { total_tools: number; agent_tools: number; context_tools: number };
            endpoints: Array<{ id: string; path: string; total_tools: number }>;
            tools: Array<{ name: string }>;
        };
        // 主目录是能力全集（master 79 + 用例管理四个工具 = 83），context 端点是只读 Context 子集（3）。
        // 管理面是注册目录，不做 case 能力位过滤。total_tools 是去重后的全集条数，不再是两个 endpoint 的简单相加。
        expect(catalog.summary).toMatchObject({
            total_tools: AGENT_MCP_TOOL_NAMES.length,
            agent_tools: AGENT_MCP_TOOL_NAMES.length,
            context_tools: 3,
        });
        expect(catalog.endpoints).toEqual([
            expect.objectContaining({ id: 'agent', path: '/agent-mcp/mcp', total_tools: AGENT_MCP_TOOL_NAMES.length }),
            expect.objectContaining({ id: 'context', path: '/agent-mcp/context/mcp', total_tools: 3 }),
        ]);
        expect(catalog.tools.map((tool) => tool.name)).toEqual(expect.arrayContaining([
            'codrive.requirement.context',
            'codrive.context.browse',
            'codrive.context.search',
            'codrive.context.read',
            'codrive.case_set.save',
        ]));
        expect(catalog.tools).toHaveLength(AGENT_MCP_TOOL_NAMES.length);
    });

    it('exposes liveness, backend readiness, and Prometheus metrics under /agent-mcp', async () => {
        const liveness = await fetch(`${baseUrl}/agent-mcp/health`);
        expect(liveness.status).toBe(200);
        await expect(liveness.json()).resolves.toMatchObject({
            status: 'ok',
            service: 'agent-mcp',
        });

        const readiness = await fetch(`${baseUrl}/agent-mcp/health/ready`);
        expect(readiness.status).toBe(200);
        await expect(readiness.json()).resolves.toMatchObject({
            status: 'ready',
            dependencies: {
                backend: 'ok',
                mcp_service_credential: 'verified',
            },
        });

        const metrics = await fetch(`${baseUrl}/agent-mcp/metrics`);
        expect(metrics.status).toBe(200);
        expect(metrics.headers.get('content-type')).toContain('text/plain');
        const text = await metrics.text();
        expect(text).toContain('agent_mcp_tool_calls_total');
        expect(text).toContain('tool="codrive.requirement.save"');
    });

    it('does not expose the legacy unprefixed or /internal HTTP routes', async () => {
        for (const path of [
            '/health',
            '/health/ready',
            '/metrics',
            '/internal/health',
            '/internal/health/ready',
            '/internal/metrics',
        ]) {
            const response = await fetch(`${baseUrl}${path}`);
            expect(response.status).toBe(404);
        }

        for (const path of ['/mcp', '/internal/mcp', '/context/mcp']) {
            const mcp = await fetch(`${baseUrl}${path}`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    jsonrpc: '2.0',
                    id: 1,
                    method: 'initialize',
                    params: {
                        protocolVersion: '2025-11-25',
                        capabilities: {},
                        clientInfo: { name: 'legacy-route-test', version: '1.0.0' },
                    },
                }),
            });
            expect(mcp.status).toBe(404);
        }
    });

    it('preserves backend 5xx diagnostics through a write tool call', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-a',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'backend-500-request',
        });
        try {
            const result = await client.callTool({
                name: 'codrive.requirement.save',
                arguments: {
                    project_id: 'project-1',
                    template_id: 'template-1',
                    title: 'Requirement',
                    requirement_info: 'Description',
                    priority: 'P1',
                    business_id: 'business-1',
                    members: [{ role_key: 'PM', member_type: 'PARTICIPANT', users: ['user-1'] }],
                },
            });

            expect(result).toMatchObject({ isError: true });
            expect(toolEnvelope(result)).toMatchObject({
                ok: false,
                status: 'failed',
                result: null,
                error: {
                    code: 'PLATFORM_5XX',
                    message: 'pq: relation requirements_archive does not exist',
                    details: { operation: 'create_requirement' },
                },
            });
        } finally {
            await client.close();
        }
    });

    it('preserves unavailable-backend diagnostics in the final MCP error envelope', async () => {
        const client = await connectClient(baseUrl, {
            Authorization: 'Bearer user-token-a',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'unavailable-request',
        });
        try {
            await close(backend);
            backendListening = false;
            const result = await client.callTool({
                name: 'codrive.requirement.context',
                arguments: { requirement_id: 'req-1' },
            });
            expect(result).toMatchObject({ isError: true });
            expect(toolEnvelope(result)).toMatchObject({
                ok: false,
                status: 'failed',
                error: { code: 'BACKEND_UNAVAILABLE', message: 'Agent API request failed: fetch failed' },
            });

            const actionId = 'act_1720000000000_00000000-0000-4000-8000-000000000001';
            const actionResult = await client.callTool({
                name: 'codrive.action.result',
                arguments: { action_id: actionId },
            });
            expect(toolEnvelope(actionResult)).toMatchObject({
                ok: false,
                error: { code: 'BACKEND_UNAVAILABLE', message: 'Agent API request failed: fetch failed' },
            });
            expect(toolEnvelope(actionResult)).not.toHaveProperty('action_id');
            expect(toolEnvelope(actionResult)).not.toHaveProperty('result_ref');
        } finally {
            await client.close();
        }
    });
});

async function handleBackendRequest(
    request: IncomingMessage,
    response: ServerResponse,
    requests: BackendRequest[],
): Promise<void> {
    const body = await readJSONBody(request);
    requests.push({
        method: request.method ?? '',
        path: request.url ?? '',
        authorization: String(request.headers.authorization ?? ''),
        serviceToken: String(request.headers['x-mcp-service-token'] ?? ''),
        clientId: String(request.headers['x-mcp-client-id'] ?? ''),
        requestId: String(request.headers['x-request-id'] ?? ''),
        body,
    });

    let data: unknown = { id: 'req-1' };
    if (request.url === '/api/agent/images:upload' && request.method === 'POST') {
        data = { url: 'https://images.example/screen.png', file_name: 'screen.png', content_type: 'image/png', size_bytes: 5, upload_id: screenshotUploadId };
    } else if (request.url === '/api/agent/bugs/BUG-900001') {
        const bug = { id: '11111111-1111-4111-8111-111111111114', bug_no: 'BUG-900001', title: 'Bug attachment test', status: 'new', severity: 'major' };
        if (request.method === 'PATCH') {
            const actionId = (body?.mcp_context as Record<string, unknown>).action_id;
            data = {
                ok: true, status: 'succeeded', action_id: actionId, error: null, change_records: [],
                result_ref: `/api/agent/actions/${actionId}/result`,
                result: { ...bug, updated_by_user_id: 'user-1', resolution: null, work_items: [], attachments: [screenshotAttachment] },
            };
        } else {
            data = {
                ...bug, bug_type: 'functional', description: 'Attachment check', client_type: [], attachments: [screenshotAttachment],
                created_at: screenshotAttachment.created_at, updated_at: screenshotAttachment.created_at,
            };
        }
    } else if (/^\/api\/agent\/missions\/[^/]+\/acceptance\/(result|actions)$/.test(request.url ?? '') && request.method === 'POST') {
        const args = body?.arguments as Record<string, unknown>;
        const actionId = (body?.mcp_context as Record<string, unknown>).action_id;
        data = {ok: true, status: 'succeeded', action_id: actionId, error: null, change_records: [], result_ref: `/api/agent/actions/${actionId}/result`, result: {mission_id: args.mission_id, action: args.action, result: args.result, status: 'pending', result_version: 1, changed: true}};
    } else if (/^\/api\/agent\/missions\/[^/]+$/.test(request.url ?? '') && request.method === 'GET' && request.headers.authorization === 'Bearer amcp-readonly') {
        if (request.url?.endsWith('22222222-2222-4222-8222-222222222222')) {
            response.writeHead(500, { 'Content-Type': 'application/json' });
            response.end(JSON.stringify({ code: 'PLATFORM_5XX', message: 'fixture dependency failure' }));
            return;
        }
        data = { id: '11111111-1111-4111-8111-111111111111', missionNo: 'MIS-0012', title: '复核', status: 'pending', taskType: 'acceptance', acceptanceResult: null,
            acceptance: { requirementId: 'req', role: 'owner', reviewerId: 'reviewer', assignmentState: 'assigned', result: null, resultVersion: 3, canComplete: false, canSubmitAcceptance: false, canManage: false, canEditMetadata: false, canManageDocuments: false } };
    } else if (request.url === '/api/agent/health/ready') {
        if (request.headers['x-mcp-service-token'] !== 'service-token') {
            response.writeHead(401, { 'Content-Type': 'application/json' });
            response.end(JSON.stringify({ code: 'MCP_SERVICE_UNAUTHORIZED' }));
            return;
        }
        data = { status: 'ready' };
    } else if (request.url === '/api/agent/session') {
        if (request.headers.authorization === 'Bearer invalid-or-expired') {
            response.writeHead(401, { 'Content-Type': 'application/json' });
            response.end(JSON.stringify({ code: 'AUTH_REQUIRED', message: 'expired' }));
            return;
        }
        if (request.headers.authorization === 'Bearer amcp-readonly') {
            data = {
                user_id: 'user-1',
                auth_mode: 'api_credential',
                credential_id: 'cred-read-1',
                scopes: ['codrive:read'],
            };
        } else if (request.headers.authorization === 'Bearer amcp-write') {
            data = {
                user_id: 'user-1',
                auth_mode: 'api_credential',
                credential_id: 'cred-write-1',
                scopes: ['codrive:read', 'codrive:write'],
            };
        } else if (request.headers.authorization === 'Bearer amcp-case-enabled') {
            // 用例管理放量会话（§4.0-5）：case_capabilities.enabled=true。
            data = {
                user_id: 'user-1',
                auth_mode: 'platform_session',
                scopes: [],
                case_capabilities: { enabled: true, available_business_ids: ['business-1'] },
            };
        } else if (request.headers.authorization === 'Bearer amcp-case-readonly') {
            data = {
                user_id: 'user-1',
                auth_mode: 'api_credential',
                credential_id: 'cred-case-read-1',
                scopes: ['codrive:read'],
                case_capabilities: { enabled: true, available_business_ids: ['business-1'] },
            };
        } else {
            // 默认会话不带 case_capabilities（未放量），四个 codrive.case_* 工具不可见。
            data = { user_id: 'user-1', auth_mode: 'platform_session', scopes: [] };
        }
    } else if (
        request.url === '/api/agent/requirements'
        && request.method === 'POST'
        && request.headers['x-request-id'] === 'backend-500-request'
    ) {
        response.writeHead(500, { 'Content-Type': 'application/json' });
        response.end(JSON.stringify({
            code: 'PLATFORM_5XX',
            message: 'pq: relation requirements_archive does not exist',
            data: { operation: 'create_requirement' },
        }));
        return;
    } else if (request.url === '/api/agent/case-field-rules?business_id=business-1') {
        data = {
            business_id: 'business-1',
            unknown_tag_policy: 'PENDING',
            fields: [{
                id: 'field-1', business_id: 'business-1', field_key: 'level', field_type: 'ENUM',
                required: true, options: ['P0', 'P1'], disabled: false, fill_guide: '按影响面定级', version: 1,
            }],
            // Go 无 omitempty 的空切片序列化为 null；契约必须容忍。
            tags: null,
            template: { level: '按影响面定级' },
            max_cases_per_set: 1000,
        };
    } else if (request.url === '/api/agent/artifacts/artifact-1?content_mode=auto') {
        data = {
            artifact_id: 'artifact-1',
            artifact_kind: 'FILE',
            artifact_type: 'FINAL',
            work_item_id: 'work-1',
            title: 'PRD',
            file_name: 'prd.md',
            format: 'markdown',
            content_type: 'text/markdown',
            size_bytes: 5,
            content: { encoding: 'utf-8', text: '# PRD' },
            download: { url: 'https://objects.example/prd', expires_at: '2026-08-27T12:05:00Z' },
            created_by: 'user-1',
            created_at: '2026-08-27T12:00:00Z',
        };
    } else if (request.url === '/api/agent/requirements/req-1/context') {
        data = requirementContext();
    } else if (request.url === '/api/agent/context/v1/browse') {
        data = {
            scope: {
                object_type: 'requirement',
                object_id: '11111111-1111-4111-8111-111111111111',
                title: 'Payment requirement',
            },
            items: [],
            page: { limit: 20, returned_count: 0, has_more: false, next_cursor: null },
        };
    } else if (request.url === '/api/agent/context/v1/read') {
        data = {
            target: {
                object_type: 'document',
                object_id: 'document:payment-prd',
                title: 'Payment PRD',
                revision: '7',
                content_type: 'text/markdown',
            },
            content: '# Payment PRD',
            next_cursor: null,
        };
    } else if (request.url === '/api/agent/context/v2/search') {
        data = {
            hits: [{
                object_type: 'document',
                object_id: 'payment-prd',
                title: 'Payment PRD',
                path_text: 'Payment requirement > Payment PRD',
                snippet: '# Payment PRD',
                start_line: 1,
                end_line: 3,
                evidence_handle: 'evh2_test-evidence',
            }],
            next_cursor: null,
        };
    } else if (request.url === '/api/agent/context/v2/read') {
        data = {
            evidence_handle: 'evh2_test-evidence',
            content: '# Payment PRD',
        };
    } else if (request.url === '/api/agent/entities:resolve') {
        const entityType = String((body?.entity_types as string[] | undefined)?.[0] ?? 'requirement');
        const id = String(body?.query ?? `${entityType}-1`);
        const screenshotBug = entityType === 'bug' && id === 'BUG-900001';
        data = {
            resolution: 'resolved',
            entity: {
                entity_type: entityType,
                id: screenshotBug ? '11111111-1111-4111-8111-111111111114'
                    : entityType === 'project' && id === 'PRJ-0944' ? '879c6f84-515a-4ae1-989d-eb4c765382b3' : id,
                display_name: entityType === 'project' && id === 'PRJ-0944' ? '项目等级验证' : `${entityType} result`,
                ...(entityType === 'project' && id === 'PRJ-0944' ? { secondary_text: 'PRJ-0944' } : {}),
                ...(screenshotBug ? { secondary_text: id } : {}),
            },
            candidates: [],
        };
    } else if (request.url === '/api/agent/requirements:search'
        && (body?.title === e36Title || body?.title === `${e36Title} invalid timestamp`)) {
        const last = body.cursor === e36Cursor;
        const createdAt = body.title !== e36Title ? '2026-01-01' : last
            ? '2026-01-01T00:00:00.123456Z' : '2026-01-01T00:00:00.123457Z';
        data = {
            total: 2, truncated: !last, ...(last ? {} : { next_cursor: e36Cursor }),
            requirements: [{
                id: last ? 'req-e36-old' : 'req-e36-new',
                requirement_no: last ? 'REQ-102' : 'REQ-101',
                title: e36Title, status: 'in_progress', priority: 'P2', owner: null,
                current_phase_code: 'DEVELOPMENT', expected_go_live: null,
                created_at: createdAt,
                updated_at: '2026-01-02T00:00:00Z',
            }],
        };
    } else if (request.url === '/api/agent/requirements:search') {
        data = {
            total: 1,
            requirements: [{
                id: 'req-list-1',
                requirement_no: 'WB-001',
                title: 'Codrive 工作台',
                status: 'in_progress',
                priority: 'P0',
                owner: { id: 'user-1', name: '用户一' },
                current_phase_code: 'DEVELOPMENT',
                expected_go_live: '2026-07-31',
                updated_at: '2026-07-16T00:00:00Z',
            }],
        };
    } else if (request.url === '/api/agent/requirement-nodes:search') {
        data = {
            total: 1,
            page: 1,
            page_size: 20,
            items: [{
                id: 'node-1',
                node_code: 'P3',
                title: '需求文档生成',
                status: 'blocked',
                role_key: 'PD',
                assignee_user_id: '11111111-1111-4111-8111-111111111111',
                requirement: { id: 'req-1', name: '支付需求' },
                requirement_no: 'REQ-1',
                planned_start_at: null,
                planned_end_at: '2026-07-31T00:00:00Z',
                started_at: null,
                updated_at: '2026-07-22T00:00:00Z',
            }],
        };
    } else if (request.url === '/api/agent/projects:search') {
        data = {
            total: 1,
            projects: [{
                id: 'project-1',
                project_key: 'AICP',
                project_code: 'PRJ-0001',
                name: 'Codrive 工作台',
                status: 'in_progress',
                priority: 'P0',
                project_type: 'business',
                space: { id: 'space-1', name: '研发空间' },
                business: { id: 'business-1', name: '平台业务线' },
                owner_user_id: 'user-1',
                planned_delivery_date: '2026-07-31',
                updated_at: '2026-07-17T00:00:00Z',
            }],
        };
    } else if(request.url?.startsWith('/api/agent/topic/rooms') && request.method==='GET'){
        data={items:[],has_more:false,next_cursor:'',order:'immutable_id_asc',content_limit:2000};
    } else if(request.url==='/api/agent/topic/topics/top_a' && request.method==='GET'){
        data={entity_kind:'topics',topicId:'top_a',roomId:'rm_a',title:'当前议题',version:'v1'};
    } else if(request.url?.startsWith('/api/agent/topic/') && request.method!=='GET'){
        const actionId=String((body?.mcp_context as Record<string,unknown>)?.action_id);const args=body?.arguments as Record<string,unknown>;
        data={ok:true,status:'succeeded',action_id:actionId,result_ref:`/api/agent/actions/${actionId}/result`,error:null,change_records:[],result:{id:args.kind==='message'?'msg_a':'top_a',kind:args.kind,topic_id:'top_a',room_id:'rm_a',version:'v2',orchestration_started:false,notification_delivery:'not_requested',operation_id:'11111111-1111-4111-8111-111111111111',operation_state:'succeeded',attempt:1,idempotent_replay:false}};
    } else if(request.url==='/api/agent/knowledge/materials:preview'){
        data=body;
    } else if(request.url==='/api/agent/knowledge/wikis/wiki_a/materials'){
        const actionId=String((body?.mcp_context as Record<string,unknown>)?.action_id);
        data={ok:true,status:'succeeded',action_id:actionId,result_ref:`/api/agent/actions/${actionId}/result`,error:null,change_records:[],result:{wiki_id:'wiki_a',total:1,items:[{index:0,source_hash:'hash',state:'processing',operation_id:'11111111-1111-4111-8111-111111111111',attempt:1,receipt:{jobId:'job_a'}}],succeeded:0,failed:0,processing:1,unknown:0,append_only:true,all_ready:false,retry_policy:'only_failed_items_with_matching_retry_attempt'}};
    } else if (request.url === '/api/agent/feedbacks/FB-12') {
        data={id:'55555555-5555-4555-8555-555555555555',feedbackNo:'FB-12',version:1,allowedActions:[{code:'accept',requiredFields:[]}],fieldRules:{},blockedReasons:[]};
    } else if (request.url?.startsWith('/api/agent/feedbacks/55555555-5555-4555-8555-555555555555/') && request.method!=='GET'){
        const actionId=(body?.mcp_context as Record<string,unknown>).action_id as string;
        data={ok:true,status:'succeeded',action_id:actionId,result_ref:`/api/agent/actions/${actionId}/result`,error:null,change_records:[],result:{id:'55555555-5555-4555-8555-555555555555',feedback_id:'55555555-5555-4555-8555-555555555555',feedbackNo:'FB-12',version:2,operation_id:'op'}};
    } else if (request.url==='/api/agent/iterations' && request.method==='POST'){
        const actionId=(body?.mcp_context as Record<string,unknown>).action_id as string;
        data={ok:true,status:'succeeded',action_id:actionId,result_ref:`/api/agent/actions/${actionId}/result`,error:null,change_records:[],result:{id:'iteration-id',version:'v1',iteration:{id:'iteration-id'},operation:'create'}};
    } else if (request.url==='/api/agent/iteration-calendars:preview'){
        data={items:[{iteration:{iterationType:'week',startDate:'2037-01-05',endDate:'2037-01-12'},phases:[]}],preview_token:'preview',request:{type:'week',startDate:'2037-01-05',count:1},as_of:'2026-11-07T00:00:00Z'};
    } else if (request.url === '/api/agent/feedbacks:search') {
        data={items:[],total:0};
    } else if (request.url === '/api/agent/releases:query') {
        data={metrics:{},window:{},calendar:[]};
    } else if (request.url === `/api/agent/missions/${httpMissionFixture().id}/artifacts` && request.method==='POST') {
        const actionId=(body?.mcp_context as Record<string,unknown>).action_id as string;
        data={ok:true,status:'succeeded',action_id:actionId,result_ref:`/api/agent/actions/${actionId}/result`,error:null,change_records:[],result:{artifact_id:'44444444-4444-4444-8444-444444444444',artifact_kind:'FILE',artifact_type:'FINAL',version:'v1',target:{type:'mission',id:httpMissionFixture().id}}};
    } else if (request.url === '/api/agent/workload:query') {
        data = { items: [], summary: { total: 153, mission_count: 100, work_item_count: 53, completion_denominator: 151 }, down_drill: { mode: 'detail', resource_types: ['mission', 'work_item'] } };
    } else if (request.url === '/api/agent/missions:search') {
        data = { items: [], summary: { total: 0 }, scope: {}, as_of: '2026-11-06T00:00:00Z' };
    } else if (request.url?.startsWith('/api/agent/missions/') && request.method === 'GET') {
        data = httpMissionFixture();
    } else if (request.url?.startsWith('/api/agent/missions')) {
        const actionId = (body?.mcp_context as Record<string, unknown>).action_id as string;
        const fixture = httpMissionFixture();
        data = { ok: true, status: 'succeeded', action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`, error: null, change_records: [],
            result: request.method === 'DELETE' ? { id: fixture.id, missionNo: fixture.missionNo, deleted: true } : fixture };
    } else if (request.url === '/api/agent/templates:search') {
        data = {
            total: 1,
            templates: [{
                id: 'template-1', template_key: 'standard', name: '标准研发', version: 2, is_default: true,
            }],
        };
    } else if (request.url === '/api/agent/spaces:search') {
        data = { total: 1, spaces: [{ id: 'space-1', name: '研发空间', status: 'ACTIVE' }] };
    } else if (request.url === '/api/agent/businesses:search') {
        data = {
            total: 1,
            businesses: [{
                id: 'business-1', name: '平台业务线', status: 'ACTIVE',
                space: { id: 'space-1', name: '研发空间' }, parent_business_id: null,
            }],
        };
    } else if (request.url?.startsWith('/api/agent/projects/') && request.method === 'PATCH') {
        const actionId = (body?.mcp_context as Record<string, unknown>).action_id as string;
        data = { ok: true, status: 'succeeded', action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`, error: null,
            change_records: [{ field: 'project_level', before: 'S', after: 'B' }],
            result: {
                id: '879c6f84-515a-4ae1-989d-eb4c765382b3', project_no: 'PRJ-0944', name: '项目等级验证',
                project_key: 'PROJECT', project_code: '', description: '', status: 'planning',
                project_level: 'B', project_type: 'BUSINESS', space_id: 'space-1', business_id: '',
                lead_business_id: '', business_ids: [], owner_user_ids: [], planned_delivery_date: null,
                planned_closed_date: null, approval_date: null, closed_date: null, project_closed: false,
                created_at: '2026-07-16T00:00:00Z', updated_at: '2026-07-16T00:00:00Z',
            },
        };
    } else if (request.url === '/api/agent/requirements/req-1' && request.method === 'PATCH') {
        const actionId = ((body?.mcp_context as Record<string, unknown> | undefined)?.action_id as string);
        data = finalAction(actionId);
    } else if (request.url?.startsWith('/api/agent/actions/') && request.url.endsWith('/result')) {
        const actionId = decodeURIComponent(request.url.slice('/api/agent/actions/'.length, -'/result'.length));
        data = finalAction(actionId);
    }

    response.writeHead(200, { 'Content-Type': 'application/json' });
    response.end(JSON.stringify({ code: 200, message: 'success', data }));
}

function httpMissionFixture() {
    const id = '11111111-1111-4111-8111-111111111111';
    return {
        id, spaceId: '22222222-2222-4222-8222-222222222222', missionNo: 'MIS-0001', title: '验收',
        description: '', priority: 'P2', status: 'pending', iterationId: '', assigneeUserId: id,
        estimateDays: null, plannedStartAt: null, plannedEndAt: null, startedAt: null, completedAt: null,
        businesses: [{ businessId: '33333333-3333-4333-8333-333333333333', businessType: 'LEAD' }],
        members: [{ userId: id, memberType: 'OWNER' }], creator: {}, createdBy: id, updatedBy: id,
        createdAt: '2026-11-06T00:00:00Z', updatedAt: '2026-11-06T00:00:00.123456Z',
    };
}

function finalAction(actionId: string): Record<string, unknown> {
    return {
        ok: true,
        status: 'succeeded',
        action_id: actionId,
        result: {
            id: 'req-1',
            requirement_no: 'REQ-1',
            title: 'Requirement',
            description: 'Description',
            priority: 'P1',
            owner_user_id: 'user-1',
            updated_at: '2026-07-16T00:00:00Z',
        },
        result_ref: `/api/agent/actions/${actionId}/result`,
        error: null,
        change_records: [{ field: 'priority', before: 'P2', after: 'P1' }],
    };
}

function requirementContext(): Record<string, unknown> {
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

async function readJSONBody(request: IncomingMessage): Promise<Record<string, unknown> | null> {
    const chunks: Buffer[] = [];
    for await (const chunk of request) chunks.push(Buffer.from(chunk));
    if (chunks.length === 0) return null;
    return JSON.parse(Buffer.concat(chunks).toString('utf8')) as Record<string, unknown>;
}

async function connectClient(
    baseUrl: string,
    headers: Record<string, string>,
    path = '/agent-mcp/mcp',
): Promise<Client> {
    const transport = new StreamableHTTPClientTransport(new URL(`${baseUrl}${path}`), {
        requestInit: { headers },
    });
    const client = new Client({ name: 'agent-mcp-test', version: '1.0.0' });
    await client.connect(transport);
    return client;
}

function listen(server: Server): Promise<void> {
    return new Promise((resolve, reject) => {
        server.once('error', reject);
        server.listen(0, '127.0.0.1', resolve);
    });
}

function close(server: Server): Promise<void> {
    return new Promise((resolve, reject) => {
        server.close((error) => error ? reject(error) : resolve());
    });
}

function restoreEnv(name: string, value: string | undefined): void {
    if (value === undefined) delete process.env[name];
    else process.env[name] = value;
}

function toolEnvelope(result: Awaited<ReturnType<Client['callTool']>>): unknown {
    const content = (result as { content?: Array<{ type: string; text?: string }> }).content;
    const block = content?.[0];
    if (!block || block.type !== 'text') return null;
    return JSON.parse(block.text ?? 'null');
}

function assertSuccessfulEnvelope(value: unknown): void {
    if (!value || typeof value !== 'object' || (value as { ok?: unknown }).ok !== true) {
        throw new Error(`tool call failed: ${JSON.stringify(value)}`);
    }
}
