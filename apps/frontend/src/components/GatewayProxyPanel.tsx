import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeft, AlertTriangle, Settings2, SquareTerminal, Download, RefreshCw, ChevronRight, Info, CheckCircle2 } from 'lucide-react';
import { Badge, Button, Switch, notifications, showNotification } from '@gate/gate-ui';
import { useQueries, useQueryClient } from '@tanstack/react-query';
import { PopupMenu } from '@/ui/PopupMenu';
import { InlineLoading } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import {
    getGatewayUpgradeNotice,
    isGatewayVersionFatal,
    getGatewayProxyState,
    getInstalledGatewayTools,
    LOCAL_GATEWAY_STATUS_REFRESH_EVENT,
    resolveLocalGatewayUrl,
    useGatewayConfigQuery,
    useGatewayStatusQuery,
    useSetGatewayEnabledMutation,
    type GatewayConfigData,
    type GatewayProxyState,
} from '@/api/gatewayApi';
import { GatewayConnectionDialog, type GatewayConnectionDialogProps } from './gateway-connection/GatewayConnectionDialog';
import { needsBrowserPermission } from './gateway-connection/connectionState';
import { useSidebarGatewayAuthorization } from './gateway-connection/useGatewayEnvironment';
import { useLoopbackPermission } from './gateway-connection/useLoopbackPermission';
import { cliProviders, cliStatusQuery } from './gateway-connection/cliStatusQuery';
import { LocalGatewayError, type Capability } from '@/views/local-conversation/api';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { showErrorToast } from '@/utils/errorToast';

interface GatewaySetupModalProps {
    title?: string;
    initialView?: GatewayConnectionDialogProps['initialView'];
    open: boolean;
    config?: GatewayConfigData | null;
    onClose: () => void;
}

interface GatewayUpgradeModalProps {
    open: boolean;
    config?: GatewayConfigData | null;
    onClose: () => void;
}

const STATE_META: Record<GatewayProxyState, { label: string; dot: string; dotColor: string; description: string }> = {
    checking: {
        label: '检测中',
        dot: 'bg-[var(--app-warning,#f79009)]',
        dotColor: 'var(--app-warning,#f79009)',
        description: '正在检测本地代理',
    },
    unconfigured: {
        label: '未配置',
        dot: 'bg-[var(--color-function-hot,#F7594B)]',
        dotColor: 'var(--color-function-hot,#F7594B)',
        description: '点击进行配置',
    },
    connected: {
        label: '已连接',
        dot: 'bg-[var(--color-function-success,#2BC235)]',
        dotColor: 'var(--color-function-success,#2BC235)',
        description: '本地代理可用',
    },
    interrupted: {
        label: '已中断',
        dot: 'bg-[var(--color-text-text-error,#F7594B)]',
        dotColor: 'var(--color-text-text-error,#F7594B)',
        description: '点击重新连接',
    },
};

const AUTO_SETUP_PROMPT_SESSION_KEY = 'codriver:gateway-setup-auto-prompted';
const AUTO_GATEWAY_INSTALL_SESSION_KEY = 'codriver:gateway-auto-install-attempted';
const AUTO_GATEWAY_INSTALL_MESSAGE_KEY = 'codriver:gateway-auto-install';
const AUTO_GATEWAY_INSTALL_CONFIRM_RETRIES = 8;
const AUTO_GATEWAY_INSTALL_CONFIRM_INTERVAL_MS = 5000;


