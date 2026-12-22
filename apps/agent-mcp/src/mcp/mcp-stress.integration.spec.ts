import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { NestFactory } from '@nestjs/core';
import { FastifyAdapter, type NestFastifyApplication } from '@nestjs/platform-fastify';
import { createServer, type IncomingMessage, type Server, type ServerResponse } from 'node:http';
import type { AddressInfo } from 'node:net';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { AppConfigService } from '../config/config.service';
import { AGENT_MCP_TOOL_NAMES } from '../tools/tool-catalog';
import { AGENT_MCP_HTTP_PREFIX } from './mcp-routes';
import { McpServerFactory } from './mcp-server.factory';

/**
 * T56 · Layer 1 全量场景测试/压测。
 *
 * 与 mcp.integration.spec.ts 共用同一套"进程内起服务 + 可控 stub backend"模式（复用其
 * connectClient/listen/close 等 helper 的写法，未直接 import 是因为那些函数在那个文件里
 * 未导出——两份文件各自持有一份是当前代码库对这类 helper 的既有处理方式，不是本次新增的
 * 重复）。这份文件只覆盖 mcp.integration.spec.ts 没覆盖的三个角度：
 *   一、41 个工具的空参数/畸形输入全量崩溃安全扫描（不是重复各工具已有的单测——那些是
 *      mock 掉 executor 的纯 schema 单测，这里是走完整 HTTP+auth+并发闸的真实链路）；
 *   二、并发/限流闸门在真实并发下的行为（不是模拟状态，是真的 Promise.all 并发打）；
 *   三、单条写工具在"内容相同、confirm 流程走两遍"时的幂等缺口——T56 P0-2 的实测复现
 *      （审计已经读代码坐实了这个缺口，这里补一次运行时复现，把"确认"升级到"实测确认"）。
 */
