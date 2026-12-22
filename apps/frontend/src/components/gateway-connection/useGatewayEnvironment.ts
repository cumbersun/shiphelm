import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { compareGatewayVersions, type GatewayConfigData, fetchGatewayConfig, fetchLocalGateway, resolveLocalGatewayUrl, LOCAL_GATEWAY_STATUS_REFRESH_EVENT } from '@/api/gatewayApi';
import { needsBrowserPermission } from './connectionState';
import { useLoopbackPermission } from './useLoopbackPermission';
import { request } from '@/utils/request';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { GatewayStatus } from '@/views/local-conversation/api';
import type { MaintenanceJob } from './useGatewayMaintenance';

export interface GatewayEnvironment { id: string; name: string; backend_url: string; origins: string[] }
interface EnvironmentJob extends MaintenanceJob { backend_url?: string; gateway_id?: string }
interface EnvironmentState { gateway_version?: string; capabilities?: string[]; protocol: number; nonce: string; backend_url: string; target: GatewayEnvironment; job?: EnvironmentJob }
const normalize = (url: string) => url.trim().replace(/\/+$/, '');
export function environmentMismatch(target?: GatewayEnvironment, local?: EnvironmentState): boolean {
    return !!target && !!local && local.protocol === 1 && normalize(local.target?.backend_url ?? '') === normalize(target.backend_url) && normalize(local.backend_url) !== normalize(target.backend_url);
}

// The sidebar only needs to know whether to show “授权连接”. The device can
// answer this without looking up the user's binding on the platform.
export function useSidebarGatewayAuthorization(gatewayUrl: string, target?: GatewayEnvironment) {
    const userID = useCurrentUserStore(state => state.user?.userId);
    const enabled = !!userID && !!target;
    const probe = useQuery({
        queryKey: ['gateway', 'local-environment', gatewayUrl, userID, target?.backend_url],
        queryFn: async () => {
            const local = await fetchLocalGateway<EnvironmentState>(gatewayUrl, '/api/gateway/environment', {}, 3500);
            if (local.protocol !== 1 || !local.target?.backend_url || !local.backend_url) return false;
            const job = local.job;
            return environmentMismatch(target, local) || (job?.action === 'switch_environment'
                && job.status === 'running' && normalize(job.backend_url ?? '') === normalize(target?.backend_url ?? ''));
        },
        enabled,
        retry: false,
        staleTime: 30_000,
        refetchInterval: 30_000,
        refetchIntervalInBackground: false,
    });
    return enabled && probe.isSuccess && probe.data;
}

