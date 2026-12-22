export type SetupAction = 'prepare' | 'login' | 'check';
export interface SetupJob {
    id: string;
    provider: string;
    action: SetupAction;
    client_request_id?: string;
    status: 'running' | 'waiting_user' | 'cancelling' | 'succeeded' | 'failed' | 'cancelled' | 'interrupted';
    phase: string;
    revision: number;
    error_code?: string;
    authorization?: { url?: string; code?: string; expires_at?: string };
}
export interface SetupSnapshot {
    provider: string;
    revision: number;
    installation: { state: string; version?: string; source?: string };
    authentication: { state: string; scope?: string; checked_at?: string };
    readiness: string;
    next_action?: SetupAction;
    error_code?: string;
    job: SetupJob | null;
}
export const isSetupJobActive = (job?: SetupJob | null) => !!job && ['running', 'waiting_user', 'cancelling'].includes(job.status);
export class SetupClientError extends Error {
    constructor(public code: string, public status = 0) { super(code); }
}
type Session = { token: string; expires_at: string };
const base = 'http://127.0.0.1:18082/api/execution/v1/provider-setup';

/** One instance per signed-in user, Gateway and Provider. Secrets live only in
 * this instance; disposal and account changes drop them without browser storage. */
export class ProviderSetupClient {
    private session?: Session;
    private exchange?: Promise<Session>;
    private abort = new AbortController();
    constructor(private provider: string, private issueTicket: () => Promise<string>, private fetcher: typeof fetch = fetch) {}
    dispose() { this.abort.abort(); this.session = undefined; this.exchange = undefined; }
    private async local<T>(path: string, token: string, body?: object): Promise<T> {
        let response: Response;
        try {
            response = await this.fetcher(base + path, {
                method: body ? 'POST' : 'GET', credentials: 'omit', cache: 'no-store',
                signal: AbortSignal.any([this.abort.signal, AbortSignal.timeout(15_000)]),
                headers: { Authorization: `Bearer ${token}`, ...(body ? { 'Content-Type': 'application/json' } : {}) },
                ...(body ? { body: JSON.stringify(body) } : {}),
            });
        } catch { throw new SetupClientError('local_connection_failed'); }
        const result = await response.json().catch(() => null);
        if (!response.ok) throw new SetupClientError(result?.data?.error_code ?? 'setup_unavailable', response.status);
        if (!result?.data) throw new SetupClientError('invalid_response');
        return result.data;
    }
    private getSession(): Promise<Session> {
        if (this.abort.signal.aborted) return Promise.reject(new SetupClientError('local_connection_failed'));
        if (this.session && Date.parse(this.session.expires_at) > Date.now() + 5000) return Promise.resolve(this.session);
        if (!this.exchange) {
            this.exchange = this.issueTicket().then(ticket => this.local<Session>('/session', ticket, { provider: this.provider })).then(session => {
                if (this.abort.signal.aborted) throw new SetupClientError('local_connection_failed');
                this.session = session;
                return session;
            }).finally(() => { this.exchange = undefined; });
        }
        return this.exchange;
    }
    private async call<T>(path: string, body?: object): Promise<T> {
        for (let attempt = 0; ; attempt++) {
            const session = await this.getSession();
            try { return await this.local<T>(path, session.token, body); }
            catch (error) {
                if (attempt === 0 && error instanceof SetupClientError && error.code === 'setup_session_expired') {
                    this.session = undefined;
                    continue; // Replay the exact body and request ID after renewal.
                }
                throw error;
            }
        }
    }
    snapshot() { return this.call<SetupSnapshot>(`/providers/${this.provider}`); }
    start(action: SetupAction, requestID: string) { return this.call<SetupJob>(`/providers/${this.provider}/jobs`, { action, client_request_id: requestID }); }
    cancel(job: string, requestID: string) { return this.call<SetupJob>(`/jobs/${encodeURIComponent(job)}/cancel`, { client_request_id: requestID }); }
}

export function setupErrorMessage(code?: string): string {
    const messages: Record<string, string> = {
        provider_busy: '当前工具正在执行任务，请结束任务后再试。',
        operation_in_progress: '当前工具已有准备任务，正在恢复进度。',
        platform_offline: '本机服务尚未连接平台，请检查连接后重试。',
        binding_mismatch: '本机连接已变化，请重新检查连接。',
        provider_setup_disabled: '当前工具暂未开放自动准备，可使用手动安装方式。',
        configured_path_invalid: '配置的工具路径不可用，请修正 Codrive CLI 配置后重新检查。',
        configured_cli_incompatible: '配置的 CLI 版本暂不支持自动准备，请修正配置或使用手动方式。',
        unsupported_cli_version: '当前 CLI 版本不兼容，请通过官方安装脚本更新工具。',
        install_failed: '安装未完成，请检查网络和官方安装脚本的运行环境后重试。',
        installation_not_found: '安装脚本已结束，但尚未找到 CLI，请重新检测或查看官方安装指引。',
        runtime_changed: '工具文件已变化，请重新检查。',
        execution_state_changed: '执行未成功，工具或登录状态需要重新检测。',
        local_store_unhealthy: '本机准备记录暂时不可用，请检查本机存储后重试。',
        integrity_check_failed: '安装文件校验失败，请重试下载。',
        verification_failed: '安装文件校验失败，请重试下载。',
        download_failed: '下载未完成，请检查网络后重试。',
        local_connection_failed: '暂时无法连接本机。重新检测可恢复进度，重试会沿用同一次请求。',
        invalid_setup_ticket: '准备凭证已过期，请重新检测。',
        auth_probe_failed: '暂时无法确认登录状态，请检查网络后重新检测。',
        login_incomplete: '尚未确认登录成功，请完成浏览器中的授权后重新检测。',
        operation_timeout: '等待超时，可以重新检测或发起新的登录。',
        operation_cancelled: '操作已取消，已有安装和账号信息已保留。',
        gateway_restarted: '本机服务已重启，请重新检测后继续。',
        process_recovery_required: '旧登录进程尚未退出，请结束该进程并重启 Codrive CLI 后继续。',
    };
    return code ? messages[code] ?? '操作未完成，请重新检测后重试。' : '';
}
