import { Logger } from '@nestjs/common';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { InMemoryTransport } from '@modelcontextprotocol/sdk/inMemory.js';
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AbeeTodosTool } from '../tools/abee-todos.tool';
import { userContext } from '../auth/user-context';
import type { AppConfigService } from '../config/config.service';
import type { ToolExecutionLogger } from '../observability/tool-execution-logger.service';
import type { McpTool } from '../tools/mcp-tool.interface';
import { succeeded, toToolResult } from '../tools/result';
import { McpServerFactory } from './mcp-server.factory';
import { z } from 'zod';

const config = {
    mcpServer: { name: 'agent-mcp-test', version: '1.0.0' },
    mcpMaxResponseBytes: 1024 * 1024,
} as AppConfigService;

describe('McpServerFactory', () => {
    beforeEach(() => {
        vi.spyOn(Logger.prototype, 'debug').mockImplementation(() => undefined);
        vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    it('delivers TODO semantics through SDK output-schema validation', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], has_more: false, unverified_count: 0, checked_at: '2026-10-27T01:00:00+08:00' }) };
        const factory = new McpServerFactory(config, fakeObserver() as unknown as ToolExecutionLogger, [new AbeeTodosTool(api as never)]);
        const server = factory.create();
        const client = await connectClient(server);
        try {
            await client.listTools();
            const result = await client.callTool({ name: 'codrive.abee.todos', arguments: {} });
            expect(result.isError).not.toBe(true);
            expect(result.structuredContent).toMatchObject({ ok: true, result: { field_semantics: { completed_at: expect.any(String), time_display: expect.any(String) } } });
        } finally {
            await client.close();
            await server.close();
        }
    });

    it('logs a successful tool lifecycle with safe request context', async () => {
        const tool = successfulTool();
        const observer = fakeObserver();
        const factory = new McpServerFactory(
            config,
            observer as unknown as ToolExecutionLogger,
            [tool],
        );
        const server = userContext.run({
            token: 'must-not-be-observed',
            clientId: 'client-1',
            requestId: 'request-1',
            runId: 'run-1',
        }, () => factory.create());
        const client = await connectClient(server);

        try {
            const result = await client.callTool({
                name: 'codrive.test',
                arguments: {},
            });

            expect(result).toMatchObject({
                content: [{ type: 'text', text: '{"ok":true,"status":"succeeded","result":{},"error":null}' }],
            });
            expect(observer.start).toHaveBeenCalledTimes(1);
            expect(observer.start).toHaveBeenCalledWith('codrive.test', {
                clientId: 'client-1',
                requestId: 'request-1',
                runId: 'run-1',
                rpcRequestId: expect.any(String),
            }, {});
            expect(observer.finish).toHaveBeenCalledTimes(1);
            expect(observer.finish).toHaveBeenCalledWith(
                'codrive.test',
                expect.any(Object),
                1000,
                expect.objectContaining({
                    structuredContent: expect.objectContaining({ ok: true }),
                }),
            );
            expect(observer.exception).not.toHaveBeenCalled();
        } finally {
            await client.close();
        }
    });

    it('exposes a Cursor-safe alias while executing and logging the canonical tool', async () => {
        const tool = successfulTool();
        const observer = fakeObserver();
        const factory = new McpServerFactory(
            config,
            observer as unknown as ToolExecutionLogger,
            [tool],
        );
        const server = userContext.run({
            token: 'must-not-be-observed',
            clientId: 'cursor',
            requestId: 'cursor-request-1',
        }, () => factory.create({ surface: 'cursor' }));
        const client = await connectClient(server);

        try {
            const listed = await client.listTools();
            expect(listed.tools.map((item) => item.name)).toEqual(['codrive_test']);

            const result = await client.callTool({ name: 'codrive_test', arguments: {} });
            expect(result).toMatchObject({
                structuredContent: expect.objectContaining({ ok: true }),
            });
            expect(observer.start).toHaveBeenCalledWith(
                'codrive.test',
                expect.objectContaining({ clientId: 'cursor' }),
                {},
            );
            expect(observer.finish).toHaveBeenCalledWith(
                'codrive.test',
                expect.any(Object),
                1000,
                expect.any(Object),
            );
        } finally {
            await client.close();
        }
    });

    it('logs a thrown tool exception and returns its diagnostic details', async () => {
        const error = new TypeError('secret');
        const tool: McpTool = {
            name: 'codrive.fail',
            description: 'failing tool',
            inputSchema: {},
            outputSchema: testOutputSchema,
            handle: vi.fn().mockRejectedValue(error),
        };
        const observer = fakeObserver();
        const factory = new McpServerFactory(
            config,
            observer as unknown as ToolExecutionLogger,
            [tool],
        );
        const server = userContext.run({
            token: 'must-not-be-observed',
            clientId: 'client-1',
            requestId: 'request-1',
            runId: 'run-1',
        }, () => factory.create());
        const client = await connectClient(server);

        try {
            const result = await client.callTool({
                name: 'codrive.fail',
                arguments: {},
            });

            expect(result).toMatchObject({ isError: true });
            expect(JSON.parse(String((result.content as Array<{ text: string }>)[0]?.text))).toEqual({
                ok: false,
                status: 'failed',
                result: null,
                error: {
                    code: 'INTERNAL_ERROR',
                    message: 'secret',
                    details: { name: 'TypeError' },
                },
            });
            expect(JSON.stringify(result)).toContain('secret');
            expect(observer.exception).toHaveBeenCalledTimes(1);
            expect(observer.exception).toHaveBeenCalledWith(
                'codrive.fail',
                expect.objectContaining({
                    clientId: 'client-1',
                    requestId: 'request-1',
                    runId: 'run-1',
                }),
                1000,
                error,
            );
            expect(observer.finish).not.toHaveBeenCalled();
        } finally {
            await client.close();
        }
    });

    it('continues tool execution with a fallback timestamp when start logging throws', async () => {
        vi.spyOn(Date, 'now').mockReturnValue(2000);
        const tool = successfulTool();
        const observer = fakeObserver();
        observer.start.mockImplementation(() => {
            throw new Error('start logging failed');
        });
        const factory = new McpServerFactory(
            config,
            observer as unknown as ToolExecutionLogger,
            [tool],
        );
        const server = factory.create();
        const client = await connectClient(server);

        try {
            const result = await client.callTool({
                name: 'codrive.test',
                arguments: {},
            });

            expect(result).toMatchObject({
                content: [{ type: 'text', text: '{"ok":true,"status":"succeeded","result":{},"error":null}' }],
            });
            expect(tool.handle).toHaveBeenCalledTimes(1);
            expect(observer.finish).toHaveBeenCalledWith(
                'codrive.test',
                expect.objectContaining({ requestId: 'unknown' }),
                2000,
                expect.any(Object),
            );
            expect(observer.exception).not.toHaveBeenCalled();
        } finally {
            await client.close();
        }
    });

    it('returns a successful tool result when finish logging throws', async () => {
        const tool = successfulTool();
        const observer = fakeObserver();
        observer.finish.mockImplementation(() => {
            throw new Error('finish logging failed');
        });
        const factory = new McpServerFactory(
            config,
            observer as unknown as ToolExecutionLogger,
            [tool],
        );
        const server = factory.create();
        const client = await connectClient(server);

        try {
            const result = await client.callTool({
                name: 'codrive.test',
                arguments: {},
            });

            expect(result).toMatchObject({
                content: [{ type: 'text', text: '{"ok":true,"status":"succeeded","result":{},"error":null}' }],
            });
            expect(result.isError).toBeUndefined();
            expect(observer.exception).not.toHaveBeenCalled();
        } finally {
            await client.close();
        }
    });

    it('keeps complete JSON text and structured content identical for large results within the limit', async () => {
        const tool: McpTool = {
            name: 'codrive.large',
            description: 'large result',
            inputSchema: {},
            outputSchema: testOutputSchema,
            handle: vi.fn().mockResolvedValue(toToolResult(succeeded({ payload: 'x'.repeat(70 * 1024) }))),
        };
        const server = new McpServerFactory(
            config,
            fakeObserver() as unknown as ToolExecutionLogger,
            [tool],
        ).create();
        const client = await connectClient(server);
        try {
            const result = await client.callTool({ name: tool.name, arguments: {} });
            const text = JSON.parse(String((result.content as Array<{ text: string }>)[0]?.text));
            expect(text).toEqual(result.structuredContent);
            expect(String((text.result as { payload: string }).payload)).toHaveLength(70 * 1024);
        } finally {
            await client.close();
        }
    });

    it('returns a stable error instead of silently making content and structured content differ', async () => {
        const tool: McpTool = {
            name: 'codrive.too-large',
            description: 'oversized result',
            inputSchema: {},
            outputSchema: testOutputSchema,
            handle: vi.fn().mockResolvedValue(toToolResult(succeeded({ payload: 'x'.repeat(4 * 1024) }))),
        };
        const server = new McpServerFactory(
            { ...config, mcpMaxResponseBytes: 1024 } as AppConfigService,
            fakeObserver() as unknown as ToolExecutionLogger,
            [tool],
        ).create();
        const client = await connectClient(server);
        try {
            const result = await client.callTool({ name: tool.name, arguments: {} });
            const text = JSON.parse(String((result.content as Array<{ text: string }>)[0]?.text));
            expect(result.isError).toBe(true);
            expect(text).toEqual(result.structuredContent);
            expect(text).toMatchObject({
                ok: false,
                status: 'failed',
                result: null,
                error: { code: 'RESPONSE_TOO_LARGE', details: null },
            });
        } finally {
            await client.close();
        }
    });

    it('preserves the original tool error when exception logging throws', async () => {
        const toolError = new TypeError('secret');
        const tool: McpTool = {
            name: 'codrive.fail',
            description: 'failing tool',
            inputSchema: {},
            outputSchema: testOutputSchema,
            handle: vi.fn().mockRejectedValue(toolError),
        };
        const observer = fakeObserver();
        observer.exception.mockImplementation(() => {
            throw new Error('exception logging failed');
        });
        const factory = new McpServerFactory(
            config,
            observer as unknown as ToolExecutionLogger,
            [tool],
        );
        const server = factory.create();
        const client = await connectClient(server);

        try {
            const result = await client.callTool({
                name: 'codrive.fail',
                arguments: {},
            });

            expect(result).toMatchObject({ isError: true });
            expect(JSON.parse(String((result.content as Array<{ text: string }>)[0]?.text))).toMatchObject({
                ok: false,
                status: 'failed',
                result: null,
                error: {
                    code: 'INTERNAL_ERROR',
                    message: 'secret',
                    details: { name: 'TypeError' },
                },
            });
            expect(JSON.stringify(result)).toContain('secret');
            expect(observer.exception).toHaveBeenCalledWith(
                'codrive.fail',
                expect.objectContaining({ requestId: 'unknown' }),
                1000,
                toolError,
            );
        } finally {
            await client.close();
        }
    });

    it('turns an unserializable tool result into a diagnostic MCP error', async () => {
        const tool: McpTool = {
            name: 'codrive.unserializable',
            description: 'unserializable tool',
            inputSchema: {},
            outputSchema: testOutputSchema,
            handle: vi.fn().mockResolvedValue({
                content: [{ type: 'text', text: 'invalid result' }],
                structuredContent: { count: 1n },
            } as never),
        };
        const observer = fakeObserver();
        const server = new McpServerFactory(
            config,
            observer as unknown as ToolExecutionLogger,
            [tool],
        ).create();
        const client = await connectClient(server);

        try {
            const result = await client.callTool({ name: tool.name, arguments: {} });
            expect(result).toMatchObject({ isError: true });
            expect(JSON.parse(String((result.content as Array<{ text: string }>)[0]?.text))).toMatchObject({
                ok: false,
                status: 'failed',
                error: {
                    code: 'INTERNAL_ERROR',
                    message: expect.stringContaining('BigInt'),
                    details: { name: 'TypeError' },
                },
            });
            expect(observer.exception).toHaveBeenCalledOnce();
        } finally {
            await client.close();
        }
    });

    it('still enforces the response limit for a thrown diagnostic message', async () => {
        const tool: McpTool = {
            name: 'codrive.large-error',
            description: 'large error tool',
            inputSchema: {},
            outputSchema: testOutputSchema,
            handle: vi.fn().mockRejectedValue(new Error('x'.repeat(4 * 1024))),
        };
        const server = new McpServerFactory(
            { ...config, mcpMaxResponseBytes: 1024 } as AppConfigService,
            fakeObserver() as unknown as ToolExecutionLogger,
            [tool],
        ).create();
        const client = await connectClient(server);

        try {
            const result = await client.callTool({ name: tool.name, arguments: {} });
            expect(result).toMatchObject({ isError: true });
            expect(JSON.parse(String((result.content as Array<{ text: string }>)[0]?.text))).toMatchObject({
                error: { code: 'RESPONSE_TOO_LARGE' },
            });
        } finally {
            await client.close();
        }
    });

    it('registers only the provided tool subset under the given server name', async () => {
        const tool = successfulTool();
        const factory = new McpServerFactory(
            config,
            fakeObserver() as unknown as ToolExecutionLogger,
            [successfulTool(), tool],
        );
        const server = factory.create({
            tools: [tool],
            name: 'gateai-aicp-context-mcp',
        });
        const client = await connectClient(server);

        try {
            const listed = await client.listTools();
            expect(listed.tools.map((item) => item.name)).toEqual(['codrive.test']);
            expect(client.getServerVersion()).toMatchObject({
                name: 'gateai-aicp-context-mcp',
                version: '1.0.0',
            });
        } finally {
            await client.close();
        }
    });

    it('logs the registered tool catalog at info once per factory lifetime', () => {
        const log = vi.mocked(Logger.prototype.log);
        const factory = new McpServerFactory(
            config,
            fakeObserver() as unknown as ToolExecutionLogger,
            [successfulTool()],
        );

        factory.create();
        factory.create();

        expect(log.mock.calls.filter(
            ([message]) => message === 'registered 1 MCP tool(s)',
        )).toHaveLength(1);
    });

    it('returns stateless servers and marks the catalog logged when info logging throws', () => {
        const log = vi.mocked(Logger.prototype.log).mockImplementation(() => {
            throw new Error('catalog logging failed');
        });
        const factory = new McpServerFactory(
            config,
            fakeObserver() as unknown as ToolExecutionLogger,
            [successfulTool()],
        );

        const first = factory.create();
        const second = factory.create();

        expect(first).toBeInstanceOf(McpServer);
        expect(second).toBeInstanceOf(McpServer);
        expect(second).not.toBe(first);
        expect(log).toHaveBeenCalledTimes(1);
    });

    // 用例管理能力位（§4.0-5）：case 工具按会话 case_capabilities.enabled 放量，
    // api_credential 与 platform_session 同口径；enabled=false 或缺失一律不暴露。
    describe('case capability gating', () => {
        const catalog = () => [
            namedTool('codrive.requirement.list'),
            namedTool('codrive.case_field_rule.list'),
            namedTool('codrive.case_set.get'),
            namedTool('codrive.case_set.save'),
            namedTool('codrive.case_write_request.get'),
        ];
        const listNames = async (context: Parameters<typeof userContext.run>[0]) => {
            const factory = new McpServerFactory(
                config,
                fakeObserver() as unknown as ToolExecutionLogger,
                catalog(),
            );
            const server = userContext.run(context, () => factory.create());
            const client = await connectClient(server);
            try {
                return (await client.listTools()).tools.map((tool) => tool.name).sort();
            } finally {
                await client.close();
            }
        };

        it('platform_session 未放量（标志缺失）时不暴露任何 case 工具', async () => {
            const names = await listNames({
                token: 't', requestId: 'r-1', authMode: 'platform_session',
            });

            expect(names).toEqual(['codrive.requirement.list']);
        });

        it('platform_session 放量后四个 case 工具全部可见', async () => {
            const names = await listNames({
                token: 't', requestId: 'r-2', authMode: 'platform_session', caseCapabilitiesEnabled: true,
            });

            expect(names).toEqual([
                'codrive.case_field_rule.list',
                'codrive.case_set.get',
                'codrive.case_set.save',
                'codrive.case_write_request.get',
                'codrive.requirement.list',
            ]);
        });

        it('api_credential 写凭证也要看能力位：enabled=false 一个 case 工具都不给', async () => {
            const names = await listNames({
                token: 't', requestId: 'r-3', authMode: 'api_credential',
                scopes: ['codrive:read', 'codrive:write'], caseCapabilitiesEnabled: false,
            });

            expect(names).toEqual(['codrive.requirement.list']);
        });

        it('api_credential 放量后仍叠加 scope 过滤：只读凭证看不到 case_set.save', async () => {
            const names = await listNames({
                token: 't', requestId: 'r-4', authMode: 'api_credential',
                scopes: ['codrive:read'], caseCapabilitiesEnabled: true,
            });

            expect(names).toEqual([
                'codrive.case_field_rule.list',
                'codrive.case_set.get',
                'codrive.case_write_request.get',
                'codrive.requirement.list',
            ]);
        });
    });
});

