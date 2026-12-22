import { Client, type ClientConfig } from '@langchain/langgraph-sdk';

/**
 * Abee→limen 薄代理前缀（T1，apps/backend 的 /api/abee/limen/*）。同域相对路径，
 * cookie 自动带，代理服务端注入身份头，前端不需要任何鉴权配置。
 * 挂在 /api 下是为了借道边缘网关既有的 /api 转发规则（独立前缀在网关层无路由）。
 */
export const LIMEN_PROXY_BASE_URL = '/api/abee/limen';

/**
 * P1a：把「当前空间」作为请求头带给 limen，让模型不必再抄 36 位 UUID。
 *
 * 背景：space_id 一直都在会话上下文信封里（page_context.space.id），模型只是把它
 * 读出来再抄一遍到工具入参。2026-08-30 真机实测中它抄错了一位
 * （6c6c376f… → 6c6f376f…），业务线列表返回空、建需求报「该空间未启用占位项目」，
 * 排查方向被带到一个根本不存在的空间上，整轮 E2E 白跑。值本来就在管道里，不该让模型经手。
 *
 * 链路：这里发头 → limen「调用上下文·参数模板」渲染 ${x-limen-codrive-space-id}
 *      → agent-mcp 透传 X-Codrive-Space-Id → backend 优先采用。
 *
 * 取值用 URL 的 ?spaceId=，与 App.tsx 全站口径一致。
 * **必须在请求时取**：client 是 useMemo(…, []) 只创建一次，而空间会随页面切换而变，
 * 用 defaultHeaders 会把首次进入时的空间钉死在整个会话上。
 */
function currentSpaceIdFromUrl(): string {
    try {
        return new URLSearchParams(window.location.search).get('spaceId')?.trim() ?? '';
    } catch {
        return '';
    }
}

/** Keep file requests in the same current-space scope as the streaming SDK.
 * @param init Original request options, including the browser-owned multipart body.
 * @returns Request options with the current space header when explicitly present.
 */
export function withLimenSpaceContext(init: RequestInit = {}, spaceId = currentSpaceIdFromUrl()): RequestInit {
    if (!spaceId) return init;
    const headers = new Headers(init.headers);
    headers.set('X-Limen-Codrive-Space-Id', spaceId);
    return { ...init, headers };
}

/** 移植自 limen webui 的 core/api/client.ts，去掉了它的网关 header 注入
 * （那是 limen webui 自己直连 limen 后端才需要的；Abee 走同域代理，cookie 天然带）。
 * SDK 内部用 `new URL(apiUrl)` 解析，不接受相对路径，须拼成当前 origin 下的绝对 URL。*/
export function createLimenStreamClient(callerOptions?: ClientConfig['callerOptions'], spaceId?: string): Client {
    const apiUrl = new URL(LIMEN_PROXY_BASE_URL, window.location.origin).toString();
    return new Client({
        apiUrl,
        callerOptions,
        // onRequest 而非 defaultHeaders：见 currentSpaceIdFromUrl 注释，必须按请求取值。
        onRequest: (_url, init) => withLimenSpaceContext(init, spaceId),
    });
}