function useGatewayProxyModel() {
    const configQuery = useGatewayConfigQuery();
    const gatewayUrl = resolveLocalGatewayUrl(configQuery.data?.gateway_url);
    const statusQuery = useGatewayStatusQuery(gatewayUrl);
    const permission = useLoopbackPermission(gatewayUrl, () => { void statusQuery.refetch(); });
    const blocked = needsBrowserPermission(permission);
    // A retry with no cached status goes back to pending. Keep the environment
    // probe mounted until a successful status check confirms the connection.
    const statusUnavailable = statusQuery.isError || (statusQuery.isPending && statusQuery.isFetched);
    const needsEnvironmentSwitch = useSidebarGatewayAuthorization(gatewayUrl,
        statusUnavailable && !blocked ? configQuery.data?.environment : undefined);
    const setEnabled = useSetGatewayEnabledMutation(gatewayUrl);
    // Failed queries return to pending during refetch. Only the first check
    // should replace the configuration UI; background polls keep it mounted.
    const checking = statusQuery.isFetching && !statusQuery.isFetched;
    const proxyState = getGatewayProxyState(statusQuery.data, {
        checking: checking && !blocked,
        unavailable: blocked || statusQuery.isError,
    });
    const fatal = !statusQuery.isError && isGatewayVersionFatal(statusQuery.data);
    const upgradeNotice = useMemo(() => blocked || statusQuery.isError ? null : getGatewayUpgradeNotice(statusQuery.data), [blocked, statusQuery.data, statusQuery.isError]);
    const meta = blocked ? { ...STATE_META.unconfigured, label: '浏览器权限未开启', description: '请开启「设备上的应用」权限' } : needsEnvironmentSwitch ? { ...STATE_META.unconfigured, label: '待授权连接', description: 'Codrive CLI 已启动，请授权 Codrive 使用本机工具。' } : fatal ? { ...STATE_META[proxyState], label: '需要更新', description: '当前版本已不受支持，请更新 Gateway' } : upgradeNotice ? { ...STATE_META[proxyState], label: '建议更新' } : STATE_META[proxyState];
    const installedTools = useMemo(() => getInstalledGatewayTools(statusQuery.data), [statusQuery.data]);
    const connected = proxyState === 'connected';
    const description = meta.description;
    const statusDotColor = upgradeNotice ? 'var(--app-warning)' : meta.dotColor;
    const statusDot = upgradeNotice ? 'bg-[var(--app-warning)]' : meta.dot;
    const gatewayVersion = statusQuery.data?.gateway_version?.trim() ?? '';

    async function toggle(setSetupOpen: (open: boolean) => void) {
        if (proxyState === 'checking') return;
        if (proxyState === 'unconfigured') {
            setSetupOpen(true);
            return;
        }
        try {
            const nextEnabled = proxyState !== 'connected';
            await setEnabled.mutateAsync(nextEnabled);
            await statusQuery.refetch();
            showNotification({ type: 'success', message: nextEnabled ? '代理已连接' : '代理已关闭' });
        } catch (error) {
            if (proxyState !== 'connected') setSetupOpen(true);
            showErrorToast(error, '代理状态切换失败');
        }
    }

    return {
        checking,
        connected,
        blocked,
        needsEnvironmentSwitch,
        config: configQuery.data,
        description,
        gatewayUrl,
        gatewayVersion,
        installedTools,
        meta,
        proxyState,
        setEnabled,
        statusDot,
        statusDotColor,
        statusQuery,
        toggle,
        upgradeNotice,
    };
}

type GatewayProxyModel = ReturnType<typeof useGatewayProxyModel>;

function hasAutoPromptedGatewaySetup() {
    if (typeof window === 'undefined') return false;
    try {
        return window.sessionStorage.getItem(AUTO_SETUP_PROMPT_SESSION_KEY) === '1';
    } catch {
        return false;
    }
}

function markAutoPromptedGatewaySetup() {
    if (typeof window === 'undefined') return;
    try {
        window.sessionStorage.setItem(AUTO_SETUP_PROMPT_SESSION_KEY, '1');
    } catch {
        /* sessionStorage may be unavailable in restricted contexts. */
    }
}

function hasAutoAttemptedGatewayInstall() {
    if (typeof window === 'undefined') return false;
    try {
        return window.sessionStorage.getItem(AUTO_GATEWAY_INSTALL_SESSION_KEY) === '1';
    } catch {
        return false;
    }
}

