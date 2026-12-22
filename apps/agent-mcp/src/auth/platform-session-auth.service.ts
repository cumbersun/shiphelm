import { Injectable } from '@nestjs/common';
import type { FastifyRequest } from 'fastify';
import { randomUUID } from 'node:crypto';
import { sanitizeClientId, sanitizeTraceId } from '../observability/safe-log';
import { continueTraceId, continueTraceparent } from '../observability/traceparent';
import type { RequestContext } from './user-context';

export type PlatformSessionCredentialSource = 'authorization_bearer' | 'aicp_token_cookie';

/** 提取 MCP 请求携带的 bearer/cookie 凭证；最终认证模式由 backend 会话探针决定。 */
@Injectable()
export class PlatformSessionAuth {
    createContext(req: FastifyRequest['raw']): RequestContext {
        const credential = this.extractCredential(req);
        // P1a：当前空间由管道注入，模型不再需要抄写 space_id。
        // limen「调用上下文·参数模板」把 ${x-limen-codrive-space-id} 渲染成这个头。
        // 用 sanitizeTraceId 而非 sanitizeClientId：它是标识符不是自由文本。
        const spaceId = sanitizeTraceId(header(req, 'x-codrive-space-id'));
        // REQ-5209 / 2.4：本轮锚点，同样由 limen「调用上下文·参数模板」注入
        //（X-Codrive-Turn-Id: ${x-limen-codrive-turn-id}）。与 spaceId 同款，
        // 用 sanitizeTraceId——它是标识符不是自由文本。
        const turnId = sanitizeTraceId(header(req, 'x-codrive-turn-id'));
        const larkMessageId = sanitizeTraceId(header(req, 'x-codrive-lark-message-id'));
        const clientId = sanitizeClientId(header(req, 'x-mcp-client-id'));
        const runId = sanitizeTraceId(header(req, 'x-agent-run-id'));
        const requestId = sanitizeTraceId(header(req, 'x-request-id')) ?? randomUUID();
        // X-Traceparent 是 Limen 模板头，里面的父 Span 是 Limen 这一跳。
        // 没有它时读标准 traceparent。都没有、但 turn id 已是 32 位 hex，仍接上这条 trace，
        // 否则 Go 只看到 X-Gate-Trace-Id，Span 会另开一条。
        const trace = continueTraceparent(header(req, 'x-traceparent'))
            ?? continueTraceparent(header(req, 'traceparent'))
            ?? continueTraceId(turnId);
        const token = credential?.token ?? '';

        return {
            // 保留 token 兼容现有内部调用；新代码通过 backendCredential 访问凭证。
            token,
            scopes: [],
            ...(credential ? {
                backendCredential: {
                    token: credential.token,
                    source: credential.source,
                },
            } : {}),
            ...(spaceId ? { spaceId } : {}),
            ...(turnId ? { turnId } : {}),
            ...(larkMessageId ? { larkMessageId } : {}),
            ...(clientId ? { clientId } : {}),
            ...(runId ? { runId } : {}),
            ...(trace ? { trace } : {}),
            requestId,
        };
    }

    private extractCredential(req: FastifyRequest['raw']): {
        token: string;
        source: PlatformSessionCredentialSource;
    } | undefined {
        const auth = header(req, 'authorization');
        if (auth?.toLowerCase().startsWith('bearer ')) {
            const token = auth.slice(7).trim();
            if (token) return { token, source: 'authorization_bearer' };
        }
        const cookie = header(req, 'cookie');
        const match = cookie?.match(/(?:^|;\s*)aicp_token=([^;]+)/);
        if (!match) return undefined;
        try {
            return { token: decodeURIComponent(match[1]), source: 'aicp_token_cookie' };
        } catch {
            return { token: match[1], source: 'aicp_token_cookie' };
        }
    }
}

function header(req: FastifyRequest['raw'], name: string): string | undefined {
    const value = req.headers[name];
    if (Array.isArray(value)) return value[0];
    return typeof value === 'string' ? value.trim() || undefined : undefined;
}
