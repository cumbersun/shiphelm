import { ProviderSetupGuide } from './GatewaySetupGuide';
import { useEffect, useRef, useState } from 'react';
import { Button } from '@gate/gate-ui';
import { InlineLoading } from '@/ui';
import { request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { Capability } from '@/views/local-conversation/api';
import { isSetupJobActive, ProviderSetupClient, SetupClientError, setupErrorMessage, type SetupAction, type SetupSnapshot } from './providerSetupClient';

const phaseLabels: Record<string, string> = { detecting: '正在检查工具…', downloading: '正在下载工具…', verifying: '正在校验安装文件…', installing: '正在安装工具…', extracting: '正在安装…', committing: '正在完成安装…', authorizing: '请在浏览器中完成官方登录', checking_auth: '正在确认登录状态…' };
const authLabels: Record<string, string> = { authenticated: '已登录', not_required: '已使用现有配置', login_required: '需要登录', expired: '登录已过期', authenticating: '正在登录', unknown: '登录状态待确认' };
const officialHosts: Record<string, string[]> = { codex: ['auth.openai.com', 'chatgpt.com'], cursor: ['cursor.com', 'www.cursor.com'], claude: ['claude.ai', 'console.anthropic.com', 'platform.claude.com'] };
function officialURL(provider: string, value?: string) {
    try { const url = new URL(value ?? ''); return url.protocol === 'https:' && !url.username && !url.password && officialHosts[provider]?.includes(url.hostname) ? url.href : undefined; }
    catch { return undefined; }
}

export function ProviderSetupPanel({ gatewayID, provider, onChanged, onContinue, compact = false, current = false, capability }: { gatewayID: string; provider: string; onChanged: () => unknown; onContinue: () => void; compact?: boolean; current?: boolean; capability?: Capability }) {
    const userID = useCurrentUserStore(state => state.user?.userId);
    const name = provider === 'claude' ? 'Claude Code' : provider === 'cursor' ? 'Cursor' : 'Codex';
    const [snapshot, setSnapshot] = useState<SetupSnapshot>();
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const client = useRef<ProviderSetupClient>();
    const reload = useRef<() => Promise<void>>();
    const changed = useRef(onChanged);
    changed.current = onChanged;
    const pending = useRef<{ action: SetupAction; id: string }>();
    const submitting = useRef(false);
    useEffect(() => {
        setSnapshot(undefined); setError(''); setBusy(false); pending.current = undefined; submitting.current = false;
        let disposed = false;
        let sequence = 0;
        let timer: ReturnType<typeof setTimeout>;
        let reported = '';
        const local = new ProviderSetupClient(provider, async () => {
            const result = await request.post<{ ticket: string }>('/api/execution/local-gateway/setup-ticket', { gateway_id: gatewayID, provider }, { skipErrorToast: true });
            return result.data.ticket;
        });
        client.current = local;
        const load = async () => {
            const current = ++sequence;
            clearTimeout(timer);
            let delay = 3000;
            try {
                const value = await local.snapshot();
                if (disposed || current !== sequence) return;
                if (value.job?.client_request_id && value.job.client_request_id === pending.current?.id && value.job.action === pending.current.action) pending.current = undefined;
                setSnapshot(value); setError('');
                delay = value.job?.status === 'waiting_user' ? 3000 : isSetupJobActive(value.job) ? 1000 : 3000;
                if (value.job && !isSetupJobActive(value.job) && value.job.id !== reported) {
                    reported = value.job.id;
                    void Promise.resolve(changed.current()).catch(() => {});
                }
            } catch (e) {
                if (!disposed && current === sequence) setError(e instanceof SetupClientError ? e.code : 'setup_unavailable');
            } finally {
                if (!disposed && current === sequence) timer = setTimeout(() => void load(), delay);
            }
        };
        reload.current = load;
        void load(); // Opening reads state only; install and login require a click.
        return () => { disposed = true; ++sequence; clearTimeout(timer); local.dispose(); if (client.current === local) client.current = undefined; };
    }, [gatewayID, provider, userID]);

    const act = async (action: SetupAction | 'cancel') => {
        const local = client.current;
        if (!local || submitting.current) return;
        submitting.current = true; setBusy(true); setError('');
        try {
            if (action === 'cancel' && snapshot?.job) await local.cancel(snapshot.job.id, crypto.randomUUID());
            else if (action !== 'cancel') {
                if (pending.current?.action !== action) pending.current = { action, id: crypto.randomUUID() };
                await local.start(action, pending.current.id);
                pending.current = undefined;
            }
            if (client.current === local) await reload.current?.();
        } catch (e) {
            if (client.current === local) {
                const code = e instanceof SetupClientError ? e.code : 'setup_unavailable';
                if (code !== 'local_connection_failed') pending.current = undefined;
                setError(code);
                if (code === 'operation_in_progress') await reload.current?.();
            }
        } finally { if (client.current === local) { submitting.current = false; setBusy(false); } }
    };
    const active = isSetupJobActive(snapshot?.job);
    const installed = snapshot?.installation.state === 'installed' || (compact && (!snapshot || snapshot.installation.state === 'unknown') && !!capability?.installed);
    const authState = snapshot?.authentication.state === 'unknown' || !snapshot ? capability?.setup?.authentication_state ?? 'unknown' : snapshot.authentication.state;
    const ready = (snapshot?.readiness === 'ready' || (snapshot?.readiness === 'unknown' && capability?.setup?.readiness === 'ready')) && !active;
    const action: SetupAction = !installed ? 'prepare' : snapshot?.next_action === 'login' || ['login_required', 'expired'].includes(authState) ? 'login' : 'check';
    const actionLabel = action === 'prepare' ? `准备 ${name}` : action === 'login' ? `登录 ${name}` : '重新检测';
    const prompt = snapshot?.job?.authorization;
    const url = active && (!prompt?.expires_at || Date.parse(prompt.expires_at) > Date.now()) ? officialURL(provider, prompt?.url) : undefined;
    const feedback = error || (!active && snapshot?.job?.error_code) || snapshot?.error_code;
    if (compact) {
        const label = action === 'prepare' ? '安装' : action === 'login' ? '登录' : ready ? '重新检测' : '检查登录';
        const state = !snapshot && !error ? '正在读取状态…' : !installed ? '未安装' : ready ? `${authLabels[authState] ?? '已就绪'} · 可以执行` : `已安装 · ${authLabels[authState] ?? authLabels.unknown}`;
        return <section className="gateway-provider-tool" aria-label={`${name} CLI`}>
            <div className="gateway-tool-row">
                <strong>{name} CLI{current ? '（当前工具）' : ''}</strong>
                <div className="gateway-tool-status-actions">
                    <span>{state}</span>
                    {active ? <Button type="secondary" size="xxs" aria-label={`取消 ${name} 操作`} disabled={busy || snapshot?.job?.status === 'cancelling'} onClick={() => void act('cancel')}>取消</Button>
                        : <Button type={ready ? 'secondary' : 'primary'} size="xxs" aria-label={`${label} ${name} CLI`} disabled={busy || !snapshot || snapshot.error_code === 'process_recovery_required'} onClick={() => void act(action)}>{busy ? '正在提交…' : pending.current?.action === action ? `重试${label}` : label}</Button>}
                </div>
            </div>
            {(active || url || feedback) && <div className="gateway-provider-feedback">
                {active && <p className="gateway-caption" role="status" aria-live="polite"><InlineLoading size={14} />{snapshot?.job?.status === 'cancelling' ? '正在取消，请稍候…' : phaseLabels[snapshot?.job?.phase ?? ''] ?? '正在准备…'}</p>}
                {active && snapshot?.job?.action === 'login' && provider !== 'codex' && <p className="gateway-caption">{name} 使用此电脑上的共享账号，登录后本机终端也可能使用该账号。</p>}
                {url && <p><a href={url} target="_blank" rel="noopener noreferrer">浏览器未打开？继续 {name} 官方登录</a></p>}
                {active && prompt?.code && <p className="gateway-caption">授权码：<code>{prompt.code}</code></p>}
                {feedback && <p className="gateway-notice" role="alert">{setupErrorMessage(feedback)}</p>}
                {error && <Button type="secondary" size="xxs" disabled={busy} onClick={() => void reload.current?.()}>重新读取 {name} 状态</Button>}
            </div>}
            <div className="gateway-provider-feedback"><ProviderSetupGuide provider={provider} /></div>
        </section>;
    }
    return <section aria-label={`${name} 工具准备`}>
        <div className="gateway-tool-list">
            <div className="gateway-tool-row"><strong>{name} CLI</strong><span>{installed ? `已安装${snapshot?.installation.version ? ` · ${snapshot.installation.version}` : ''}` : snapshot?.installation.state === 'not_installed' ? '尚未安装' : '待检测'}</span></div>
            <div className="gateway-tool-row"><strong>账号状态</strong><span>{authLabels[snapshot?.authentication.state ?? 'unknown'] ?? authLabels.unknown}</span></div>
        </div>
        {provider !== 'codex' && <p className="gateway-caption">{name} 使用此电脑上的共享账号。登录后，本机终端中的同一工具也可能使用该账号。</p>}
        {!snapshot && !error && <p role="status"><InlineLoading size={14} />正在读取本机准备状态…</p>}
        {active && <p className="gateway-caption" role="status" aria-live="polite"><InlineLoading size={14} />{snapshot?.job?.status === 'cancelling' ? '正在取消，请稍候…' : phaseLabels[snapshot?.job?.phase ?? ''] ?? '正在准备…'}</p>}
        {url && <p><a href={url} target="_blank" rel="noopener noreferrer">浏览器未打开？继续官方登录</a></p>}
        {active && prompt?.code && <p className="gateway-caption">授权码：<code>{prompt.code}</code></p>}
        {feedback && <p className="gateway-notice" role="alert">{setupErrorMessage(feedback)}</p>}
        {ready && <p className="gateway-caption" role="status">工具已就绪，可以回到原会话继续。草稿和工作目录已保留。</p>}
        <div className="gateway-connection-actions">
            {active ? <Button type="secondary" size="xxs" disabled={busy || snapshot?.job?.status === 'cancelling'} onClick={() => void act('cancel')}>取消</Button>
                : <Button type={ready ? 'secondary' : 'primary'} size="xxs" disabled={busy || !snapshot || snapshot.error_code === 'process_recovery_required'} onClick={() => void act(action)}>{busy ? '正在提交…' : pending.current?.action === action ? `重试${actionLabel}` : actionLabel}</Button>}
            {error && <Button type="secondary" size="xxs" disabled={busy} onClick={() => void reload.current?.()}>重新读取状态</Button>}
            {ready && <Button type="primary" size="xxs" disabled={busy} onClick={onContinue}>继续对话</Button>}
        </div>
        {active && <p className="gateway-caption">关闭此窗口后准备仍会继续，再次打开可查看进度。</p>}
        <ProviderSetupGuide provider={provider} />
    </section>;
}