function markAutoAttemptedGatewayInstall() {
    if (typeof window === 'undefined') return;
    try {
        window.sessionStorage.setItem(AUTO_GATEWAY_INSTALL_SESSION_KEY, '1');
    } catch {
        /* sessionStorage may be unavailable in restricted contexts. */
    }
}

function getDesktopGatewayInstaller() {
    if (typeof window === 'undefined') return null;
    const desktop = window.aicpDesktop;
    if (desktop?.isDesktop !== true || typeof desktop.installGateway !== 'function') return null;
    return desktop.installGateway;
}

function notifyLocalGatewayStatusRefresh() {
    if (typeof window === 'undefined') return;
    window.dispatchEvent(new Event(LOCAL_GATEWAY_STATUS_REFRESH_EVENT));
}

function delay(ms: number) {
    return new Promise((resolve) => window.setTimeout(resolve, ms));
}

function useDesktopGatewayAutoInstall({
    autoOpenSetup,
    checking,
    proxyState,
    statusQuery,
    setEnabled,
}: {
    autoOpenSetup: boolean;
} & Pick<GatewayProxyModel, 'checking' | 'proxyState' | 'statusQuery' | 'setEnabled'>) {
    const installingRef = useRef(false);
    const completedByStatusRef = useRef(false);

    async function waitForReachableStatus() {
        for (let i = 0; i < AUTO_GATEWAY_INSTALL_CONFIRM_RETRIES; i++) {
            const result = await statusQuery.refetch();
            if (result.data) return true;
            if (i < AUTO_GATEWAY_INSTALL_CONFIRM_RETRIES - 1) {
                await delay(AUTO_GATEWAY_INSTALL_CONFIRM_INTERVAL_MS);
            }
        }
        return false;
    }

    async function waitForConnectedStatus() {
        for (let i = 0; i < AUTO_GATEWAY_INSTALL_CONFIRM_RETRIES; i++) {
            const result = await statusQuery.refetch();
            if (getGatewayProxyState(result.data) === 'connected') return true;
            if (i < AUTO_GATEWAY_INSTALL_CONFIRM_RETRIES - 1) {
                await delay(AUTO_GATEWAY_INSTALL_CONFIRM_INTERVAL_MS);
            }
        }
        return false;
    }

    useEffect(() => {
        if (!installingRef.current || proxyState !== 'connected') return;
        completedByStatusRef.current = true;
        installingRef.current = false;
        notifyLocalGatewayStatusRefresh();
        notifications.update({
            id: AUTO_GATEWAY_INSTALL_MESSAGE_KEY,
            type: 'success',
            message: '本地代理已自动配置',
            autoClose: 3000,
        });
    }, [proxyState]);

    useEffect(() => {
        const installGateway = getDesktopGatewayInstaller();
        if (
            !autoOpenSetup ||
            !installGateway ||
            checking ||
            proxyState !== 'unconfigured' ||
            installingRef.current ||
            hasAutoAttemptedGatewayInstall()
        ) {
            return;
        }

        installingRef.current = true;
        completedByStatusRef.current = false;
        markAutoAttemptedGatewayInstall();
        notifications.show({
            id: AUTO_GATEWAY_INSTALL_MESSAGE_KEY,
            type: 'pending',
            message: '正在自动配置本地代理...',
            autoClose: false,
            withCloseButton: false,
        });

        void installGateway()
            .then(async (result) => {
                if (completedByStatusRef.current) return;
                if (!result?.ok) {
                    console.warn('[gateway] backend install command failed', result);
                    throw new Error(result?.message || result?.stderr || '本地代理自动配置失败');
                }
                console.info('[gateway] backend install command completed', result);
                notifications.update({
                    id: AUTO_GATEWAY_INSTALL_MESSAGE_KEY,
                    type: 'pending',
                    message: '本地代理已安装，正在等待连接...',
                    autoClose: false,
                    withCloseButton: false,
                });
                const reachable = await waitForReachableStatus();
                if (!reachable) {
                    console.warn('[gateway] backend install command completed but local gateway is not reachable');
                    throw new Error('本地代理自动配置后未能启动，请点击左下角代理配置查看安装命令并手动处理');
                }
                try {
                    await setEnabled.mutateAsync(true);
                } catch (error) {
                    console.warn('[gateway] failed to enable local gateway after install', error);
                    const result = await statusQuery.refetch();
                    if (getGatewayProxyState(result.data) !== 'connected') {
                        throw error instanceof Error ? error : new Error('本地代理启动后开启失败');
                    }
                }
                const connected = await waitForConnectedStatus();
                if (!connected) {
                    console.warn('[gateway] backend install command completed but local gateway is not connected');
                    throw new Error('本地代理自动配置后仍未连接，请点击左下角代理配置查看安装命令并手动处理');
                }
                notifyLocalGatewayStatusRefresh();
                notifications.update({
                    id: AUTO_GATEWAY_INSTALL_MESSAGE_KEY,
                    type: 'success',
                    message: '本地代理已自动配置',
                    autoClose: 3000,
                });
            })
            .catch((error) => {
                if (completedByStatusRef.current) return;
                console.warn('[gateway] auto install failed', error);
                notifications.update({
                    id: AUTO_GATEWAY_INSTALL_MESSAGE_KEY,
                    type: 'error',
                    message: error instanceof Error ? error.message : '本地代理自动配置失败，可点击左下角代理配置查看安装命令',
                    autoClose: 5000,
                });
            })
            .finally(() => {
                if (!completedByStatusRef.current) {
                    installingRef.current = false;
                }
            });
    }, [autoOpenSetup, checking, proxyState, setEnabled, statusQuery]);
}

