import 'reflect-metadata';
import { Test } from '@nestjs/testing';
import { FastifyAdapter, type NestFastifyApplication } from '@nestjs/platform-fastify';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

// Exercise the real auth guard, transport, catalog, schemas and backend client.
// Only the cross-service HTTP dependency is replaced; no listening socket needed.
describe('BUG read HTTP contract', () => {
    let app: NestFastifyApplication;
    let revoked = false;
    const requests: { url: string; init: RequestInit }[] = [];
    beforeAll(async () => {
        vi.stubEnv('NODE_ENV', 'test');
        vi.stubEnv('BACKEND_API_URL', 'http://backend.test');
        vi.stubEnv('BACKEND_MCP_SERVICE_TOKEN', 'service-token');
        vi.stubEnv('MCP_ALLOWED_ORIGINS', '*');
        vi.stubGlobal('fetch', vi.fn(async (url: string, init: RequestInit) => {
            requests.push({ url, init });
            if (url.endsWith('/api/agent/session')) {
                return new Response(JSON.stringify(revoked
                    ? { code: 'AUTH_REQUIRED', message: 'revoked' }
                    : { code: 200, data: { user_id: 'recipient', auth_mode: 'api_credential', credential_id: 'credential-1', scopes: ['codrive:bug:read'] } }), { status: revoked ? 401 : 200 });
            }
            if (url.endsWith('/api/agent/bugs:search')) {
                return new Response(JSON.stringify({ code: 200, data: { items: [], total: 125, open_count: 100, page: 2, page_size: 50, has_more: true } }));
            }
            throw new Error('unexpected backend target');
        }));
        const { AppModule } = await import('../app.module');
        const module = await Test.createTestingModule({ imports: [AppModule] }).compile();
        app = module.createNestApplication<NestFastifyApplication>(new FastifyAdapter(), { logger: false });
        app.setGlobalPrefix('agent-mcp');
        await app.init(); await app.getHttpAdapter().getInstance().ready();
    });
    afterAll(async () => { await app?.close(); vi.unstubAllGlobals(); vi.unstubAllEnvs(); });

    async function rpc(path: string, method: string, params?: unknown) {
        const response = await app.inject({ method: 'POST', url: `/agent-mcp/${path}`, headers: { authorization: 'Bearer amcp-bug-read', accept: 'application/json, text/event-stream', 'content-type': 'application/json' }, payload: { jsonrpc: '2.0', id: 1, method, ...(params ? { params } : {}) } });
        const data = response.body.startsWith('event:') || response.body.startsWith('data:')
            ? response.body.split('\n').find((line) => line.startsWith('data:'))!.slice(5).trim() : response.body;
        return { status: response.statusCode, body: JSON.parse(data) };
    }
    it.each(['mcp', 'cursor/mcp', 'context/mcp'])('initializes and limits tools at %s', async (path) => {
        const initialized = await rpc(path, 'initialize', { protocolVersion: '2025-03-26', capabilities: {}, clientInfo: { name: 'req8592', version: '1' } });
        expect(initialized.status).toBe(200);
        expect(initialized.body.result.instructions).not.toContain('user.me');
        const listed = await rpc(path, 'tools/list');
        expect(listed.body.result.tools.map((tool: { name: string }) => tool.name)).toEqual(path === 'context/mcp' ? [] : path === 'cursor/mcp' ? ['codrive_bug_search', 'codrive_bug_get'] : ['codrive.bug.search', 'codrive.bug.get']);
        const before = requests.filter((request) => !request.url.endsWith('/session')).length;
        const denied = await rpc(path, 'tools/call', { name: path === 'cursor/mcp' ? 'codrive_bug_save' : 'codrive.bug.save', arguments: {} });
        expect(denied.body.result?.isError || denied.body.error).toBeTruthy();
        expect(requests.filter((request) => !request.url.endsWith('/session'))).toHaveLength(before);
    });
    it('preserves pagination through the real tool and forwards credential/channel headers', async () => {
        const response = await rpc('mcp', 'tools/call', { name: 'codrive.bug.search', arguments: { page: 2, page_size: 50 } });
        expect(response.body.result.structuredContent.result).toMatchObject({ total: 125, page: 2, page_size: 50, has_more: true });
        const query = requests.at(-1)!;
        expect(query.url).toBe('http://backend.test/api/agent/bugs:search');
        expect(JSON.parse(query.init.body as string)).toEqual({ page: 2, page_size: 50 });
        expect(new Headers(query.init.headers).get('authorization')).toBe('Bearer amcp-bug-read');
        expect(new Headers(query.init.headers).get('x-mcp-service-token')).toBe('service-token');
    });
    it('rechecks API credentials on the next request after revocation', async () => {
        revoked = true;
        const response = await rpc('mcp', 'tools/list');
        expect(response.status).toBe(401);
    });
});
