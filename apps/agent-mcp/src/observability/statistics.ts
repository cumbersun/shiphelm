// External MCP call accounting. Only whitelisted metadata crosses the collector boundary.
import { CanActivate, ExecutionContext, Injectable, Logger, OnModuleDestroy, OnModuleInit } from '@nestjs/common';
import { createHash, randomUUID } from 'node:crypto';
import type { FastifyRequest, FastifyReply } from 'fastify';
import { getUserContext, type RequestContext } from '../auth/user-context';
import { AppConfigService } from '../config/config.service';
import { AGENT_MCP_TOOL_NAMES, isAgentMcpWriteTool } from '../tools/tool-catalog';
import { agentMcpToolTitle } from '../tools/tool-metadata';
import { CURSOR_MCP_HTTP_PATH, MCP_HTTP_PATH } from '../mcp/mcp-routes';

type Result = { outcome: 'success' | 'failed' | 'pending' | 'unknown'; error_code: string };
type Msg = {
    id?: string | number;
    method?: string;
    params?: { name?: string };
    error?: { code?: unknown };
    result?: { isError?: boolean; structuredContent?: Record<string, unknown>; content?: { text?: string }[] };
};
const catalog = AGENT_MCP_TOOL_NAMES.map((key) => ({
    key,
    title: agentMcpToolTitle(key),
    domain: key.split('.')[1],
    kind: isAgentMcpWriteTool(key) ? 'write' : 'read',
}));
const version = createHash('sha256').update(JSON.stringify(catalog)).digest('hex').slice(0, 16);
const names = new Map(
    catalog.flatMap(
        ({ key }) =>
            [
                [key, key],
                [key.replaceAll('.', '_'), key],
            ] as [string, string][],
    ),
);
const clients = new Set(['codex', 'cursor', 'vscode', 'gemini-cli', 'claude-code', 'other']);
const errorLabel = (value: unknown) =>
    typeof value === 'string' && /^[A-Z0-9_-]{1,80}$/.test(value) ? value : 'TOOL_ERROR';

export function callResult(message: Msg): Result {
    if (message.error)
        return {
            outcome: 'failed',
            error_code: message.error.code === -32602 ? 'INVALID_ARGUMENTS' : 'PROTOCOL_ERROR',
        };
    const result = message.result;
    if (!result) return { outcome: 'unknown', error_code: '' };
    let envelope = result.structuredContent;
    // Some older tools expose only a text envelope. Bound decoding on the response path.
    const text = result.content?.[0]?.text;
    if (!envelope && text && text.length < 16384) {
        try {
            envelope = JSON.parse(text);
        } catch {
            /* plain text */
        }
    }
    const code = (envelope?.error as { code?: string } | undefined)?.code;
    if (envelope?.resultType === 'input_required' || code === 'CONFIRM_REQUIRED')
        return { outcome: 'pending', error_code: '' };
    if (result.isError || envelope?.status === 'failed')
        return {
            outcome: 'failed',
            // The SDK rejects invalid arguments and unknown tools before the handler, as plain text.
            error_code: !code && text?.startsWith('MCP error -32602:') ? 'INVALID_ARGUMENTS' : errorLabel(code),
        };
    return { outcome: 'success', error_code: '' };
}

type Event = Result & {
    call_id: string;
    started_at: string;
    ended_at: string;
    duration_ms: number | null;
    tool_key: string;
    client_kind: string;
    producer_instance: string;
    user_id?: string;
    credential_id?: string;
};
type Pending = { id: string; tool: string; result?: Result };
type Active = { calls: Map<string | number, Pending>; external: boolean };
const active = new WeakMap<RequestContext, Active>();
export function statsCallID(id: string | number) {
    const ctx = getUserContext();
    const a = ctx && active.get(ctx);
    return a && (a.external || ctx?.personalCredential === true) ? a.calls.get(id)?.id : undefined;
}
export function observeResponse(ctx: RequestContext | undefined, msg: Msg) {
    const call = ctx && msg.id !== undefined && active.get(ctx)?.calls.get(msg.id);
    if (call) call.result = callResult(msg);
}

