import { useCallback, useEffect, useRef, useState } from 'react';
import { fetchGatewayConfig, fetchLocalGateway, resolveLocalGatewayUrl } from '@/api/gatewayApi';
import { request } from '@/utils/request';

export interface MaintenanceJob { task_id: string; action: string; status: 'running' | 'success' | 'failed'; stage: string; error?: string; version?: string }
export interface MaintenanceState { protocol: number; nonce: string; job?: MaintenanceJob; autostart: boolean; autostart_supported: boolean }
export const maintenanceStageText: Record<string, string> = {
    preparing: '正在准备…', downloading: '正在下载并校验更新…', waiting: '正在等待任务完成，暂不接收新任务…',
    stopping: '正在停止本机服务…', installing: '正在安装更新…', restarting: '正在重新连接…',
    verifying: '正在确认新版本可以使用…', restoring: '正在恢复原版本…', binding: '正在连接当前账号…', completed: '操作已完成',
};
export function useGatewayMaintenance(enabled: boolean, onRecheck: () => void) {
    const [state, setState] = useState<MaintenanceState>();
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const [disconnected, setDisconnected] = useState(false);
    const activated = useRef(enabled); activated.current ||= enabled;
    const alive = useRef(true);
    const base = useRef(resolveLocalGatewayUrl());
    const latest = useRef(state); latest.current = state;
    const completed = useRef('');
    // The endpoint retains the last job. Only report results observed in this dialog.
    const observedJob = useRef('');
    const callback = useRef(onRecheck); callback.current = onRecheck;
    useEffect(() => {
        alive.current = true;
        if (!activated.current) return () => { alive.current = false; };
        let cancelled = false;
        let timer: ReturnType<typeof setTimeout>;
        const poll = async () => {
            try {
                const next = await fetchLocalGateway<MaintenanceState>(base.current, '/api/gateway/maintenance', {}, 3500);
                if (cancelled) return;
                if (next.job?.status === 'running') observedJob.current = next.job.task_id;
                setState(next); setDisconnected(false); setError(current => current.startsWith('暂时无法读取') ? '' : current);
                if (next.job && next.job.task_id === observedJob.current && next.job.status !== 'running' && completed.current !== next.job.task_id) {
                    completed.current = next.job.task_id; callback.current();
                }
            } catch {
                if (cancelled) return;
                setDisconnected(true);
                if (!latest.current) setError('暂时无法读取本机管理状态，请重新检测，或使用兼容命令。');
            } finally { if (!cancelled) timer = setTimeout(poll, 2000); }
        };
        void fetchGatewayConfig().then(config => { base.current = resolveLocalGatewayUrl(config.gateway_url); }).catch(() => {}).finally(() => { if (!cancelled) void poll(); });
        return () => { cancelled = true; alive.current = false; clearTimeout(timer); };
    }, [enabled]);
    const act = useCallback(async (action: string, enabled?: boolean) => {
        if (!latest.current || busy) return;
        observedJob.current = '';
        setBusy(true); setError('');
        try {
            const body: Record<string, unknown> = { action, enabled };
            if (action === 'bind') {
                const { data } = await request.post<{ install_token: string; backend_url?: string }>('/api/execution/local-gateway/install-token', {});
                if (!data.backend_url) throw new Error('平台尚未启用网页连接，请使用兼容连接命令。');
                body.token = data.install_token; body.backend = data.backend_url;
            }
            const job = await fetchLocalGateway<MaintenanceJob>(base.current, '/api/gateway/maintenance', {
                method: 'POST', headers: { Authorization: `Bearer ${latest.current.nonce}` }, body: JSON.stringify(body),
            }, 15000);
            if (alive.current) {
                observedJob.current = job.task_id;
                setState(current => current ? {
                    ...current, job,
                    autostart: action === 'autostart' && job.status === 'success' && typeof enabled === 'boolean' ? enabled : current.autostart,
                } : current);
            }
        } catch (e) { if (alive.current) setError(e instanceof Error ? e.message : '操作未完成，请重新检测。'); }
        finally { if (alive.current) setBusy(false); }
    }, [busy]);
    const feedbackJob = state?.job?.task_id === observedJob.current ? state.job : undefined;
    return { state, feedbackJob, error, busy: busy || state?.job?.status === 'running' || (activated.current && !state), disconnected, act };
}
