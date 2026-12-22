import { request } from '@/utils/request';
import { RUN_EVENTS_PAGE_SIZE } from './session';
import type { ConversationAPI, Message, Run, RunEvent } from './session';

export interface Conversation { send_receipt?: { message: Message; run: Run }; pending_count?: number; workflow_step_id?: string; state_version?: number; id: string; title: string; gateway_id?: string | null; provider: string | null; provider_locked_at?: string | null; workspace_ref: string | null; last_model: string | null; status: string; work_item_id?: string; requirement_id?: string; updated_at?: string }
export interface ProviderSetupSummary { protocol_version: number; actions: string[]; installation_state: string; authentication_state: string; readiness: string; checked_at?: string; error_code?: string }
export interface NativeAuthentication { state: string; checked_at: string; error_code?: string }
export interface Capability { authentication?: NativeAuthentication; setup?: ProviderSetupSummary; permission_modes?: string[]; provider: string; available: boolean; installed: boolean; version: string; models: { id: string; label: string; is_default?: boolean }[]; model_catalog_source: string; probe_error_code?: string }
export interface GatewayStatus { supports_provider_setup_v1?: boolean; setup_providers?: string[]; supports_permissions?: boolean; supports_auto_review?: boolean; gateway_id?: string; online: boolean; version?: string; upgrade_required: boolean; supports_conversation_ws_v1: boolean; provider_capabilities: Capability[] }
export interface Workspace { workspace_ref: string; display_name: string; path: string }
export interface FileEntry { name: string; path: string; type: 'directory' | 'file'; size: number }
const root = '/api/execution';
export const get = async <T,>(path: string): Promise<T> => (await request.get<T>(root + path, { skipErrorToast: true })).data;
export async function allPages<T>(path: string): Promise<T[]> {
    const rows: T[] = [];
    for (let page = 1; ; page++) {
        const result = await get<{ items: T[] | null }>(`${path}${path.includes('?') ? '&' : '?'}page=${page}&page_size=100`);
        const items = result.items ?? []; rows.push(...items);
        if (items.length < 100) return rows;
    }
}
export const findSendReceipt = async (requestID: string): Promise<Conversation | undefined> => (await request.get<{ conversation: Conversation | null }>(`${root}/message-receipts/${requestID}`, { skipErrorToast: true, timeout: 10000 })).data.conversation ?? undefined;
export const conversationAPI: ConversationAPI = {
    receipt: async (requestID, conversationID) => {
        const row = await findSendReceipt(requestID);
        if (row && row.id !== conversationID) throw new Error('发送回执与当前会话不匹配');
        return row?.send_receipt;
    },
    history: (id, before) => get(`/conversations/${id}/history?${new URLSearchParams({ limit: '30', ...(before ? { before } : {}) })}`),
    sync: async (id, after, known) => (await request.post(`${root}/conversations/${id}/sync`, { after, known }, { skipErrorToast: true })).data,
    queue: (id) => get(`/conversations/${id}/queue`),
    pause: (id, paused) => request.patch(`${root}/conversations/${id}/queue`, { paused }, { skipErrorToast: true }),
    edit: (id, state_version, content, selection) => request.patch(`${root}/runs/${id}`, { state_version, content, ...selection }, { skipErrorToast: true }),
    messages: (id) => allPages<Message>(`/conversations/${id}/messages`),
    runs: (id) => allPages<Run>(`/conversations/${id}/runs`),
    run: (id) => get(`/runs/${id}`),
    events: async (id, after) => ((await get<{ items: (RunEvent & { event_name: string })[] | null }>(`/runs/${id}/events?after_seq=${after}&limit=${RUN_EVENTS_PAGE_SIZE}`)).items ?? []).map((item) => ({ ...item, name: item.event_name })),
    send: async (id, content, requestID, selection) => (await request.post(`${root}/conversations/${id}/messages`, { content, client_request_id: requestID, ...selection }, { skipErrorToast: true })).data,
    cancel: (id) => request.post(`${root}/runs/${id}/cancel`, {}, { skipErrorToast: true }),
};
export const createConversation = async (input: object): Promise<Conversation> => (await request.post(`${root}/conversations`, input, { skipErrorToast: true })).data;
export const patchConversation = async (id: string, patch: object): Promise<Conversation> => (await request.patch(`${root}/conversations/${id}`, patch)).data;
export const archiveConversation = (id: string, archived: boolean) => request.post(`${root}/conversations/${id}/${archived ? 'archive' : 'restore'}`, {});
// No platform auth headers, absolute paths or file contents go through the Backend client.
export class LocalGatewayError extends Error {
    constructor(public status: number, message: string) { super(message); }
}
async function fetchLocalGateway(url: string, options: RequestInit) {
    try {
        return await fetch(url, options);
    } catch (error) {
        if (options.signal?.reason?.name === 'TimeoutError') throw new Error('连接本机服务超时，请检查本机连接后重试。');
        if (options.signal?.aborted) throw error;
        if (error instanceof TypeError) throw new TypeError('无法连接本机服务，请检查本机连接后重试。');
        throw error;
    }
}