/** Every setup entry uses the shared connection flow. */
export function GatewaySetupModal({ open, onClose, initialView = 'setup' }: GatewaySetupModalProps) {
    const userID = useCurrentUserStore(state => state.user?.userId);
    return open ? <MenuConnectionDialog key={userID ?? 'anonymous'} onClose={onClose} initialView={initialView} /> : null;
}

const cliNames = { codex: 'Codex CLI', cursor: 'Cursor CLI', claude: 'Claude Code CLI' };

function MenuConnectionDialog({ onClose, initialView }: Pick<GatewaySetupModalProps, 'onClose' | 'initialView'>) {
    const model = useGatewayProxyModel();
    const queryClient = useQueryClient();
    const userID = useCurrentUserStore(state => state.user?.userId);
    const [manualChecking, setManualChecking] = useState(false);
    const [cliCapabilities, setCliCapabilities] = useState<Pick<Capability, 'provider' | 'installed' | 'authentication'>[]>([]);
    const [checkingAuth, setCheckingAuth] = useState(false);
    const [authCheckError, setAuthCheckError] = useState('');
    const authRevision = useRef(0);
    const mounted = useRef(false);
    const [pendingProviders, setPendingProviders] = useState<string[]>([]);
    const [providerErrors, setProviderErrors] = useState<Record<string,string>>({});
    const checkAuthentication = async () => {
        const revision = ++authRevision.current;
        const current = () => mounted.current && revision === authRevision.current;
        const providers = [...cliProviders];
        setCheckingAuth(true); setAuthCheckError(''); setProviderErrors({}); setPendingProviders(providers);
        await Promise.all(providers.map(async provider => {
            try {
                const result = await queryClient.fetchQuery({ ...cliStatusQuery(provider, model.gatewayUrl, userID), staleTime: 0 });
                if (current()) setCliCapabilities(previous => [...previous.filter(item => item.provider !== provider), result]);
            } catch (error) {
                if (!current()) return;
                const message = error instanceof LocalGatewayError && error.status === 404 ? '请更新 Gateway 后检测' : '检测失败，请重试';
                setProviderErrors(previous => ({ ...previous, [provider]: message }));
                setAuthCheckError('部分工具未能完成检测，请查看列表。');
            } finally {
                if (current()) setPendingProviders(previous => previous.filter(item => item !== provider));
            }
        }));
        if (current()) setCheckingAuth(false);
    };
    const refetch = useRef(model.statusQuery.refetch);
    refetch.current = model.statusQuery.refetch;
    useEffect(() => {
        mounted.current = true;
        void refetch.current({ cancelRefetch: false });
        return () => { mounted.current = false; authRevision.current++; };
    }, []);
    const authEnabled = !model.statusQuery.isError && !!model.statusQuery.data?.enabled;
    useEffect(() => {
        if (authEnabled) void checkAuthentication();
        else { authRevision.current++; setCliCapabilities([]); setAuthCheckError(''); setCheckingAuth(false); }
    }, [authEnabled]);
    return <GatewayConnectionDialog open entry="menu" onClose={onClose} initialView={initialView}
        checked={!model.checking} localStatus={model.statusQuery.isError ? undefined : model.statusQuery.data}
        knownInstalled={!!model.statusQuery.data} localOnline={!model.statusQuery.isError && !!model.statusQuery.data}
        checking={manualChecking || model.setEnabled.isPending}
        pendingProviders={pendingProviders} providerErrors={providerErrors} cliCapabilities={cliCapabilities} checkingTools={checkingAuth} authCheckError={authCheckError}
        onRecheck={() => {
            setManualChecking(true);
            return Promise.all([model.statusQuery.refetch({ cancelRefetch: false }), ...(authEnabled ? [checkAuthentication()] : [])]).finally(() => { if (mounted.current) setManualChecking(false); });
        }}
        onEnable={() => { void model.toggle(() => {}); }} />;
}