describe('Agent MCP Layer 1 stress sweep (T56)', () => {
    let app: NestFastifyApplication;
    let backend: Server;
    let backendListening = false;
    let baseUrl: string;
    const backendRequests: Array<{ method: string; path: string; body: Record<string, unknown> | null }> = [];
    const previousEnv = {
        NODE_ENV: process.env.NODE_ENV,
        BACKEND_API_URL: process.env.BACKEND_API_URL,
        BACKEND_MCP_SERVICE_TOKEN: process.env.BACKEND_MCP_SERVICE_TOKEN,
        MCP_ALLOWED_ORIGINS: process.env.MCP_ALLOWED_ORIGINS,
    };

    beforeAll(async () => {
        backend = createServer((request, response) => {
            void handleStressBackendRequest(request, response, backendRequests);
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
    }, 30_000);

    afterAll(async () => {
        await app?.close();
        if (backendListening) await close(backend);
        restoreEnv('NODE_ENV', previousEnv.NODE_ENV);
        restoreEnv('BACKEND_API_URL', previousEnv.BACKEND_API_URL);
        restoreEnv('BACKEND_MCP_SERVICE_TOKEN', previousEnv.BACKEND_MCP_SERVICE_TOKEN);
        restoreEnv('MCP_ALLOWED_ORIGINS', previousEnv.MCP_ALLOWED_ORIGINS);
    });

    afterEach(() => {
        backendRequests.length = 0;
        stressIdempotencyStore.clear();
    });

    // ---- 一、36 个工具的空参数崩溃安全扫描 ----
    // 目的不是断言每个工具"该不该接受空参数"（那是各工具自己 schema 的业务决定，已由各自
    // .tool.spec.ts 覆盖），而是断言：无论哪个工具、传什么样的畸形输入，MCP 层都必须优雅地
    // 返回一个结构完整的 envelope，绝不能整条连接崩掉、挂起或让服务端抛出未捕获异常——这正是
    // 附件E/附件B 两份审计里点名过的"顶层组合器导致 Claude 执行路径整体 400、零产出"那类事故
    // 的通用防线。目录中的全部工具在真实 HTTP+auth+并发闸这条完整链路上跑一遍，是现有
    // mcp.integration.spec.ts 里没有做过的角度（那边是挑了几个代表性工具分别测）。
    it('every catalog tool survives an empty-arguments call without crashing the connection', async () => {
        const client = await connectStressClient(baseUrl, 'stress-empty-args-sweep');
        try {
            const listed = await client.listTools();
            expect(listed.tools.length).toBe(AGENT_MCP_TOOL_NAMES.length);

            const outcomes = await Promise.all(listed.tools.map(async (tool) => {
                try {
                    const result = await client.callTool({ name: tool.name, arguments: {} });
                    return { name: tool.name, crashed: false, result };
                } catch (error) {
                    // 真走到这里说明连接本身断了、或者抛出的不是"这次调用被拒绝"这种正常
                    // 语义的异常（比如 SDK 层的参数预校验失败，会正常返回 isError:true 的
                    // 结果而不是抛异常）——这才是这条测试真正要防的"崩溃"。
                    return { name: tool.name, crashed: true, error: String(error) };
                }
            }));

            const crashed = outcomes.filter((outcome) => outcome.crashed);
            expect(crashed).toEqual([]);

            // 每个工具的返回都必须是结构完整的 MCP 结果（非空 content 数组）——不要求
            // content 里的文本一定是我们自己的 JSON envelope：SDK 自身的顶层参数预校验
            // （在走到工具 handle() 之前，针对必填字段缺失等情况）会直接生成一段人类可读的
            // "MCP error: ..." 纯文本，这同样是"优雅拒绝"而不是"崩溃"，两种拒绝形式都算通过。
            for (const outcome of outcomes) {
                if (outcome.crashed) continue;
                const content = (outcome.result as { content?: unknown[] }).content;
                expect(Array.isArray(content) && content.length > 0, `tool ${outcome.name} returned an empty/malformed result`).toBe(true);
            }
        } finally {
            await client.close();
        }
    }, 30_000);

    // ---- 二、并发闸门（McpConcurrencyService）在真实并发下的行为 ----
    it('rejects requests beyond the in-flight cap with a busy error, and releases capacity afterward', async () => {
        const config = app.get(AppConfigService);
        const cap = 3;
        const inFlightSpy = jest_spyOn(config, 'mcpMaxInFlightRequests', cap);
        try {
            // stub backend 对带 x-stress-delay-ms 头的请求人为延迟，制造真实的请求重叠窗口——
            // 没有这个延迟，本机回环网络太快，Promise.all 打出去的请求大概率不会真正同时在途。
            const headersFor = (id: number) => ({
                Accept: 'application/json, text/event-stream',
                Authorization: `Bearer stress-inflight-user-${id}`,
                'Content-Type': 'application/json',
                'MCP-Protocol-Version': '2025-11-25',
                'x-stress-delay-ms': '200',
            });
            const fireOne = (id: number) => fetch(`${baseUrl}/agent-mcp/mcp`, {
                method: 'POST',
                headers: headersFor(id),
                body: JSON.stringify({
                    jsonrpc: '2.0',
                    id,
                    method: 'tools/call',
                    params: { name: 'codrive.user.me', arguments: {} },
                }),
            });

            const burstSize = cap + 2;
            const responses = await Promise.all(
                Array.from({ length: burstSize }, (_, index) => fireOne(index + 1)),
            );
            const statuses = responses.map((response) => response.status).sort();
            const succeeded = statuses.filter((status) => status === 200);
            const busy = statuses.filter((status) => status === 503);
            expect(succeeded.length).toBe(cap);
            expect(busy.length).toBe(burstSize - cap);

            // 容量必须在突发结束后正确释放——不是"暂时降级"，是真的回到可用状态，
            // 否则就是一次性打满后永久卡死（比限流更严重的一种崩溃形态）。
            const followUp = await fireOne(999);
            expect(followUp.status).toBe(200);
        } finally {
            inFlightSpy.mockRestore();
        }
    }, 30_000);

    // ---- 三、限流闸门（McpRateLimitService）在真实连续调用下的行为 ----
    it('rejects requests beyond the per-credential rate limit with 429 and a positive retry-after', async () => {
        const config = app.get(AppConfigService);
        const maxRequests = jest_spyOn(config, 'mcpRateLimitMaxRequests', 2);
        try {
            const headers = {
                Accept: 'application/json, text/event-stream',
                Authorization: 'Bearer stress-rate-limit-user',
                'Content-Type': 'application/json',
                'MCP-Protocol-Version': '2025-11-25',
            };
            const call = (id: number) => fetch(`${baseUrl}/agent-mcp/mcp`, {
                method: 'POST',
                headers,
                body: JSON.stringify({ jsonrpc: '2.0', id, method: 'tools/list', params: {} }),
            });

            const first = await call(1);
            const second = await call(2);
            const third = await call(3);

            expect(first.status).toBe(200);
            expect(second.status).toBe(200);
            expect(third.status).toBe(429);
            expect(Number(third.headers.get('retry-after'))).toBeGreaterThan(0);
            await expect(third.json()).resolves.toMatchObject({
                error: { code: -32002, message: 'MCP request rate limit exceeded' },
            });
        } finally {
            maxRequests.mockRestore();
        }
    }, 30_000);

    // ---- 四、T57 修复验证：单条写工具内容相同、走两遍确认流程，现在应该只落一条真实记录 ----
    // T56 审计阶段曾用这条测试实测复现过缺口（两次独立确认各建出一条记录）；T57 已经在
    // backend 的 withAgentActionTransaction 里补上按 idempotency_key 查重重放（agent_mcp_
    // audit_logic.go），agent-mcp 这边也已经计算并透传这个字段（write-tool-executor.service.ts）。
    // 这里把同一条测试场景反过来验证修复生效：两次独立确认必须落到同一个 bug id 上。
    it('P0-2 fix: two independent confirm flows for byte-identical bug.save content resolve to the same underlying bug', async () => {
        const config = app.get(AppConfigService);
        const secretSpy = jest_spyOn(config, 'mcpWriteConfirmSecret', 'stress-write-confirm-secret');
        const client = await connectStressClient(baseUrl, 'stress-idempotency-gap');
        try {
            const payload = {
                title: 'T57 幂等键修复验证——同内容重复确认',
                bug_info: '验证单条写路径的内容级幂等键生效，非真实缺陷。',
                severity: 'critical',
                bug_type: 'functional',
                client_types: ['web'],
                discovery_method: 'testing',
                discovery_phase: 'qa',
                primary_business_id: 'business-1',
            };

            // 第一轮：无 confirm_token → 拿到确认票 → 带票重发 → backend 收到第 1 次创建。
            const firstAttempt = await client.callTool({ name: 'codrive.bug.save', arguments: payload });
            const firstBlocked = toolEnvelope(firstAttempt) as {
                error?: { code?: string; details?: { confirm_token?: string } };
            };
            expect(firstBlocked.error?.code).toBe('CONFIRM_REQUIRED');
            const firstToken = firstBlocked.error?.details?.confirm_token;
            expect(typeof firstToken).toBe('string');

            const firstConfirmed = await client.callTool({
                name: 'codrive.bug.save',
                arguments: { ...payload, confirm_token: firstToken },
            });
            assertSuccessfulEnvelope(toolEnvelope(firstConfirmed));

            // 第二轮：完全独立的一次确认流程（模拟"上一轮结果不明、新一轮会话不记得
            // action_id、模型只好把同样内容再走一遍确认"）——同样的 payload，重新走确认，
            // 拿到一张全新的票，同样能把第 2 次创建打到 backend。
            const secondAttempt = await client.callTool({ name: 'codrive.bug.save', arguments: payload });
            const secondBlocked = toolEnvelope(secondAttempt) as {
                error?: { code?: string; details?: { confirm_token?: string } };
            };
            const secondToken = secondBlocked.error?.details?.confirm_token;
            expect(typeof secondToken).toBe('string');
            expect(secondToken).not.toBe(firstToken);

            const secondConfirmed = await client.callTool({
                name: 'codrive.bug.save',
                arguments: { ...payload, confirm_token: secondToken },
            });
            assertSuccessfulEnvelope(toolEnvelope(secondConfirmed));

            // agent-mcp 侧仍然会对两次独立确认各发一次 POST（这是预期行为——去重判断发生在
            // backend 内部，agent-mcp 不需要、也不应该自己猜"这是不是重复"）；两次请求携带的
            // idempotency_key 必须相同（同一份 tool+arguments 内容），backend 才有依据识别。
            const createCalls = backendRequests.filter((request) => request.method === 'POST' && request.path === '/api/agent/bugs');
            expect(createCalls).toHaveLength(2);
            const idempotencyKeys = createCalls.map((request) => (request.body?.mcp_context as Record<string, unknown> | undefined)?.idempotency_key);
            expect(idempotencyKeys[0]).toBe(idempotencyKeys[1]);
            expect(typeof idempotencyKeys[0]).toBe('string');

            // 修复生效的关键断言：两次确认最终指向同一个 bug——不是两条独立记录。
            const firstResult = (toolEnvelope(firstConfirmed) as { result?: { id?: string } }).result;
            const secondResult = (toolEnvelope(secondConfirmed) as { result?: { id?: string } }).result;
            expect(firstResult?.id).toBeTruthy();
            expect(secondResult?.id).toBe(firstResult?.id);

            // 两次响应各自的 action_id 仍然对应各自那次调用（不是共用同一个 action_id）——
            // 这保证了 agent-mcp 的 toBackendWriteToolResult 校验、以及模型拿着当次 action_id
            // 去查 codrive.action.result 都能对上号；"同一份内容不重复创建"和"每次调用有自己
            // 独立的可追溯 action_id"两件事并不矛盾，backend 两者都做到了。
            const firstActionId = (toolEnvelope(firstConfirmed) as { action_id?: string }).action_id;
            const secondActionId = (toolEnvelope(secondConfirmed) as { action_id?: string }).action_id;
            expect(firstActionId).toBeTruthy();
            expect(secondActionId).toBeTruthy();
            expect(secondActionId).not.toBe(firstActionId);
        } finally {
            secretSpy.mockRestore();
            await client.close();
        }
    }, 30_000);

    function jest_spyOn<K extends 'mcpMaxInFlightRequests' | 'mcpRateLimitMaxRequests'>(
        config: AppConfigService,
        key: K,
        value: number,
    ): { mockRestore: () => void };
    function jest_spyOn(
        config: AppConfigService,
        key: 'mcpWriteConfirmSecret',
        value: string,
    ): { mockRestore: () => void };
    function jest_spyOn(config: AppConfigService, key: string, value: number | string) {
        // 覆盖的是 config 这个具体实例上的属性（instance own-property 会遮住原型上的 getter），
        // 原型本身从未被动过——所以恢复只需要删掉这个实例属性，原型的真实 getter 自然重新生效。
        // （踩过一次坑：最初误写成"保存并恢复原型描述符"，实际改的是实例，恢复的是原型，
        // 两者对不上，导致 mock 值在 mockRestore() 之后仍然残留，后一个测试跟着遭殃。）
        Object.defineProperty(config, key, { configurable: true, get: () => value });
        return {
            mockRestore: () => {
                delete (config as unknown as Record<string, unknown>)[key];
            },
        };
    }

    async function connectStressClient(url: string, requestId: string): Promise<Client> {
        const transport = new StreamableHTTPClientTransport(new URL(`${url}/agent-mcp/mcp`), {
            requestInit: {
                headers: {
                    Authorization: `Bearer ${requestId}`,
                    'X-MCP-Client-ID': 'stress-suite',
                    'X-Request-ID': requestId,
                },
            },
        });
        const client = new Client({ name: 'agent-mcp-stress-test', version: '1.0.0' });
        await client.connect(transport);
        return client;
    }
});

/** T57（P0-2 修复后）：真实 backend 现在按 idempotency_key 查重重放（agent_mcp_audit_logic.go
 * 的 replayAgentActionByIdempotencyKey）——这个 stub 是手写的假 backend，不会自动继承那份
 * Go 代码的行为，所以在这里补一份对等的最小模拟，让这条集成测试能验证到"修复后的样子"，
 * 而不是永远停留在验证"修复前的样子"。真正的行为验证仍以 agent_mcp_audit_logic_test.go 里
 * 的 Go 单测为准，这里只是 agent-mcp 这一侧对"backend 现在会去重"这件事的端到端确认。 */
const stressIdempotencyStore = new Map<string, { bugId: string; bugNo: string }>();

async function handleStressBackendRequest(
    request: IncomingMessage,
    response: ServerResponse,
    requests: Array<{ method: string; path: string; body: Record<string, unknown> | null }>,
): Promise<void> {
    const body = await readJSONBody(request);
    const delayHeader = request.headers['x-stress-delay-ms'];
    const delayMs = typeof delayHeader === 'string' ? Number(delayHeader) : 0;
    if (delayMs > 0) await new Promise((resolve) => setTimeout(resolve, delayMs));

    requests.push({ method: request.method ?? '', path: request.url ?? '', body });

    let data: unknown = { id: 'req-1' };
    if (request.url === '/api/agent/session') {
        data = {
            user_id: 'user-1',
            auth_mode: 'platform_session',
            scopes: [],
            // 用例管理四个工具按会话 case_capabilities 放量；本扫描的目的就是把目录
            // **全量**过一遍，所以这里直接放量，让 64 个工具都进入空参数扫描。
            case_capabilities: { enabled: true, available_business_ids: ['business-1'] },
        };
    } else if (request.url === '/api/agent/health/ready') {
        data = { status: 'ready' };
    } else if (request.url === '/api/agent/entities:resolve') {
        const entityType = String((body?.entity_types as string[] | undefined)?.[0] ?? 'user');
        const id = String(body?.query ?? 'user-1');
        data = { resolution: 'resolved', entity: { entity_type: entityType, id, display_name: `${entityType} name` }, candidates: [] };
    } else if (request.url === '/api/agent/bugs' && request.method === 'POST') {
        const mcpContext = body?.mcp_context as Record<string, unknown> | undefined;
        const actionId = mcpContext?.action_id;
        const idempotencyKey = typeof mcpContext?.idempotency_key === 'string' ? mcpContext.idempotency_key : undefined;
        const existing = idempotencyKey ? stressIdempotencyStore.get(idempotencyKey) : undefined;
        const bugId = existing?.bugId ?? `bug-${String(actionId)}`;
        const bugNo = existing?.bugNo ?? `BUG-${String(actionId)}`;
        if (idempotencyKey && !existing) stressIdempotencyStore.set(idempotencyKey, { bugId, bugNo });
        data = {
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result: { id: bugId, bug_no: bugNo, title: (body?.arguments as Record<string, unknown> | undefined)?.title, status: 'open', severity: 'critical', requirement_id: null, created_by_user_id: 'user-1' },
            result_ref: `/api/agent/actions/${String(actionId)}/result`,
            error: null,
            change_records: [],
        };
    } else if (request.url === '/api/agent/current-user') {
        data = { user_id: 'user-1', name: 'Stress User' };
    }

    response.writeHead(200, { 'Content-Type': 'application/json' });
    response.end(JSON.stringify({ code: 200, message: 'success', data }));
}

async function readJSONBody(request: IncomingMessage): Promise<Record<string, unknown> | null> {
    const chunks: Buffer[] = [];
    for await (const chunk of request) chunks.push(Buffer.from(chunk));
    if (chunks.length === 0) return null;
    return JSON.parse(Buffer.concat(chunks).toString('utf8')) as Record<string, unknown>;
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
