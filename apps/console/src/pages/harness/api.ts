import { ApiError } from '@/lib/api';
import type { Activation, Catalog, Detail, Draft, EditorValues, Identity, PublicConfig } from './types';

const prefix = '/api/ish/admin/api/';
const messages: Record<string, string> = {
    ISH_ASSET_FORBIDDEN: '没有此专家的操作权限。',
    ISH_DRAFT_SETTINGS_INVALID: '配置不符合原专家约束，请检查模型、工具和参数。',
    ISH_EXPERT_PUBLICATION_CONFLICT: '生效版本已变化，当前输入已保留，请重新载入后核对。',
    ISH_DRAFT_CONFLICT: '配置已被更新，当前输入已保留，请重新载入后核对。',
    ISH_MCP_REVISION_CONFLICT: '服务配置已变化，当前输入已保留，请重新载入后核对。',
    ISH_MCP_KEY_CONFLICT: '此 MCP 服务标识已存在，请使用其他标识。',
    ISH_MCP_DEFINITION_INVALID: 'MCP 配置无效，请检查服务地址、认证与上下文字段。',
    ISH_MCP_DEPLOYMENT_MANAGED: '此服务由环境配置维护，请在 Nacos 中调整。',
    ISH_MCP_ARCHIVED: '此服务已归档，请先恢复服务。',
    ISH_MCP_TOOL_LIMIT: '目录工具数量已达到上限，请精简服务目录后重试。',
    ISH_MCP_SERVER_LIMIT: '服务数量已达到上限，请复用已有服务或恢复归档服务。',
    ISH_MCP_TOOL_NAME_CONFLICT: '发现工具名称冲突，本次目录未替换，请核对服务标识和工具名。',
    ACTOR_CAPACITY_EXCEEDED: '当前专家的并发请求已达上限，本次尚未开始处理。',
    OWNER_QUEUE_FULL: '当前专家的并发请求已达上限，本次尚未开始处理。',
    QUEUE_FULL: '服务队列已满，本次尚未开始处理，请稍后核对同一请求。',
    THREAD_RECOVERY_REQUIRED: '此会话暂不能继续，请先核对已有执行结果；如需另行处理，请新建对话，避免重复操作。',
    THREAD_BUSY: '此会话仍有请求处理中，请等待原结果后再继续。',
};

/** A client belongs to one Console identity. No token or CSRF is persisted. */
export function createHarnessClient() {
    let csrf = '';
    let opening: Promise<{identity: Identity; config: PublicConfig}> | undefined;
    function liveCsrf() {
        const name = window.location.protocol === 'https:' ? '__Host-ish_admin_csrf' : 'ish_admin_csrf';
        const value = document.cookie.split(';').map(item => item.trim()).find(item => item.startsWith(name + '='))?.slice(name.length + 1);
        return value && /^[a-f0-9]{64}$/.test(value) ? value : csrf;
    }
    async function response(path: string, body?: unknown, signal?: AbortSignal) {
        let result: Response;
        const currentCsrf = liveCsrf();
        try {
            result = await fetch(prefix + path, {
                credentials: 'include', redirect: 'error', signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(20000)]) : AbortSignal.timeout(20000),
                method: body === undefined ? 'GET' : 'POST',
                headers: body === undefined ? {} : {...(body instanceof FormData ? {} : {'Content-Type': 'application/json'}), ...(currentCsrf ? {'X-CSRF-Token': currentCsrf} : {})},
                ...(body === undefined ? {} : {body: body instanceof FormData ? body : JSON.stringify(body)}),
            });
        } catch {
            throw new ApiError('连接失败，当前输入已保留；提交请求请先重新载入核对实际结果。', 0);
        }
        if (!result.ok) {
            const detail = await result.json().catch(() => ({}));
            const reason = detail.data?.reason ?? detail.error;
            if (result.status === 401 || ['CONSOLE_ACCESS_DENIED', 'MODULE_FORBIDDEN'].includes(reason))
                window.dispatchEvent(new CustomEvent('console:access-invalid'));
            if (result.status === 401) { csrf = ''; opening = undefined; }
            throw new ApiError(detail.message || messages[reason] || (result.status === 409 ? '版本已变化，当前输入已保留，请重新载入核对。' : result.status === 403 ? '没有此操作的权限。' : 'Harness 服务暂不可用，请重试。'), result.status, reason);
        }
        return result;
    }
    const json = async <T,>(path: string, body?: unknown): Promise<T> => {
        if (path !== 'login' && path !== 'public-config') await open();
        return (await response(path, body)).json();
    };
    function open() {
        if (!opening) opening = Promise.all([
            json<Identity & {csrf: string}>('login', {}), json<PublicConfig>('public-config'),
        ]).then(([identity, config]) => { csrf = identity.csrf; return {identity, config}; }).catch(error => { opening = undefined; throw error; });
        return opening;
    }
    return {
        open,
        request: <T,>(path: string, body: object) => json<T>(path, body),
        async raw(path: string, body: unknown, signal?: AbortSignal) {
            await open(); return response(path, body, signal);
        },
        catalog: () => json<Catalog>('catalog'),
        read: (expert: string, baseVersion: string) => json<Detail>('experts/read', {expert, baseVersion}),
        createDraft: (detail: Detail) => json<Draft>('drafts/create', {expert: detail.expert, baseVersion: detail.base_version}),
        submit: (draft: Draft, values: EditorValues, publicationRevision: number, live: boolean) =>
            json<Activation & {draft?: Draft}>(live ? 'drafts/publish-live' : 'drafts/save', {id: draft.id, revision: draft.revision, ...values, ...(live ? {publicationRevision} : {})}),
        activate: (expert: string, version: string, revision: number, rollback = true) => json<Activation>('experts/activate', {expert, version, revision, rollback}),
        async export(expert: string, baseVersion: string) {
            await open();
            return (await response('experts/export', {expert, baseVersion})).blob();
        },
    };
}
export type HarnessClient = ReturnType<typeof createHarnessClient>;