export async function localGet<T>(path: string, body?: object, timeoutMs = 10000, gatewayUrl = 'http://127.0.0.1:18082'): Promise<T> {
    const response = await fetchLocalGateway(`${gatewayUrl}/api/execution/v1${path}`, { method: body ? 'POST' : 'GET', credentials: 'omit', signal: AbortSignal.timeout(timeoutMs), ...(body ? { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : {}) });
    const result = await response.json().catch(() => null);
    if (!response.ok) throw new LocalGatewayError(response.status, result?.data?.error_code ?? (response.status === 404 ? '当前 Gateway 缺少目录接口，请更新后重启' : '本地 Gateway 请求失败'));
    if (!result?.data) throw new Error('Gateway 响应格式不兼容');
    return result.data;
}

export const fetchNativeCLIStatus = (provider: string, gatewayUrl?: string) =>
    localGet<Pick<Capability, 'provider' | 'installed' | 'authentication'>>(`/cli-status/${encodeURIComponent(provider)}`, undefined, 15000, gatewayUrl);

export const refreshGatewayCapabilities = (provider: string) => localGet<{ provider_capabilities: Capability[] }>(`/capabilities/${encodeURIComponent(provider)}/refresh`, {}, 60000);

// Native folder selection can take longer than ordinary local API requests.
// Keep the absolute path local and defer binding until the user confirms it.
export async function pickLocalDirectory(signal: AbortSignal): Promise<{ path: string; cancelled: boolean }> {
    const response = await fetchLocalGateway('http://127.0.0.1:18082/api/execution/v1/workspaces/pick-directory', {
        method: 'POST', credentials: 'omit', signal,
        headers: { 'Content-Type': 'application/json' }, body: '{}',
    });
    const result = await response.json().catch(() => null);
    if (!response.ok) {
        if (response.status === 404 || response.status === 405) throw new Error('当前 Gateway 不支持目录选择，请更新并重启 Gateway。');
        if (response.status === 409) throw new Error('目录选择窗口已打开，请先完成或取消选择。');
        throw new Error('无法打开目录选择窗口，请确认本机 Gateway 正常运行后重试。');
    }
    if (typeof result?.data?.path !== 'string' || typeof result?.data?.cancelled !== 'boolean') throw new Error('目录选择结果无效，请更新 Gateway 后重试。');
    return result.data;
}

// Explicit user-selected document copy only; never load HTML as an application page.
export async function localDocument(workspaceRef: string, path: string): Promise<Blob> {
    const response = await fetchLocalGateway(`http://127.0.0.1:18082/api/execution/v1/files/download?${new URLSearchParams({ workspace_ref: workspaceRef, path })}`, { credentials: 'omit', signal: AbortSignal.timeout(30000) });
    if (!response.ok) {
        const result = await response.json().catch(() => null);
        throw new LocalGatewayError(response.status, result?.data?.error_code ?? '读取上传文件失败，请检查 Gateway 版本和目录权限');
    }
    return response.blob();
}