@Injectable()
export class Statistics implements CanActivate, OnModuleInit, OnModuleDestroy {
    private readonly logger = new Logger('McpStatistics');
    private readonly instance = randomUUID();
    private readonly bootHour = new Date().toISOString().slice(0, 13);
    private readonly queue: Event[] = [];
    private readonly counts = new Map<string, { expected: number; dropped: number }>();
    private timer?: NodeJS.Timeout;
    private busy = false;
    private next = 0;
    private failures = 0;
    private batchSize = 128;
    private catalogSent = false;
    private heartbeatTimer?: NodeJS.Timeout;
    private reporting = false;
    private readonly url: string;
    constructor(private readonly config: AppConfigService) {
        this.url = process.env.MCP_STATS_INGEST_URL?.trim() ||
            new URL('/api/agent/mcp-statistics', config.backendApiUrl).href;
    }
    onModuleInit() {
        this.timer = setInterval(() => void this.flush().catch(() => {}), 500);
        this.timer.unref();
        this.heartbeatTimer = setInterval(() => void this.reportCoverage().catch(() => {}), 15000);
        this.heartbeatTimer.unref();
        void this.reportCoverage().catch(() => {});
    }
    async onModuleDestroy() {
        clearInterval(this.timer);
        clearInterval(this.heartbeatTimer);
        const deadline = Date.now() + 3000;
        do {
            await this.flush().catch(() => {});
            if (!this.queue.length || this.failures || Date.now() >= deadline) break;
            if (this.busy) await new Promise((resolve) => setTimeout(resolve, 25));
        } while (Date.now() < deadline);
        await this.reportCoverage().catch(() => {});
    }
    canActivate(exec: ExecutionContext) {
        try {
            this.capture(exec);
        } catch {
            /* Telemetry is optional on the transport path. */
        }
        return true;
    }
    private capture(exec: ExecutionContext) {
        const req = exec.switchToHttp().getRequest<FastifyRequest>(),
            reply = exec.switchToHttp().getResponse<FastifyReply>();
        const ctx = getUserContext();
        if (!ctx) return true;
        const path = req.url.split('?')[0];
        const external = path.includes('/external/') || process.env.MCP_STATS_DEDICATED_EXTERNAL === 'true';
        if (!external && path !== CURSOR_MCP_HTTP_PATH && path !== MCP_HTTP_PATH) return true;
        const calls = new Map<string | number, Pending>();
        const entries: Pending[] = [];
        const seen = new Set<string | number>();
        for (const msg of (Array.isArray(req.body) ? req.body : [req.body]) as Msg[]) {
            if (msg?.method !== 'tools/call' || (typeof msg.id !== 'string' && typeof msg.id !== 'number'))
                continue;
            const call = { id: randomUUID(), tool: names.get(msg.params?.name ?? '') ?? 'unknown' };
            entries.push(call);
            if (seen.has(msg.id)) calls.delete(msg.id);
            else calls.set(msg.id, call);
            seen.add(msg.id);
        }
        if (!entries.length) return true;
        active.set(ctx, { calls, external });
        const start = new Date(),
            mono = performance.now(),
            hour = start.toISOString().slice(0, 13) + ':00:00.000Z';
        if (external) this.count(hour).expected += entries.length;
        let done = false;
        const finish = () => {
            if (done) return;
            done = true;
            if (!external && ctx.personalCredential !== true) return;
            if (!external) this.count(hour).expected += entries.length;
            const status = reply.raw.statusCode;
            for (const call of entries) {
                const ended = reply.raw.writableFinished;
                const result: Result = !ended
                    ? { outcome: 'unknown', error_code: 'DISCONNECTED' }
                    : status >= 400
                      ? { outcome: 'failed', error_code: 'HTTP_' + status }
                      : (call.result ?? { outcome: 'unknown', error_code: '' });
                if (this.queue.length >= 8192) {
                    this.count(hour).dropped++;
                    continue;
                }
                this.queue.push({
                    ...result,
                    call_id: call.id,
                    started_at: start.toISOString(),
                    ended_at: new Date().toISOString(),
                    duration_ms: ended ? Math.round(performance.now() - mono) : null,
                    tool_key: call.tool,
                    client_kind: clients.has(ctx.clientId ?? '') ? ctx.clientId! : 'unknown',
                    user_id: ctx.userId,
                    credential_id: ctx.credentialId,
                    producer_instance: this.instance,
                });
            }
        };
        reply.raw.once('finish', finish);
        reply.raw.once('close', finish);
        return true;
    }
    private count(hour: string) {
        let h = this.counts.get(hour);
        if (!h) {
            h = { expected: 0, dropped: 0 };
            this.counts.set(hour, h);
        }
        return h;
    }
    // A saturated delivery queue must not prevent the receiver from seeing drops and ingress totals.
    private async reportCoverage() {
        if (this.reporting) return;
        const now = Date.now();
        const current = new Date(now).toISOString().slice(0, 13) + ':00:00.000Z';
        this.count(current);
        for (const hour of this.counts.keys()) {
            if (Date.parse(hour) < now - 96 * 3600000) this.counts.delete(hour);
        }
        const coverage = Array.from(this.counts, ([hour, count]) => ({
            hour,
            ...count,
            instance: this.instance,
            final: hour.slice(0, 13) !== this.bootHour && Date.parse(hour) + 7200000 < now,
        })).slice(-96);
        this.reporting = true;
        try {
            const response = await fetch(this.url, {
                method: 'POST',
                redirect: 'error',
                signal: AbortSignal.timeout(2500),
                headers: {
                    'Content-Type': 'application/json',
                    'X-MCP-Service-Token': this.config.backendMcpServiceToken,
                },
                body: JSON.stringify({ coverage }),
            });
            if (response.ok) {
                for (const h of coverage) {
                    if (
                        Date.parse(h.hour) + 4 * 3600000 < now &&
                        !this.queue.some((c) => c.started_at.slice(0, 13) === h.hour.slice(0, 13))
                    )
                        this.counts.delete(h.hour);
                }
            }
        } finally {
            this.reporting = false;
        }
    }
    private async flush() {
        if (this.busy || Date.now() < this.next) return;
        if (!this.queue.length && this.catalogSent) return;
        this.busy = true;
        const calls = this.queue.slice(0, this.batchSize);
        try {
            const res = await fetch(this.url, {
                method: 'POST',
                redirect: 'error',
                signal: AbortSignal.timeout(2500),
                headers: {
                    'Content-Type': 'application/json',
                    'X-MCP-Service-Token': this.config.backendMcpServiceToken,
                },
                body: JSON.stringify({ calls, ...(!this.catalogSent ? { catalog, version } : {}) }),
            });
            if (!res.ok) {
                if (res.status === 422 && calls.length > 1) {
                    this.batchSize = Math.ceil(calls.length / 2);
                    return;
                }
                if (res.status === 422 && calls.length === 1) {
                    this.count(calls[0]!.started_at.slice(0, 13) + ':00:00.000Z').dropped++;
                    this.queue.shift();
                }
                throw Error('statistics delivery ' + res.status);
            }
            this.queue.splice(0, calls.length);
            this.catalogSent = true;
            this.failures = 0;
            this.batchSize = 128;
        } catch {
            this.failures++;
            this.next = Date.now() + Math.min(30000, 500 * 2 ** Math.min(this.failures, 6)) + Math.random() * 250;
            if (this.failures === 1) this.logger.warn('Statistics delivery delayed');
            if (this.failures >= 8 && calls.length) {
                for (const c of calls) this.count(c.started_at.slice(0, 13) + ':00:00.000Z').dropped++;
                this.queue.splice(0, calls.length);
                this.failures = 0;
            }
        } finally {
            this.busy = false;
        }
    }
}
