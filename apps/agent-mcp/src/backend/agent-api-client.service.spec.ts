import { Logger } from '@nestjs/common';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { userContext } from '../auth/user-context';
import { AgentApiClient } from './agent-api-client.service';
import { toolCallContext } from '../mcp/tool-call-context';

const config = {
    backendApiUrl: 'http://backend.test',
    backendTimeoutMs: 5000,
    backendMcpServiceToken: 'service-token',
    mcpLogStartEvents: false,
} as never;

describe('AgentApiClient', () => {
    beforeEach(() => {
        vi.spyOn(Logger.prototype, 'debug').mockImplementation(() => undefined);
    });

    afterEach(() => {
        vi.unstubAllGlobals();
        vi.restoreAllMocks();
    });

    it('passes the verified Lark message coordinate to Backend without a model group parameter', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ data: { items: [] } }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
        }));
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);
        await userContext.run({ token: 'user-token', requestId: 'request-1', larkMessageId: 'om_message-1' }, () =>
            client.request('GET', '/api/agent/abee-daily-summaries?start_date=2026-10-08&end_date=2026-10-08'));
        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers['X-Codrive-Lark-Message-Id']).toBe('om_message-1');
        expect(headers).not.toHaveProperty('X-Codrive-Chat-Id');
    });

    it('logs bounded TODO read correlation without cursor or actor credentials', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ data: { items: [] } }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
        vi.stubGlobal('fetch', fetchMock);
        await userContext.run({ token: 'private-token-example', requestId: 'request-1', larkMessageId: 'om_private-example' }, () =>
            new AgentApiClient(config).request('GET', '/api/agent/abee-todos?view=mine&cursor=private-cursor-example'));
        const lines = vi.mocked(Logger.prototype.debug).mock.calls.flat().join(' ');
        expect(lines).toContain('/api/agent/abee-todos');
        expect(lines).toContain('lark_message_id=present');
        expect(lines).not.toContain('private-cursor-example');
        expect(lines).not.toContain('om_private-example');
        expect(lines).not.toContain('private-token-example');
    });

    it('forwards long decimal Lark message IDs unchanged', async () => {
        const messageId = '7694376770144849432';
        const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ data: { items: [] } }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
        }));
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);
        await userContext.run({ token: 'user-token', requestId: 'request-1', larkMessageId: messageId }, () =>
            client.request('GET', '/api/agent/abee-daily-summaries?start_date=2026-10-08&end_date=2026-10-08'));
        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers['X-Codrive-Lark-Message-Id']).toBe(messageId);
    });

    it('verifies the private service credential without sending user credentials', async () => {
        const cancel = vi.fn().mockResolvedValue(undefined);
        const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, body: { cancel } });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await expect(client.isReady()).resolves.toBe(true);
        expect(fetchMock).toHaveBeenCalledWith('http://backend.test/api/agent/health/ready', expect.objectContaining({
            method: 'GET',
            headers: {
                Accept: 'application/json',
                'X-MCP-Service-Token': 'service-token',
            },
        }));
        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers).not.toHaveProperty('Authorization');
        expect(cancel).toHaveBeenCalledOnce();
    });

    it('keeps readiness successful when best-effort response cleanup fails', async () => {
        const cancel = vi.fn().mockRejectedValue(new Error('already closed'));
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            body: { cancel },
        }));
        const client = new AgentApiClient(config);

        await expect(client.isReady()).resolves.toBe(true);
        expect(cancel).toHaveBeenCalledOnce();
    });

    it('reports backend readiness failures without throwing', async () => {
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')));
        const client = new AgentApiClient(config);
        await expect(client.isReady()).resolves.toBe(false);
    });

    it('does not report ready when the service credential is missing', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            body: { cancel: vi.fn().mockResolvedValue(undefined) },
        }));
        const client = new AgentApiClient({
            backendApiUrl: 'http://backend.test',
            backendTimeoutMs: 5000,
            backendMcpServiceToken: '',
            mcpLogStartEvents: false,
        } as never);

        await expect(client.checkReadiness()).resolves.toEqual({
            ready: false,
            backendReachable: true,
            serviceCredentialConfigured: false,
            serviceCredentialVerified: false,
        });
    });

    it('reports a reachable backend but not ready when the service credential is rejected', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 401,
            body: { cancel: vi.fn().mockResolvedValue(undefined) },
        }));
        const client = new AgentApiClient(config);

        await expect(client.checkReadiness()).resolves.toEqual({
            ready: false,
            backendReachable: true,
            serviceCredentialConfigured: true,
            serviceCredentialVerified: false,
        });
    });

    it('does not label a backend 5xx readiness response as reachable', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 500,
            body: { cancel: vi.fn().mockResolvedValue(undefined) },
        }));
        const client = new AgentApiClient(config);

        await expect(client.checkReadiness()).resolves.toEqual({
            ready: false,
            backendReachable: false,
            serviceCredentialConfigured: true,
            serviceCredentialVerified: false,
        });
    });

    it('rejects a backend response body above the configured byte limit', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(
            JSON.stringify({ data: { value: 'x'.repeat(128) } }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
        )));
        const client = new AgentApiClient({
            backendApiUrl: 'http://backend.test',
            backendTimeoutMs: 5000,
            backendMaxResponseBytes: 32,
            backendMcpServiceToken: 'service-token',
            mcpLogStartEvents: false,
        } as never);

        await expect(userContext.run({
            token: 'user-token',
            requestId: 'request-1',
        }, () => client.request('GET', '/api/agent/work-items:search'))).rejects.toMatchObject({
            code: 'RESPONSE_TOO_LARGE',
            message: expect.stringContaining('response exceeds the configured size limit'),
        });
    });

    it('logs safe backend success metadata without query or credentials', async () => {
        const debug = vi.mocked(Logger.prototype.debug);
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json: async () => ({ data: { id: 'req-1', secret: 'response-secret' } }),
        }));
        const client = new AgentApiClient(config);

        await userContext.run({
            token: 'user-secret',
            clientId: 'client-1',
            requestId: 'request-1',
            runId: 'run-1',
        }, () => client.request(
            'GET',
            '/api/agent/work-items:search?query=confirmation-token-secret',
            undefined,
            { actionId: 'act-1' },
        ));

        expect(debug).toHaveBeenCalledOnce();
        const output = String(debug.mock.calls[0]?.[0]);
        expect(output).toMatch(
            /^GET \/api\/agent\/work-items:search -> 200 succeeded \d+ms req=request-1 run=run-1$/,
        );
        expect(output).not.toContain('user-secret');
        expect(output).not.toContain('confirmation-token-secret');
        expect(output).not.toContain('response-secret');
    });

    it('logs an HTTP 200 terminal business failure as failed with its error code', async () => {
        const debug = vi.mocked(Logger.prototype.debug);
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json: async () => ({
                data: {
                    ok: false,
                    status: 'failed',
                    result: null,
                    error: { code: 'INTEGRATION_FAILED', message: 'Lark delivery failed', details: null },
                },
            }),
        }));
        const client = new AgentApiClient(config);

        await userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r', runId: 'run-1' },
            () => client.request('POST', '/api/agent/notifications:urge', {}),
        );

        expect(String(debug.mock.calls[0]?.[0])).toMatch(
            /^POST \/api\/agent\/notifications:urge -> 200 failed \d+ms req=r run=run-1 error=INTEGRATION_FAILED$/,
        );
    });

    it('logs a compact backend start only when start events are enabled', async () => {
        const debug = vi.mocked(Logger.prototype.debug);
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json: async () => ({ data: { id: 'req-1' } }),
        }));
        const client = new AgentApiClient({
            backendApiUrl: 'http://backend.test',
            backendTimeoutMs: 5000,
            backendMcpServiceToken: 'service-token',
            mcpLogStartEvents: true,
        } as never);

        await userContext.run({
            token: 'user-secret',
            clientId: 'client-1',
            requestId: 'request-1',
            runId: 'run-1',
        }, () => client.request('GET', '/api/agent/work-items:search'));

        expect(debug).toHaveBeenCalledTimes(2);
        expect(debug.mock.calls[0]?.[0]).toBe(
            'GET /api/agent/work-items:search started req=request-1 run=run-1 client=client-1',
        );
    });

    it('does not invent or forward a client id when the caller omits it', async () => {
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json: async () => ({ data: { id: 'req-1' } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await userContext.run({
            token: 'user-token',
            requestId: 'request-1',
        }, () => client.request('GET', '/api/agent/requirements/req-1/context'));

        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers).not.toHaveProperty('X-MCP-Client-ID');
    });

    it('redacts unsafe log identifiers and path segments without changing forwarding', async () => {
        const debug = vi.mocked(Logger.prototype.debug);
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json: async () => ({ data: { id: 'req-1' } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);
        const path = '/api/agent/requirements/req%2Fargument-secret/context?include=confirmation-secret';

        await userContext.run({
            token: 'user-forwarded-secret',
            clientId: 'client=service-token-secret',
            requestId: 'request Bearer-request-secret',
            runId: 'run?confirmation-secret',
        }, () => client.request('GET', path, undefined, {
            actionId: 'act_secret_action-secret',
        }));

        const output = debug.mock.calls.flat().join(' ');
        expect(output).toContain('/api/agent/requirements/:redacted/context');
        expect(output).not.toContain('req=');
        expect(output).not.toContain('run=');
        expect(output).not.toContain('client=');
        expect(output).not.toContain('action=');
        expect(output).not.toContain('argument-secret');
        expect(output).not.toContain('confirmation-secret');
        expect(output).not.toContain('Bearer-request-secret');
        expect(output).not.toContain('service-token-secret');
        expect(output).not.toContain('user-forwarded-secret');
        expect(fetchMock).toHaveBeenCalledWith(
            `http://backend.test${path}`,
            expect.objectContaining({
                headers: expect.objectContaining({
                    Authorization: 'Bearer user-forwarded-secret',
                    'X-MCP-Client-ID': 'client=service-token-secret',
                    'X-Request-ID': 'request Bearer-request-secret',
                    'X-Agent-Run-ID': 'run?confirmation-secret',
                }),
            }),
        );
    });

    it('logs one failed backend finish with mapped conflict metadata', async () => {
        const debug = vi.mocked(Logger.prototype.debug);
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 409,
            json: async () => ({
                code: 'OBJECT_VERSION_CONFLICT',
                message: 'version changed',
                data: null,
            }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('PATCH', '/api/agent/requirements/req-1', {}),
        )).rejects.toMatchObject({ code: 'OBJECT_VERSION_CONFLICT' });

        expect(debug).toHaveBeenCalledOnce();
        const output = String(debug.mock.calls[0]?.[0]);
        expect(output).toMatch(
            /^PATCH \/api\/agent\/requirements\/req-1 -> 409 failed \d+ms req=r error=OBJECT_VERSION_CONFLICT$/,
        );
        expect(output).not.toContain('version changed');
    });

    it('logs one unavailable backend finish without an HTTP status', async () => {
        const debug = vi.mocked(Logger.prototype.debug);
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('fetch failed')));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context'),
        )).rejects.toMatchObject({ code: 'BACKEND_UNAVAILABLE' });

        expect(debug).toHaveBeenCalledOnce();
        const output = String(debug.mock.calls[0]?.[0]);
        expect(output).toMatch(
            /^GET \/api\/agent\/requirements\/req-1\/context -> unavailable \d+ms req=r error=BACKEND_UNAVAILABLE$/,
        );
        expect(output).not.toContain('fetch failed');
    });

    it('keeps backend logging observational when the logger throws', async () => {
        vi.mocked(Logger.prototype.debug).mockImplementation(() => {
            throw new Error('debug logging failed');
        });
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json: async () => ({ data: { id: 'req-1' } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context'),
        )).resolves.toEqual({ id: 'req-1' });
        expect(fetchMock).toHaveBeenCalledOnce();
    });

    it.each([null, undefined])(
        'falls back to a root-level business result when data is %s',
        async (data) => {
            const envelope = {
                ok: true,
                status: 'succeeded',
                action_id: 'act-1',
                result: { id: 'req-1' },
                result_ref: '/api/agent/actions/act-1/result',
                error: null,
                change_records: [],
                data,
            };
            vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
                ok: true,
                status: 201,
                headers: new Headers(),
                json: async () => envelope,
            }));
            const client = new AgentApiClient(config);

            await expect(userContext.run(
                { token: 'u', clientId: 'c', requestId: 'r' },
                () => client.request('POST', '/api/agent/requirements', {}),
            )).resolves.toEqual(envelope);
        },
    );

    it('accepts a wrapper-only HTTP success response with null data', async () => {
        const debug = vi.mocked(Logger.prototype.debug);
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 201,
            headers: new Headers(),
            json: async () => ({ code: 201, message: 'success', data: null }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('POST', '/api/agent/requirements', {}, {
                actionId: 'act-1',
                deliveryMayHaveOccurred: true,
            }),
        )).resolves.toBeNull();
        expect(String(debug.mock.calls[0]?.[0])).toMatch(
            /^POST \/api\/agent\/requirements -> 201 succeeded \d+ms req=r$/,
        );
    });

    it('keeps non-nullish false data instead of falling back to the root payload', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            headers: new Headers(),
            json: async () => ({ code: 200, message: 'success', data: false }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/example'),
        )).resolves.toBe(false);
    });

    it('forwards user, service, and trace credentials', async () => {
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            json: async () => ({ code: 200, message: 'success', data: { id: 'req-1' } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        const result = await userContext.run({
            token: 'user-token',
            clientId: 'agent-orchestrator',
            requestId: 'request-1',
        }, () => client.request('GET', '/api/agent/requirements/req-1/context'));

        expect(result).toEqual({ id: 'req-1' });
        expect(fetchMock).toHaveBeenCalledWith(
            'http://backend.test/api/agent/requirements/req-1/context',
            expect.objectContaining({
                headers: expect.objectContaining({
                    Authorization: 'Bearer user-token',
                    'X-MCP-Service-Token': 'service-token',
                    'X-MCP-Client-ID': 'agent-orchestrator',
                    'X-Request-ID': 'request-1',
                }),
            }),
        );
    });

    it('omits the private service credential for platform-authenticated Context routes', async () => {
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            headers: new Headers(),
            json: async () => ({ code: 200, message: 'success', data: { items: [] } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await userContext.run({
            token: 'platform-user-token',
            clientId: 'agent-orchestrator',
            requestId: 'context-request-1',
            runId: 'context-run-1',
        }, () => client.request(
            'POST',
            '/api/agent/context/v1/browse',
            { scope: { object_type: 'workspace', object_id: 'current' } },
            { serviceCredential: 'omit' },
        ));

        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers).toMatchObject({
            Authorization: 'Bearer platform-user-token',
            'X-MCP-Client-ID': 'agent-orchestrator',
            'X-Request-ID': 'context-request-1',
            'X-Agent-Run-ID': 'context-run-1',
        });
        expect(headers).not.toHaveProperty('X-MCP-Service-Token');
        expect(headers).not.toHaveProperty('X-User-Id');
    });

    it('sends Go a child traceparent from the inbound X-Traceparent', async () => {
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            headers: new Headers(),
            json: async () => ({ data: { user_id: 'u1' } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await userContext.run({
            token: 'user-token',
            requestId: 'mcp-request-1',
            trace: {
                traceId: '0123456789abcdef0123456789abcdef',
                spanId: 'bbbbbbbbbbbbbbbb',
                flags: '01',
            },
        }, () => client.request('GET', '/api/agent/session'));

        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers.traceparent).toBe('00-0123456789abcdef0123456789abcdef-bbbbbbbbbbbbbbbb-01');
        expect(headers['X-Gate-Trace-Id']).toBe('0123456789abcdef0123456789abcdef');
        expect(headers['X-Request-ID']).toBe('mcp-request-1');
    });

    it('propagates the Limen turn trace to Backend while keeping the request id', async () => {
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            headers: new Headers(),
            json: async () => ({ data: { start_date: '2026-10-01', end_date: '2026-10-07', items: [] } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await userContext.run({
            token: 'platform-user-token',
            requestId: 'mcp-request-1',
            turnId: '0123456789abcdef0123456789abcdef',
            larkMessageId: 'om_message-1',
        }, () => client.request('GET', '/api/agent/abee-daily-summaries?start_date=2026-10-01&end_date=2026-10-07'));

        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers).toMatchObject({
            'X-Request-ID': 'mcp-request-1',
            'X-Gate-Trace-Id': '0123456789abcdef0123456789abcdef',
            'X-Codrive-Lark-Message-Id': 'om_message-1',
        });
        expect(headers.traceparent).toMatch(/^00-0123456789abcdef0123456789abcdef-[0-9a-f]{16}-01$/);
    });

    it('does not send an invalid turn id as a trace header', async () => {
        const fetchMock = vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            headers: new Headers(),
            json: async () => ({ data: { items: [] } }),
        });
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await userContext.run({ token: 'user-token', requestId: 'request-1', turnId: 'not-a-trace' }, () =>
            client.request('GET', '/api/agent/abee-daily-summaries?start_date=2026-10-01&end_date=2026-10-07'));

        const headers = (fetchMock.mock.calls[0]?.[1] as { headers: Record<string, string> }).headers;
        expect(headers).not.toHaveProperty('X-Gate-Trace-Id');
        expect(headers).not.toHaveProperty('traceparent');
    });

    it('never substitutes the service credential for a missing platform user', async () => {
        const fetchMock = vi.fn();
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);

        await expect(client.request('GET', '/api/agent/requirements/req-1/context'))
            .rejects.toMatchObject({
                code: 'AUTH_REQUIRED',
                message: 'authentication is required',
            });
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('propagates the MCP tool cancellation signal to backend fetch', async () => {
        const fetchMock = vi.fn((_url: string, init: { signal: AbortSignal }) => (
            new Promise((_resolve, reject) => {
                init.signal.addEventListener('abort', () => reject(
                    Object.assign(new Error('cancelled'), { name: 'AbortError' }),
                ), { once: true });
            })
        ));
        vi.stubGlobal('fetch', fetchMock);
        const controller = new AbortController();
        const client = new AgentApiClient(config);

        const request = toolCallContext.run({ rpcRequestId: 'rpc-1', signal: controller.signal }, () => (
            userContext.run({ token: 'u', requestId: 'r' }, () => (
                client.request('GET', '/api/agent/requirements/req-1/context')
            ))
        ));
        await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledOnce());
        controller.abort();

        const signal = (fetchMock.mock.calls[0]?.[1] as { signal: AbortSignal }).signal;
        expect(signal.aborted).toBe(true);
        await expect(request).rejects.toMatchObject({ code: 'REQUEST_CANCELLED', status: 499 });
    });

    it('classifies an AbortError from an expired timeout signal as MCP_TIMEOUT', async () => {
        const timeout = new AbortController();
        timeout.abort();
        vi.spyOn(AbortSignal, 'timeout').mockReturnValue(timeout.signal);
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(
            Object.assign(new Error('aborted'), { name: 'AbortError' }),
        ));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context'),
        )).rejects.toMatchObject({ code: 'MCP_TIMEOUT', status: 504 });
    });

    it('maps backend conflict and preserves action id', async () => {
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 409,
            headers: new Headers({ 'X-Agent-Action-ID': actionId }),
            json: async () => ({
                code: 'OBJECT_VERSION_CONFLICT',
                message: 'version changed',
                data: null,
            }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('PATCH', '/api/agent/requirements/req-1', {}, {
                actionId,
            }),
        )).rejects.toMatchObject({
            code: 'OBJECT_VERSION_CONFLICT',
            actionId,
        });
    });

    it('preserves backend business error code, message, and details', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 422,
            json: async () => ({
                code: 'BUSINESS_RULE_BLOCKED',
                message: 'requirement is locked',
                data: { lock_owner: 'u1' },
            }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('PATCH', '/api/agent/requirements/req-1', {}),
        )).rejects.toMatchObject({
            code: 'BUSINESS_RULE_BLOCKED',
            message: 'requirement is locked',
            details: { lock_owner: 'u1' },
        });
    });

    it('turns a backend validation message into actionable structured details', async () => {
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 400,
            headers: new Headers({ 'X-Agent-Action-ID': actionId }),
            json: async () => ({
                code: 'VALIDATION_FAILED',
                message: 'agent request validation failed: business is not available in project space',
                data: null,
            }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('POST', '/api/agent/work-items', {}, {
                actionId,
            }),
        )).rejects.toMatchObject({
            code: 'VALIDATION_FAILED',
            actionId,
            message: 'agent request validation failed: business is not available in project space',
            details: [{
                code: 'backend_validation',
                message: 'business is not available in project space',
                path: ['business_id'],
            }],
        });
    });

    it('preserves an indexed member path from backend validation', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 400,
            json: async () => ({
                code: 'VALIDATION_FAILED',
                message: 'agent request validation failed: members[2].users[0] cannot be empty',
                data: null,
            }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('POST', '/api/agent/work-items', {}),
        )).rejects.toMatchObject({
            code: 'VALIDATION_FAILED',
            details: [{
                code: 'backend_validation',
                message: 'members[2].users[0] cannot be empty',
                path: ['members', 2, 'users', 0],
            }],
        });
    });

    it('preserves the complete backend validation details object', async () => {
        const issues = [{ code: 'custom', message: 'assignee is not active', path: ['assignee_user_id'] }];
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 400,
            json: async () => ({
                code: 'VALIDATION_FAILED',
                message: 'agent request validation failed',
                data: { issues, backend_trace: 'validation-42' },
            }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('POST', '/api/agent/work-items', {}),
        )).rejects.toMatchObject({
            code: 'VALIDATION_FAILED',
            details: { issues, backend_trace: 'validation-42' },
        });
    });

    it('maps a code-less 503 response to BACKEND_UNAVAILABLE', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 503,
            json: async () => ({ message: 'database is restarting', data: { retry_after: 2 } }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context'),
        )).rejects.toMatchObject({
            code: 'BACKEND_UNAVAILABLE',
            message: 'database is restarting',
            details: { retry_after: 2 },
        });
    });

    it('preserves backend validation diagnostics without redaction', async () => {
        const secretMarker = 'password=secret SQLSTATE 23505 requirement_templates';
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 400,
            json: async () => ({
                code: 'VALIDATION_FAILED',
                message: `agent request validation failed: ${secretMarker}`,
                data: null,
            }),
        }));
        const client = new AgentApiClient(config);

        try {
            await userContext.run(
                { token: 'u', clientId: 'c', requestId: 'r' },
                () => client.request('POST', '/api/agent/work-items', {}),
            );
            expect.fail('expected request to fail');
        } catch (error) {
            expect(error).toMatchObject({
                code: 'VALIDATION_FAILED',
                message: `agent request validation failed: ${secretMarker}`,
                details: [{ code: 'backend_validation', message: secretMarker }],
            });
            expect(JSON.stringify(error)).toContain(secretMarker);
        }
    });

    it('keeps the action reference when backend confirms a failed write audit', async () => {
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 403,
            headers: new Headers({ 'X-Agent-Action-ID': actionId }),
            json: async () => ({
                code: 'PERMISSION_DENIED',
                message: 'current user cannot modify this requirement',
                data: null,
            }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('PATCH', '/api/agent/requirements/req-1', {}, { actionId }),
        )).rejects.toMatchObject({
            code: 'PERMISSION_DENIED',
            actionId,
        });
    });

    it('does not invent an action reference for middleware permission rejection', async () => {
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 403,
            headers: new Headers(),
            json: async () => ({ code: 'PERMISSION_DENIED', message: 'forbidden', data: null }),
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('PATCH', '/api/agent/requirements/req-1', {}, { actionId }),
        )).rejects.toMatchObject({
            code: 'PERMISSION_DENIED',
            actionId: undefined,
        });
    });

    it('maps fetch failures to BACKEND_UNAVAILABLE', async () => {
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('fetch failed')));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context'),
        )).rejects.toMatchObject({
            code: 'BACKEND_UNAVAILABLE',
            message: 'Agent API request failed: fetch failed',
            details: { cause: 'fetch failed' },
        });
    });

    it('maps backend request timeouts to MCP_TIMEOUT', async () => {
        const timeout = new Error('request timed out');
        timeout.name = 'TimeoutError';
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(timeout));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context'),
        )).rejects.toMatchObject({
            code: 'MCP_TIMEOUT',
            status: 504,
            message: 'Agent API GET /api/agent/requirements/req-1/context timed out',
        });
    });

    it('maps caller cancellation separately from timeout and unavailability', async () => {
        const cancellation = new Error('cancelled');
        cancellation.name = 'AbortError';
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(cancellation));
        const client = new AgentApiClient(config);
        const controller = new AbortController();
        controller.abort();

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context', undefined, {
                signal: controller.signal,
            }),
        )).rejects.toMatchObject({
            code: 'REQUEST_CANCELLED',
            status: 499,
            message: 'Agent API GET /api/agent/requirements/req-1/context was cancelled',
        });
    });

    it('does not report delivery unknown for a write cancelled before dispatch', async () => {
        const fetchMock = vi.fn();
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);
        const controller = new AbortController();
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';
        controller.abort();

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('POST', '/api/agent/work-items', {}, {
                actionId,
                deliveryMayHaveOccurred: true,
                signal: controller.signal,
            }),
        )).rejects.toMatchObject({
            code: 'REQUEST_CANCELLED',
            status: 499,
            actionId: undefined,
        });
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('does not report delivery unknown when request serialization fails before fetch', async () => {
        const fetchMock = vi.fn();
        vi.stubGlobal('fetch', fetchMock);
        const client = new AgentApiClient(config);
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('POST', '/api/agent/work-items', { estimate: 1n }, {
                actionId,
                deliveryMayHaveOccurred: true,
            }),
        )).rejects.toMatchObject({
            code: 'INTERNAL_ERROR',
            message: expect.stringContaining('BigInt'),
            actionId: undefined,
        });
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it.each([
        ['invalid JSON', async () => { throw new SyntaxError('unexpected token'); }],
        ['null JSON', async () => null],
        ['array JSON', async () => []],
    ])('fails closed for a successful backend response with %s', async (_name, json) => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json,
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('GET', '/api/agent/requirements/req-1/context'),
        )).rejects.toMatchObject({
            code: 'INTERNAL_ERROR',
            message: expect.stringContaining('returned an invalid response:'),
            details: { cause: expect.any(String) },
        });
    });

    it('preserves the action id when a successful final-write response is not valid JSON', async () => {
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: true,
            status: 200,
            json: async () => { throw new SyntaxError('unexpected token'); },
        }));
        const client = new AgentApiClient(config);
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('PATCH', '/api/agent/requirements/req-1', {}, {
                actionId,
                deliveryMayHaveOccurred: true,
            }),
        )).rejects.toMatchObject({
            code: 'DELIVERY_STATUS_UNKNOWN',
            actionId,
        });
    });

    it('preserves a backend-confirmed action id when a failed final-write response is malformed', async () => {
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 400,
            headers: new Headers({ 'X-Agent-Action-ID': actionId }),
            json: async () => { throw new SyntaxError('unexpected token'); },
        }));
        const client = new AgentApiClient(config);

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request('PATCH', '/api/agent/requirements/req-1', {}, {
                actionId,
                deliveryMayHaveOccurred: true,
            }),
        )).rejects.toMatchObject({
            code: 'DELIVERY_STATUS_UNKNOWN',
            actionId,
        });
    });

    it('does not claim a queryable action result when the lookup itself cannot reach the backend', async () => {
        vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('fetch failed')));
        const client = new AgentApiClient(config);
        const actionId = 'act_1000_00000000-0000-4000-8000-000000000001';

        await expect(userContext.run(
            { token: 'u', clientId: 'c', requestId: 'r' },
            () => client.request(
                'GET',
                `/api/agent/actions/${actionId}/result`,
                undefined,
                { actionId },
            ),
        )).rejects.toMatchObject({
            code: 'BACKEND_UNAVAILABLE',
            actionId: undefined,
        });
    });

    it.each([
        'AUDIT_WRITE_FAILED',
        'PLATFORM_5XX',
        'INTERNAL_ERROR',
        'SQL_DRIVER_ERROR',
    ])('preserves %s backend failures at the MCP boundary', async (backendCode) => {
        const secretMarker = 'password=secret SQLSTATE 23505 audit_logs';
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
            ok: false,
            status: 500,
            json: async () => ({
                code: backendCode,
                message: secretMarker,
                data: { dsn: secretMarker },
            }),
        }));
        const client = new AgentApiClient(config);

        try {
            await userContext.run(
                { token: 'u', clientId: 'c', requestId: 'r' },
                () => client.request('POST', '/api/agent/work-items', {}),
            );
            expect.fail('expected request to fail');
        } catch (error) {
            expect(error).toMatchObject({
                code: backendCode,
                message: secretMarker,
                details: { dsn: secretMarker },
            });
            expect(JSON.stringify(error)).toContain(secretMarker);
        }
    });
});