export function GatewayUpgradeModal({ open, onClose }: GatewayUpgradeModalProps) {
    return <GatewaySetupModal open={open} onClose={onClose} initialView="update" />;
}

export function GatewayProxyPanel({
    flat = false,
    autoOpenSetup = false,
}: {
    flat?: boolean;
    autoOpenSetup?: boolean;
}) {
    const [setupOpen, setSetupOpen] = useState(false);
    const [upgradeOpen, setUpgradeOpen] = useState(false);
    const [more, setMore] = useState(false);
    const [rechecking, setRechecking] = useState(false);
    const [recheckResult, setRecheckResult] = useState<{ ok: boolean; message: string; time: string }>();
    const recheckPending = useRef(false);
    const panelMounted = useRef(true);
    useEffect(() => { panelMounted.current = true; return () => { panelMounted.current = false; }; }, []);
    const [setupView, setSetupView] = useState<GatewayConnectionDialogProps['initialView']>('setup');
    const autoPromptedRef = useRef(false);
    const {
        checking,
        connected,
        blocked,
        needsEnvironmentSwitch,
        config,
        description,
        gatewayVersion,
        gatewayUrl,
        installedTools,
        meta,
        setEnabled,
        statusDot,
        proxyState,
        toggle,
        upgradeNotice,
        statusQuery,
    } = useGatewayProxyModel();

    const userID = useCurrentUserStore(state => state.user?.userId);
    const missingProviders = cliProviders.filter(provider => !installedTools.some(tool => tool.key === provider + '-cli'));
    const cliQueries = useQueries({ queries: missingProviders.map(provider => ({
        ...cliStatusQuery(provider, gatewayUrl, userID),
        enabled: connected,
        staleTime: 60_000,
        refetchOnWindowFocus: false,
    })) });
    const toolRows = [
        ...installedTools.map(tool => ({ key: tool.key, label: tool.mode === 'cli' ? tool.displayName + ' CLI' : tool.displayName })),
        ...missingProviders.flatMap((provider, index) => cliQueries[index].data?.installed
            ? [{ key: provider + '-cli', label: cliNames[provider] }] : []),
    ];

    const recheckConnection = async () => {
        if (recheckPending.current) return;
        recheckPending.current = true;
        setRechecking(true); setRecheckResult(undefined);
        try {
            const result = await statusQuery.refetch({ cancelRefetch: false });
            if (!panelMounted.current) return;
            const status = result.isError ? undefined : result.data;
            const usable = !!status?.enabled && !isGatewayVersionFatal(status);
            const message = !status ? '暂未连接本机服务，请检查服务是否启动及浏览器的本地网络权限。'
                : isGatewayVersionFatal(status) ? '当前 Gateway 版本需要更新，请先更新后重试。'
                : !status.enabled ? '本机服务已启动，工具连接尚未开启。'
                : `本机连接正常。`;
            setRecheckResult({ ok: usable, message, time: new Date().toLocaleTimeString('zh-CN', { hour12: false }) });
        } catch {
            if (panelMounted.current) setRecheckResult({ ok: false, message: '检测失败，请检查连接后重试。', time: new Date().toLocaleTimeString('zh-CN', { hour12: false }) });
        } finally {
            recheckPending.current = false;
            if (panelMounted.current) setRechecking(false);
        }
    };

    useDesktopGatewayAutoInstall({
        autoOpenSetup: autoOpenSetup && !blocked && !needsEnvironmentSwitch,
        checking,
        proxyState,
        statusQuery,
        setEnabled,
    });

    useEffect(() => {
        if (!autoOpenSetup || autoPromptedRef.current || checking) return;
        if (hasAutoPromptedGatewaySetup()) {
            autoPromptedRef.current = true;
            return;
        }
        if (proxyState === 'unconfigured') {
            autoPromptedRef.current = true;
            if (window.aicpDesktop?.isDesktop === true) return;
            markAutoPromptedGatewaySetup();
            setSetupOpen(true);
            return;
        }
        if (upgradeNotice) {
            autoPromptedRef.current = true;
            setUpgradeOpen(true);
        }
    }, [autoOpenSetup, checking, proxyState, upgradeNotice]);


    return (
        <>
            <div className={flat ? 'gateway-menu' : 'gateway-menu px-3 py-2.5'}>
                <div className="gateway-menu-heading">
                    {more && <button aria-label="返回连接状态" onClick={() => setMore(false)}><ArrowLeft size={16} /></button>}
                    <strong>{more ? '连接管理' : '本机连接'}</strong>
                </div>
                {more ? <div className="gateway-menu-more">
                    {([
                        { view: 'service', label: '服务管理', icon: Settings2 },
                        { view: 'commands', label: '常用命令', icon: SquareTerminal },
                        { view: 'update', label: '更新 Codrive CLI', icon: Download },
                    ] as const).map(({ view, label, icon: Icon }) => <button className="gateway-menu-action" key={view} onClick={() => { setSetupView(view); setSetupOpen(true); }}><Icon size={16} aria-hidden="true" /><span>{label}</span><ChevronRight className="gateway-menu-action-arrow" size={14} aria-hidden="true" /></button>)}
                    <div className="gateway-menu-divider" role="separator" />
                    <button className="gateway-menu-action" disabled={rechecking} aria-label={rechecking ? '检测中…' : '重新检测'} aria-busy={rechecking} onClick={() => void recheckConnection()}>{rechecking ? <InlineLoading size={16} /> : <RefreshCw size={16} aria-hidden="true" />}<span>{rechecking ? '检测中…' : '重新检测'}</span></button>
                    {(rechecking || recheckResult) && <div className="gateway-menu-feedback" role="status" aria-live="polite" aria-atomic="true">
                        {rechecking ? <span>正在检查本机服务和工具，请稍候…</span> : <>{recheckResult!.ok ? <CheckCircle2 size={14} aria-hidden="true" /> : <AlertTriangle size={14} aria-hidden="true" />}<div><strong>检测完成 · {recheckResult!.time}</strong><p>{recheckResult!.message}</p></div></>}
                    </div>}
                    <details><summary className="gateway-menu-details"><Info size={14} aria-hidden="true" /><span>连接详情</span><ChevronRight size={12} aria-hidden="true" /></summary><p>本机地址：{gatewayUrl}</p><p>菜单开关仅控制工具连接，不影响执行页的账号绑定。</p></details>
                </div> : <>
                    <div className="gateway-menu-status"><span className={`size-1.5 shrink-0 rounded-full ${statusDot}`} />{checking ? <InlineLoading size={12} /> : null}<span>{meta.label}</span><Switch aria-label="启用本地代理" checked={connected} loading={checking || setEnabled.isPending} onChange={() => void toggle(setSetupOpen)} /></div>
                    {!connected && <p>{description}</p>}
                    {gatewayVersion && <p className="gateway-menu-version">当前版本 {gatewayVersion}{upgradeNotice && statusQuery.data?.latest_version ? ` · 最新版本 ${statusQuery.data.latest_version}` : ''}</p>}
                    <a className="gateway-menu-address" href={gatewayUrl} target="_blank" rel="noopener noreferrer" aria-label={`本机服务地址：${gatewayUrl}`}>{gatewayUrl}</a>
                    {upgradeNotice && <div className="gateway-menu-upgrade" role="status"><AlertTriangle size={14} /><span>{upgradeNotice}</span></div>}
                    {connected && <div className="gateway-menu-tools">{toolRows.length ? toolRows.map(tool => <div key={tool.key}><span className={`size-1.5 shrink-0 rounded-full ${statusDot}`} /><span>{tool.label}</span></div>) : <p>未检测到已安装工具</p>}</div>}
                    <div className="gateway-menu-footer">
                        <Button type="primary" size="sm" fullWidth disabled={checking} onClick={() => {
                            if (upgradeNotice) setUpgradeOpen(true);
                            else { setSetupView('setup'); setSetupOpen(true); }
                        }}>{upgradeNotice ? '更新 Codrive CLI' : needsEnvironmentSwitch ? '授权连接' : connected ? '查看配置' : proxyState === 'interrupted' ? '恢复连接' : '配置连接'}</Button>
                        <Button type="primary" size="sm" className="gateway-menu-manage" aria-label="连接管理" title="连接管理" onClick={() => setMore(true)}><Settings2 size={16} aria-hidden="true" /></Button>
                    </div>
                </>}
            </div>
            <GatewaySetupModal
                open={setupOpen}
                initialView={setupView}
                config={config}
                onClose={() => setSetupOpen(false)}
            />
            <GatewayUpgradeModal
                open={upgradeOpen}
                config={config}
                onClose={() => {
                    setUpgradeOpen(false);
                    void statusQuery.refetch();
                }}
            />
        </>
    );
}