function successfulTool(): McpTool {
    return namedTool('codrive.test');
}

function namedTool(name: string): McpTool {
    return {
        name,
        description: 'test tool',
        inputSchema: {},
        outputSchema: testOutputSchema,
        handle: vi.fn().mockResolvedValue(toToolResult(succeeded({}))),
    };
}

const testOutputSchema = z.object({}).passthrough();

function fakeObserver() {
    return {
        start: vi.fn().mockReturnValue(1000),
        finish: vi.fn(),
        exception: vi.fn(),
    } satisfies Pick<ToolExecutionLogger, 'start' | 'finish' | 'exception'>;
}

async function connectClient(server: McpServer): Promise<Client> {
    const [clientTransport, serverTransport] = InMemoryTransport.createLinkedPair();
    await server.connect(serverTransport);
    const client = new Client({ name: 'factory-test', version: '1.0.0' });
    await client.connect(clientTransport);
    return client;
}

describe('BUG read credentials', () => {
    it.each(['standard', 'cursor'] as const)('exposes only BUG reads on %s', async (surface) => {
        const names = ['codrive.bug.search', 'codrive.bug.get', 'codrive.bug.save', 'codrive.requirement.list', 'codrive.context.read'];
        const tools = names.map((name) => ({ ...successfulTool(), name }));
        const factory = new McpServerFactory(config, fakeObserver() as never, tools);
        const server = userContext.run({ token: 'amcp-test', requestId: 'r', authMode: 'api_credential', scopes: ['codrive:bug:read'] }, () => factory.create({ surface }));
        const client = await connectClient(server);
        try {
            expect((await client.listTools()).tools.map((tool) => tool.name)).toEqual(surface === 'cursor'
                ? ['codrive_bug_search', 'codrive_bug_get'] : names.slice(0, 2));
            expect(client.getInstructions()).not.toContain('requirement.list');
            expect(client.getInstructions()).not.toContain('user.me');
            const denied = await client.callTool({ name: surface === 'cursor' ? 'codrive_bug_save' : 'codrive.bug.save', arguments: {} });
            expect(denied.isError).toBe(true);
        } finally { await client.close(); }
    });

    it('rejects mixed privileged and general scopes', async () => {
        const factory = new McpServerFactory(config, fakeObserver() as never, [{ ...successfulTool(), name: 'codrive.bug.save' }]);
        const server = userContext.run({ token: 'amcp-test', requestId: 'r', authMode: 'api_credential', scopes: ['codrive:bug:read', 'codrive:write'] }, () => factory.create());
        const client = await connectClient(server);
        try { expect((await client.listTools()).tools).toEqual([]); }
        finally { await client.close(); }
    });
});

it('keeps normalized BUG scopes on the metadata-only log path', async () => {
    const observer = fakeObserver();
    const factory = new McpServerFactory(config, observer as never, [{ ...successfulTool(), name: 'codrive.bug.search' }]);
    const server = userContext.run({ token: 'amcp-test', requestId: 'r', authMode: 'api_credential', credentialId: 'c', userId: 'u', scopes: [' codrive:bug:read '] }, () => factory.create());
    const client = await connectClient(server);
    try {
        await client.callTool({ name: 'codrive.bug.search', arguments: {} });
        expect(observer.start).toHaveBeenCalledWith('codrive.bug.search', expect.objectContaining({ metadataOnly: true, credentialId: 'c', userId: 'u' }), {});
        expect(client.getInstructions()).not.toContain('user.me');
    } finally { await client.close(); }
});
