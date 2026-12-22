import 'reflect-metadata';
import { Test } from '@nestjs/testing';
import { FastifyAdapter, type NestFastifyApplication } from '@nestjs/platform-fastify';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { BugReadCredentialsController } from './bug-read-credentials.controller';
import { AppConfigService } from '../config/config.service';

let app: NestFastifyApplication;
afterEach(async () => { await app?.close(); vi.unstubAllGlobals(); });
async function start() {
    const module = await Test.createTestingModule({ controllers: [BugReadCredentialsController], providers: [{ provide: AppConfigService, useValue: { backendApiUrl: 'http://backend.test', backendTimeoutMs: 1000, backendMaxResponseBytes: 1024 * 1024 } }] }).compile();
    app = module.createNestApplication<NestFastifyApplication>(new FastifyAdapter());
    app.setGlobalPrefix('agent-mcp'); await app.init(); await app.getHttpAdapter().getInstance().ready();
}

describe('BUG credential management forwarding', () => {
    it('forwards only explicit management requests with the supplied key and no personal session', async () => {
        const fetcher = vi.fn().mockResolvedValue(new Response(JSON.stringify({ data: { secret: 'amcp-new-secret' } }), { status: 201 }));
        vi.stubGlobal('fetch', fetcher); await start();
        const response = await app.inject({ method: 'POST', url: '/agent-mcp/bug-read-credentials', headers: { 'x-bug-read-token': 'supplied-key', authorization: 'Bearer must-not-forward' }, payload: { user_id: 'recipient', name: 'QA', expires_in_days: 30 } });
        expect(response.statusCode).toBe(201); expect(response.headers['cache-control']).toBe('no-store');
        expect(response.json()).toEqual({ data: { secret: 'amcp-new-secret' } });
        expect(fetcher).toHaveBeenCalledOnce();
        expect(fetcher.mock.calls[0][0]).toBe('http://backend.test/api/agent/bug-read-credentials');
        expect(fetcher.mock.calls[0][1]).toMatchObject({ method: 'POST', redirect: 'error', headers: { 'X-Bug-Read-Token': 'supplied-key' } });
        expect(fetcher.mock.calls[0][1].headers).not.toHaveProperty('Authorization');
    });
    it('rejects absent keys and unregistered paths without a backend call', async () => {
        const fetcher = vi.fn(); vi.stubGlobal('fetch', fetcher); await start();
        expect((await app.inject({ method: 'GET', url: '/agent-mcp/bug-read-credentials' })).statusCode).toBe(401);
        expect((await app.inject({ method: 'PATCH', url: '/agent-mcp/bug-read-credentials/id', headers: { 'x-bug-read-token': 'key' } })).statusCode).toBe(404);
        expect(fetcher).not.toHaveBeenCalled();
    });
    it('preserves backend rejection and never retries unknown create outcomes', async () => {
        const fetcher = vi.fn().mockResolvedValueOnce(new Response(JSON.stringify({ code: 'BUG_READ_MANAGEMENT_UNAUTHORIZED' }), { status: 401 })).mockRejectedValueOnce(new Error('secret transport detail'));
        vi.stubGlobal('fetch', fetcher); await start();
        const options = { method: 'POST' as const, url: '/agent-mcp/bug-read-credentials', headers: { 'x-bug-read-token': 'wrong' }, payload: {} };
        expect((await app.inject(options)).statusCode).toBe(401);
        const failure = await app.inject(options); expect(failure.statusCode).toBe(503); expect(failure.body).not.toContain('secret transport detail');
        expect(fetcher).toHaveBeenCalledTimes(2);
    });
});