export function GatewayProxyCollapsedButton({ autoOpenSetup = false }: { autoOpenSetup?: boolean }) {
    const model = useGatewayProxyModel();
    const [setupOpen, setSetupOpen] = useState(false);
    const [upgradeOpen, setUpgradeOpen] = useState(false);
    const autoPromptedRef = useRef(false);

    useDesktopGatewayAutoInstall({
        autoOpenSetup: autoOpenSetup && !model.blocked && !model.needsEnvironmentSwitch,
        checking: model.checking,
        proxyState: model.proxyState,
        statusQuery: model.statusQuery,
        setEnabled: model.setEnabled,
    });

    useEffect(() => {
        if (!autoOpenSetup || autoPromptedRef.current || model.checking) return;
        if (hasAutoPromptedGatewaySetup()) {
            autoPromptedRef.current = true;
            return;
        }
        if (model.proxyState === 'unconfigured') {
            autoPromptedRef.current = true;
            if (window.aicpDesktop?.isDesktop === true) return;
            markAutoPromptedGatewaySetup();
            setSetupOpen(true);
            return;
        }
        if (model.upgradeNotice) {
            autoPromptedRef.current = true;
            setUpgradeOpen(true);
        }
    }, [autoOpenSetup, model.checking, model.proxyState, model.upgradeNotice]);


    return (
        <>
            <PopupMenu>
                <PopupMenu.Trigger>
                    <button
                        type="button"
                        className="relative flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,var(--app-surface-alt))] text-[var(--color-text-text-primary,var(--app-text))] transition-colors hover:bg-[var(--app-border)]"
                        title={`代理配置：${model.meta.label}`}
                        aria-label={`代理配置：${model.meta.label}`}
                    >
                        <GatewayStatusLinkIcon />
                        <Badge
                            label=""
                            type="icon-dot"
                            className="absolute right-0 top-0"
                            style={{
                                '--gui-badge-base-dot-h': '8px',
                                '--gui-badge-base-r': '999px',
                                '--gui-badge-icon-dot-bg': model.statusDotColor,
                                '--gui-badge-icon-dot-border-c': 'var(--color-layer-1,#fff)',
                                '--gui-badge-icon-dot-x-offset': '0px',
                                '--gui-badge-icon-dot-y-offset': '0px',
                            }}
                        />
                    </button>
                </PopupMenu.Trigger>
                <PopupMenu.Content
                    side="top"
                    align="start"
                    sideOffset={8}
                    aria-label="代理状态"
                    classNames={{ content: 'sidebar-submenu sidebar-proxy-menu' }}
                    styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.globalNavigation } }}
                    popupRender={() => <GatewayProxyPanel flat />}
                />
            </PopupMenu>
            <GatewaySetupModal
                open={setupOpen}
                config={model.config}
                onClose={() => setSetupOpen(false)}
            />
            <GatewayUpgradeModal
                open={upgradeOpen}
                config={model.config}
                onClose={() => {
                    setUpgradeOpen(false);
                    void model.statusQuery.refetch();
                }}
            />
        </>
    );
}
function GatewayStatusLinkIcon() {
    return (
        <span
            aria-hidden
            className="relative flex size-4 items-center justify-center overflow-hidden"
            data-node-id="I3464:417340;242:21999"
        >
            <svg className="h-[15px] w-[5.867px] shrink-0 rotate-45" viewBox="0 0 5.86719 15" fill="none" aria-hidden>
                <path fillRule="evenodd" clipRule="evenodd" d="M3.5332 1.29427C4.86573 1.57107 5.86719 2.75211 5.86719 4.16667V6.5C5.86719 6.83137 5.5983 7.10026 5.26693 7.10026H3.5332V7.89974H5.26693C5.5983 7.89974 5.86719 8.16863 5.86719 8.5V10.8333C5.86719 12.2478 4.86567 13.4282 3.5332 13.7051V15H2.33333V13.7044C1.00124 13.4273 0 12.2476 0 10.8333V8.5C0 8.16863 0.26889 7.89974 0.60026 7.89974H2.33333V7.10026H0.60026C0.26889 7.10026 0 6.83137 0 6.5V4.16667C0 2.75237 1.00118 1.57201 2.33333 1.29492V0H3.5332V1.29427ZM1.20052 10.8333C1.20052 11.7906 1.9763 12.5664 2.93359 12.5664C3.89089 12.5664 4.66667 11.7906 4.66667 10.8333V9.10026H1.20052V10.8333ZM2.93359 2.43359C1.9763 2.43359 1.20052 3.20937 1.20052 4.16667V5.89974H4.66667V4.16667C4.66667 3.20937 3.89089 2.43359 2.93359 2.43359Z" fill="currentColor" />
            </svg>
        </span>
    );
}
