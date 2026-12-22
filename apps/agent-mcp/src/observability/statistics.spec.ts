import { describe, it, expect } from 'vitest';
import { callResult } from './statistics';
describe('external MCP results', () => {
    it('counts a confirmation separately from failure', () => {
        expect(
            callResult({
                result: { structuredContent: { status: 'failed', error: { code: 'CONFIRM_REQUIRED' } } },
            }).outcome,
        ).toBe('pending');
        expect(callResult({ error: { code: -32602 } }).outcome).toBe('failed');
    });
    it('separates rejected arguments from tool failures', () => {
        // The SDK validates before the handler and reports the rejection as plain text.
        const failed = (text: string) => callResult({ result: { isError: true, content: [{ text }] } }).error_code;
        expect(failed('MCP error -32602: Input validation error: Invalid arguments for tool codrive.bug.get: []')).toBe('INVALID_ARGUMENTS');
        expect(failed('MCP error -32602: Input validation error: ' + 'x'.repeat(20000))).toBe('INVALID_ARGUMENTS');
        expect(failed('connection lost')).toBe('TOOL_ERROR');
    });
});

import { Statistics, observeResponse, statsCallID } from './statistics';
import { userContext } from '../auth/user-context';
import { EventEmitter } from 'node:events';
import { vi } from 'vitest';
import type { ExecutionContext } from '@nestjs/common';
import type { AppConfigService } from '../config/config.service';

it('keeps batch calls distinct and delivers asynchronously even when the receiver fails', async () => {
    vi.stubEnv('MCP_STATS_INGEST_URL', '');
    const sent = vi.fn().mockRejectedValueOnce(new Error('offline'));
    vi.stubGlobal('fetch', sent);
    try {
        const stats = new Statistics({ backendApiUrl: 'http://backend.test:3460', backendMcpServiceToken: 'unit' } as AppConfigService);
        const raw = Object.assign(new EventEmitter(), { statusCode: 200, writableFinished: true });
        const ctx = { token: '', requestId: 'test' };
        const body = [1, 1, 2].map((id) => ({ id, method: 'tools/call', params: { name: 'codrive.user.me' } }));
        const request = {
            switchToHttp: () => ({
                getRequest: () => ({ url: '/agent-mcp/external/mcp', body }),
                getResponse: () => ({ raw }),
            }),
        } as ExecutionContext;
        userContext.run(ctx, () => {
            expect(stats.canActivate(request)).toBe(true);
            expect(statsCallID(1)).toBeUndefined();
            expect(statsCallID(2)).toBeTruthy();
            observeResponse(ctx, { id: 2, result: {} });
            raw.emit('finish');
            raw.emit('close');
        });
        expect(sent).not.toHaveBeenCalled();
        await stats.onModuleDestroy();
        expect(sent).toHaveBeenCalled();
        for (const [url, init] of sent.mock.calls) {
            expect(String(url)).toBe('http://backend.test:3460/api/agent/mcp-statistics');
            expect(init.headers['X-MCP-Service-Token']).toBe('unit');
            expect(init.redirect).toBe('error');
        }
        const batches = sent.mock.calls.map(([, init]) => JSON.parse(init.body));
        const calls = batches.find((b) => b.calls?.length)?.calls;
        const catalog = batches.find((b) => b.catalog)?.catalog;
        expect(catalog).toContainEqual(expect.objectContaining({ key: 'codrive.user.me', title: '用户 · 读取当前用户' }));
        expect(catalog.every((tool: { title?: string }) => /[\u3400-\u9fff]/.test(tool.title ?? ''))).toBe(true);
        expect(calls).toHaveLength(3);
        expect(new Set(calls.map((c: { call_id: string }) => c.call_id)).size).toBe(3);
    } finally {
        vi.unstubAllEnvs();
        vi.unstubAllGlobals();
    }
});
