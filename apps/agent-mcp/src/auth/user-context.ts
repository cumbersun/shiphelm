import { AsyncLocalStorage } from 'node:async_hooks';

/** 每次 MCP 请求的用户身份和追踪上下文。 */
export interface RequestContext {
    /** @deprecated 兼容字段；新代码使用 backendCredential.token。 */
    token: string;
    /** backend 会在会话探针中把 bearer/cookie 解析为最终认证模式。 */
    authMode?: 'platform_session' | 'api_credential';
    /** 用户 ID 由 Go backend 验证登录态后解析；MCP 不信任调用方传入的用户 ID。 */
    userId?: string;
    /** 当前平台未提供租户 claim，保留字段但不伪造默认租户。 */
    tenantId?: string;
    credentialId?: string;
    personalCredential?: boolean;
    scopes?: string[];
    /**
     * 用例管理能力位（§4.0-5）：backend 会话探针返回的 case_capabilities.enabled。
     * false 或缺失时两种认证模式都不暴露 codrive.case_* 工具
     * （见 mcp-server.factory.ts 的 filterToolsForRequest）。
     */
    caseCapabilitiesEnabled?: boolean;
    backendCredential?: {
        type?: 'platform_session' | 'api_credential';
        token: string;
        source: 'authorization_bearer' | 'aicp_token_cookie';
    };
    /**
     * 当前页面所在空间，由**管道**从 limen「调用上下文」注入的 X-Codrive-Space-Id 读入（P1a）。
     *
     * 为什么要有它：space_id 一直都在会话上下文信封里（page_context.space.id），
     * 模型只是把它读出来再抄一遍——36 位 UUID 抄错一位肉眼看不出来。
     * 2026-08-30 真机实测就抄错过（6c6c376f… → 6c6f376f…），整轮 E2E 白跑。
     * 值本来就在管道里，就不该让模型经手。
     *
     * 与 clientId 一样属于调用方提供的上下文，**不参与用户身份判定**——
     * 后端仍会校验这个空间是否在用户授权范围内。
     */
    spaceId?: string;
    /**
     * 本轮对话的锚点，由**管道**从 limen「调用上下文」注入的 X-Codrive-Turn-Id 读入
     * （REQ-5209 / 2.4，与上面的 spaceId 是同一套机制）。
     *
     * 用途：让「这一轮 Abee 到底写了什么」有一个客观答案。它会随 mcp_context 落进
     * audit_logs.context，Lark worker 在回复收尾时按它回捞本轮的写操作，把对象链接拼进
     * 回复——而不是让模型自己拼 URL（模型会编，编出来的链接点开是 404）。
     *
     * 缺省是常态：通用 MCP 客户端（Codex / Cursor / Claude Code）不经过 limen，
     * 没有这个头；届时回捞降级为不附链接，不影响写入本身。
     */
    turnId?: string;
    /**
     * 出站给 Go 的 traceparent。优先来自 X-Traceparent 或标准 traceparent；
     * 都没有时，用 32 位 hex 的 turnId 接上同一条 trace。spanId 是本进程这一跳。
     */
    trace?: {
        traceId: string;
        spanId: string;
        flags: string;
    };
    /** Current Lark message from Limen call_context; backend validates sender and group. */
    larkMessageId?: string;
    /** 调用方主动提供的可选追踪标识，不可信且不参与用户身份判定。 */
    clientId?: string;
    runId?: string;
    requestId: string;
}

/**
 * 用 AsyncLocalStorage 在「请求 → MCP transport → 工具 handler → outer client」
 * 全链路隐式传递用户身份，避免逐层显式透参。
 */
export const userContext = new AsyncLocalStorage<RequestContext>();

/** 读取当前请求的用户上下文；不在请求作用域内返回 undefined。 */
export function getUserContext(): RequestContext | undefined {
    return userContext.getStore();
}

/** 统一读取将要透传给 Go backend 的已提取平台登录凭证。 */
export function getBackendCredentialToken(context?: RequestContext): string {
    return context?.backendCredential?.token ?? context?.token ?? '';
}
