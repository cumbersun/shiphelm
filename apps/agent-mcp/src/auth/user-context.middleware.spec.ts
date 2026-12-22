import { describe, expect, it } from 'vitest';
import { getUserContext } from './user-context';
import { UserContextMiddleware } from './user-context.middleware';
import { ApiCredentialAuth } from './api-credential-auth.service';
import { PlatformSessionAuth } from './platform-session-auth.service';
import { RequestAuthRouter } from './request-auth-router.service';

describe('UserContextMiddleware', () => {
    it('captures bearer token and tracing metadata', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = {
            headers: {
                authorization: 'Bearer user-token',
                'x-mcp-client-id': 'agent-orchestrator',
                'x-agent-run-id': 'run-1',
                'x-request-id': 'request-1',
            },
        } as never;

        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            expect(getUserContext()).toEqual({
                token: 'user-token',
                scopes: [],
                backendCredential: {
                    type: 'platform_session',
                    token: 'user-token',
                    source: 'authorization_bearer',
                },
                clientId: 'agent-orchestrator',
                runId: 'run-1',
                requestId: 'request-1',
            });
            resolve();
        }));
    });

    it('continues X-Traceparent on the same trace with a new span id', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = {
            headers: {
                authorization: 'Bearer user-token',
                'x-traceparent': '00-0123456789abcdef0123456789abcdef-aaaaaaaaaaaaaaaa-01',
            },
        } as never;

        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            const trace = getUserContext()?.trace;
            expect(trace?.traceId).toBe('0123456789abcdef0123456789abcdef');
            expect(trace?.spanId).toMatch(/^[0-9a-f]{16}$/);
            expect(trace?.spanId).not.toBe('aaaaaaaaaaaaaaaa');
            expect(trace?.flags).toBe('01');
            resolve();
        }));
    });

    it('continues a standard traceparent when X-Traceparent is absent', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = {
            headers: {
                authorization: 'Bearer user-token',
                traceparent: '00-0123456789abcdef0123456789abcdef-aaaaaaaaaaaaaaaa-01',
            },
        } as never;

        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            const trace = getUserContext()?.trace;
            expect(trace?.traceId).toBe('0123456789abcdef0123456789abcdef');
            expect(trace?.spanId).toMatch(/^[0-9a-f]{16}$/);
            expect(trace?.spanId).not.toBe('aaaaaaaaaaaaaaaa');
            resolve();
        }));
    });

    it('ignores an X-Traceparent that is not a W3C traceparent', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = {
            headers: {
                authorization: 'Bearer user-token',
                'x-traceparent': '00-not-a-trace',
            },
        } as never;

        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            expect(getUserContext()?.trace).toBeUndefined();
            resolve();
        }));
    });

    it('keeps the current Lark message scope only when its ID is safe', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = { headers: { authorization: 'Bearer user-token', 'x-codrive-lark-message-id': 'om_message-1' } } as never;
        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            expect(getUserContext()?.larkMessageId).toBe('om_message-1');
            resolve();
        }));
    });

    it('accepts decimal Lark message IDs without truncation', async () => {
        const messageId = '7694376770144849432';
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = { headers: { authorization: 'Bearer user-token', 'x-codrive-lark-message-id': messageId } } as never;
        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            expect(getUserContext()?.larkMessageId).toBe(messageId);
            resolve();
        }));
    });

    it('marks api credentials as a dedicated auth mode candidate before backend session probing', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = {
            headers: {
                authorization: 'Bearer amcp-readonly',
                'x-request-id': 'request-amcp',
            },
        } as never;

        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            expect(getUserContext()).toEqual({
                token: 'amcp-readonly',
                scopes: [],
                backendCredential: {
                    type: 'api_credential',
                    token: 'amcp-readonly',
                    source: 'authorization_bearer',
                },
                requestId: 'request-amcp',
            });
            resolve();
        }));
    });

    it('uses aicp_token and generates request id when headers are absent', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = { headers: { cookie: 'aicp_token=cookie-token' } } as never;

        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            expect(getUserContext()).toMatchObject({
                token: 'cookie-token',
                scopes: [],
                backendCredential: {
                    type: 'platform_session',
                    token: 'cookie-token',
                    source: 'aicp_token_cookie',
                },
                requestId: expect.any(String),
            });
            expect(getUserContext()).not.toHaveProperty('clientId');
            resolve();
        }));
    });

    it('drops unsafe trace metadata and replaces an invalid request id', async () => {
        const middleware = new UserContextMiddleware(new RequestAuthRouter(new PlatformSessionAuth(), new ApiCredentialAuth()));
        const req = {
            headers: {
                authorization: 'Bearer user-token',
                'x-mcp-client-id': 'client=Bearer-secret',
                'x-agent-run-id': 'run?secret',
                'x-request-id': 'request with spaces',
            },
        } as never;

        await new Promise<void>((resolve) => middleware.use(req, {} as never, () => {
            const context = getUserContext();
            expect(context?.requestId).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
            expect(context).not.toHaveProperty('clientId');
            expect(context).not.toHaveProperty('runId');
            resolve();
        }));
    });
});