export function useGatewayEnvironment(enabled = true, onConnected?: () => void, onPermissionGranted?: () => void, fallbackVersion?: string) {
    const userID = useCurrentUserStore(state => state.user?.userId);
    const [versionConfig, setVersionConfig] = useState<GatewayConfigData>();
    const currentVersion = useRef(fallbackVersion); currentVersion.current = fallbackVersion;
    const [target, setTarget] = useState<GatewayEnvironment>();
    const [local, setLocal] = useState<EnvironmentState>();
    const [binding, setBinding] = useState<GatewayStatus>();
    const [error, setError] = useState('');
    const [submitting, setSubmitting] = useState(false);
    const [job, setJob] = useState<EnvironmentJob>();
    const [verified, setVerified] = useState(false);
    const [gatewayUrl, setGatewayUrl] = useState(() => resolveLocalGatewayUrl());
    const permission = useLoopbackPermission(gatewayUrl, onPermissionGranted);
    const blocked = needsBrowserPermission(permission);
    const observed = useRef('');
    const notified = useRef('');
    const generation = useRef(0);
    const callback = useRef(onConnected); callback.current = onConnected;
    const inFlight = useRef(false);
    useEffect(() => {
        const revision = ++generation.current;
        setVersionConfig(undefined); setTarget(undefined); setLocal(undefined); setBinding(undefined); setJob(undefined); setError(''); setVerified(false); setSubmitting(false);
        observed.current = ''; notified.current = ''; inFlight.current = false;
        if (!enabled || !userID) return;
        let disposed = false;
        let timer: ReturnType<typeof setTimeout>;
        let base: string;
        const poll = async () => {
            try {
                const state = await fetchLocalGateway<EnvironmentState>(base, '/api/gateway/environment', {}, 3500);
                if (disposed || revision !== generation.current) return;
                if (state.protocol !== 1 || !state.target?.backend_url || !state.backend_url) {
                    setLocal(undefined);
                    return;
                }
                const status = await request.get<GatewayStatus>('/api/execution/local-gateway/status', { skipErrorToast: true });
                if (disposed || revision !== generation.current) return;
                setLocal(state); setBinding(status.data);
                if (state.job?.action === 'switch_environment' && state.job && state.job.status === 'running' && state.job.backend_url === state.target.backend_url) observed.current ||= state.job.task_id;
                if (state.job && state.job.task_id === observed.current) {
                    setJob(state.job);
                    if (state.job.status === 'success' && state.backend_url === state.target.backend_url && (status.data.online && status.data.gateway_id === state.job.gateway_id)) {
                        setVerified(true);
                        if (notified.current !== state.job.task_id) {
                            notified.current = state.job.task_id;
                            window.dispatchEvent(new Event(LOCAL_GATEWAY_STATUS_REFRESH_EVENT));
                            callback.current?.();
                        }
                    }
                }
            } catch {
                if (!disposed) setLocal(undefined);
                // A restart temporarily removes the socket. Keep the observed job,
                // never infer mismatch or success from an inaccessible local service.
            } finally { if (!disposed) timer = setTimeout(poll, observed.current ? 1000 : 2000); }
        };
        void fetchGatewayConfig().then(config => {
            if (disposed) return;
            setVersionConfig(config);
            setTarget(config.environment);
            base = resolveLocalGatewayUrl(config.gateway_url);
            setGatewayUrl(base);
            if (config.environment) void poll();
        }).catch(() => {});
        return () => { disposed = true; clearTimeout(timer); };
    }, [enabled, userID]);
    const refreshConfig = async () => {
        const revision = generation.current;
        const config = await fetchGatewayConfig();
        if (revision === generation.current) setVersionConfig(config);
        return config;
    };
    const version = local?.gateway_version || fallbackVersion;
    const versionFailure = job?.status === 'failed' && job.error === '当前 Gateway 不兼容目标环境，请先更新本机服务';
    const upgradeRequired = version && versionConfig?.fatal_version
        ? compareGatewayVersions(version, versionConfig.fatal_version) <= 0 : !!versionFailure;
    const updateUnavailable = !!versionConfig?.fatal_version && (!versionConfig.latest_version || compareGatewayVersions(versionConfig.latest_version, versionConfig.fatal_version) <= 0);
    const clearFailure = () => { observed.current = ''; setJob(undefined); setError(''); };
    const canConnect = !blocked && !!target && !!local && !!binding && local.protocol === 1 && !!local.nonce
        && normalize(local.target?.backend_url ?? '') === normalize(target.backend_url);
    const connect = async () => {
        if (!canConnect || !target || !local || !binding || inFlight.current || job?.status === 'running') return;
        const revision = generation.current;
        inFlight.current = true; observed.current = ''; notified.current = ''; setJob(undefined); setSubmitting(true); setError(''); setVerified(false);
        try {
            const config = await refreshConfig();
            if (revision !== generation.current) return;
            if (normalize(config.environment?.backend_url ?? '') !== normalize(target.backend_url)) throw new Error('平台环境配置已变化，请重新打开连接窗口。');
            const version = local.gateway_version || currentVersion.current;
            if (version && config.fatal_version && compareGatewayVersions(version, config.fatal_version) <= 0) {
                throw new Error('当前 Gateway 不兼容目标环境，请先更新本机服务');
            }
            const { data } = await request.post<{ install_token: string; backend_url: string; gateway_id?: string }>('/api/execution/local-gateway/install-token?switch_environment=1', {}, { skipErrorToast: true });
            if (revision !== generation.current) return;
            if (normalize(data.backend_url ?? '') !== normalize(target.backend_url)) throw new Error('连接配置已变化，请重新打开弹窗进行授权。');
            const next = await fetchLocalGateway<EnvironmentJob>(gatewayUrl, '/api/gateway/environment', {
                method: 'POST', headers: { Authorization: `Bearer ${local.nonce}` },
                body: JSON.stringify({ action: 'switch_environment', backend: target.backend_url, token: data.install_token, gateway_id: data.gateway_id ?? '' }),
            }, 15000);
            if (revision !== generation.current) return;
            observed.current = next.task_id; setJob(next);
        } catch (e) { if (revision === generation.current) setError(e instanceof Error ? e.message : '连接未完成，请重试。'); }
        finally { if (revision === generation.current) { inFlight.current = false; setSubmitting(false); } }
    };
    return { permission, gatewayUrl, target, local, binding, version, versionConfig, refreshConfig, upgradeRequired, updateUnavailable, clearFailure, canConnect, mismatch: !blocked && environmentMismatch(target, local), job, verified, error, connect,
        busy: submitting || job?.status === 'running' || (job?.status === 'success' && !verified) };
}
