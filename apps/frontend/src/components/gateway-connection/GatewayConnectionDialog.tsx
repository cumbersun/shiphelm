import { useGatewayDialogCount } from './gatewayDialogVisibility';
import { useConnectionPolling } from './useConnectionPolling';
import { useGatewayEnvironment } from './useGatewayEnvironment';
import { GatewayEnvironmentConnection } from './GatewayEnvironmentConnection';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useQueries } from '@tanstack/react-query';
import { cliProviders, cliStatusQuery } from './cliStatusQuery';
import { Button, Tooltip } from '@/ui/compat';
import { RotateCw, Power, Info } from 'lucide-react';
import { IconCheck as Check, IconCircleCheck, IconCircleMinus, IconUserCheck, IconUser, IconHelp, IconRefresh, IconArrowLeft } from '@/ui/icons';
import { Dialog, InlineLoading } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { resolveLocalGatewayUrl, getInstalledGatewayTools, compareGatewayVersions, getGatewayUpgradeNotice, isGatewayVersionFatal } from '@/api/gatewayApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { canCheckGatewayEnvironment, needsBrowserPermission, connectionStage, gatewayToolReadinessMessage, type ConnectionSnapshot } from './connectionState';
import { GatewayCommand, GatewayCommandReference, GeneratedGatewayCommand } from './GatewayCommand';
import { GatewayDeviceList } from './GatewayDeviceList';
import browserDevicePermission from '@/assets/browser-device-permission.jpg';
import './gatewayConnection.css';
import { useGatewayMaintenance } from './useGatewayMaintenance';
import { MaintenanceProgress } from './MaintenanceControls';
import { ProviderSetupGuide, ProviderInstallHelp } from './GatewaySetupGuide';
import { ProviderSetupPanel } from './ProviderSetupPanel';
import { LocalGatewayError, type Capability } from '@/views/local-conversation/api';
import { supportsProviderSetup } from '@/views/local-conversation/readiness';

const statusIcons = {
    installed: IconCircleCheck,
    missing: IconCircleMinus,
    authenticated: IconUserCheck,
    loginRequired: IconUser,
};

function ToolStatus({ state, label }: { state: keyof typeof statusIcons; label: string }) {
    const Icon = statusIcons[state];
    return <span className="gateway-tool-icon" data-state={state}>
        <Icon size={18} aria-hidden="true" /><span>{label}</span>
    </span>;
}

export interface GatewayConnectionDialogProps extends ConnectionSnapshot {
    open: boolean;
    onClose: () => void;
    checking?: boolean;
    checkingTools?: boolean;
    workflowTools?: boolean;
    cliCapabilities?: Pick<Capability, 'provider' | 'installed' | 'authentication'>[];
    pendingProviders?: string[];
    providerErrors?: Record<string,string>;
    authCheckError?: string;
    checkMessage?: string;
    provider?: string;
    onRecheck: () => void | Promise<unknown>;
    onCheckTools?: () => void | Promise<unknown>;
    onEnable?: () => void;
    initialView?: 'setup' | 'update' | 'service' | 'commands' | 'devices';
}

function toolDetectionDescription(props: GatewayConnectionDialogProps) {
    if (props.entry === 'menu') return '以下是 ShipHelm Gateway 检测到的 AI 工具，请查看常用工具是否已安装并登录。';
    if (!props.workflowTools) return '选择你要使用的 AI 工具，完成安装并登录后，ShipHelm 就能用它执行任务。点击「如何安装」查看操作方法，完成后点击「重新检测」。';

    const provider = props.provider ?? 'codex';
    const name = provider === 'claude' ? 'Claude Code' : provider === 'cursor' ? 'Cursor' : 'Codex';
    const tool = <strong className="gateway-cli-name">{name} CLI</strong>;
    const current = <>Workflow 当前使用的是 {tool}</>;
    const result = props.cliCapabilities?.find(item => item.provider === provider);
    if (props.pendingProviders?.includes(provider) ?? props.checkingTools) return <>{current}，正在检测安装和登录状态。</>;
    if (!result || props.providerErrors?.[provider] || result.authentication?.error_code) return <>{current}，暂时无法确认状态，请重新检测。</>;

    const state = result.authentication?.state;
    const missing = !result.installed || state === 'not_installed';
    if (missing || state === 'login_required' || state === 'expired') {
        const guidance = missing ? '未安装，请先安装并登录' : state === 'expired' ? '登录已过期，请重新登录' : '未登录，请先登录';
        return <>Workflow 需要使用CLI 工具执行任务。检测到 {tool} {guidance}，或切换其他 CLI 工具。</>;
    }
    switch (state) {
        case 'authenticated': return <>{current}，本地已正常安装并登录。</>;
        case 'not_required': return <>{current}，本地已安装，无需登录。</>;
        default: return <>{current}，本地已安装，登录状态待确认，请重新检测。</>;
    }
}

export function GatewayConnectionDialog(props: GatewayConnectionDialogProps) {
    const userID = useCurrentUserStore(state => state.user?.userId);
    return <Dialog open={props.open} onOpenChange={open => { if (!open) props.onClose(); }}>
        {props.open && <ConnectionContent key={`${userID ?? 'anonymous'}:${props.entry}`} {...props} />}
    </Dialog>;
}

export function WorkflowConnectionDialog(props: GatewayConnectionDialogProps) {
    const userID = useCurrentUserStore(state => state.user?.userId);
    const url = resolveLocalGatewayUrl();
    const queries = useQueries({ queries: cliProviders.map(id => ({
        ...cliStatusQuery(id, url, userID), enabled: false,
    })) });
    const errors = Object.fromEntries(queries.flatMap((query, index) => query.isError
        ? [[cliProviders[index], query.error instanceof LocalGatewayError && query.error.status === 404 ? '请更新 ShipHelm Gateway 后检测' : '检测失败，请重试']]
        : []));
    return <GatewayConnectionDialog {...props} workflowTools
        cliCapabilities={queries.flatMap(query => query.data ? [query.data] : [])}
        pendingProviders={cliProviders.filter((_, index) => queries[index].isFetching)}
        providerErrors={errors}
        checkingTools={props.checkingTools || queries.some(query => query.isFetching)}
        onCheckTools={() => Promise.all([props.onCheckTools?.(), ...queries.map(query => query.refetch({ cancelRefetch: false }))])} />;
}

function ConnectionContent(props: GatewayConnectionDialogProps) {
    useLayoutEffect(() => {
        useGatewayDialogCount.setState(count => count + 1);
        return () => useGatewayDialogCount.setState(count => count - 1);
    }, []);
    const { entry, gateway, localStatus, onClose, onRecheck, onCheckTools, checking, checkingTools, checkMessage, provider = 'codex' } = props;
    const compactToolList = entry === 'menu' || !!props.workflowTools;
    const managedSetup = entry === 'execution' && supportsProviderSetup(gateway, provider);
    const [refreshingAfterAuthorization, setRefreshingAfterAuthorization] = useState(false);
    const environmentConnection = useGatewayEnvironment(true, () => {
        setRefreshingAfterAuthorization(true);
        Promise.resolve().then(onRecheck).finally(() => setRefreshingAfterAuthorization(false)).catch(() => {});
    }, () => {
        if (view === 'setup') runCheck();
    }, localStatus?.gateway_version);
    const { permission } = environmentConnection;
    const blocked = needsBrowserPermission(permission);
    const canCheckEnvironment = canCheckGatewayEnvironment(localStatus, props.localOnline, permission, !!environmentConnection.local);
    const maintenance = useGatewayMaintenance(localStatus?.maintenance_protocol === 1, onRecheck);
    const modern = localStatus?.maintenance_protocol === 1 || !!maintenance.state;
    const [desktopBusy, setDesktopBusy] = useState(false);
    const [desktopError, setDesktopError] = useState('');
    const desktopInstall = window.aicpDesktop?.installGateway;
    const installFromDesktop = async () => { setDesktopBusy(true); setDesktopError(''); try { const result = await desktopInstall?.(); if (!result?.ok) throw new Error(result?.message || '连接未完成，请重试'); onRecheck(); } catch (e) { setDesktopError(e instanceof Error ? e.message : '连接未完成'); } finally { setDesktopBusy(false); } };
    const account = useCurrentUserStore(state => state.user?.username);
    const [requestedView, setView] = useState(props.initialView ?? 'setup');
    const view = blocked && requestedView !== 'commands' && requestedView !== 'devices' ? 'setup' : requestedView;
    const [installHelpOpen, setInstallHelpOpen] = useState(false);
    const [environmentUpdate, setEnvironmentUpdate] = useState(false);
    const [resumeEnvironment, setResumeEnvironment] = useState(false);
    const observedVersion = environmentConnection.local?.gateway_version || localStatus?.gateway_version;
    const preserveEnvironment = environmentUpdate || environmentConnection.mismatch;
    const [legacyBinding, setLegacyBinding] = useState(false);
    const [replaceBinding, setReplaceBinding] = useState(false);
    const [confirmed, setConfirmed] = useState(false);
    const [bindingStart, setBindingStart] = useState<string>();
    const [targetVersion, setTargetVersion] = useState('');
    const updateFromVersion = useRef<string>();
    const [configError, setConfigError] = useState(false);
    const [configPending, setConfigPending] = useState(false);
    const [configRefreshed, setConfigRefreshed] = useState(false);
    const configRequest = useRef(0);
    const commandConfigRequest = useRef(0);
    useEffect(() => () => { configRequest.current++; }, []);
    const refreshConnection = () => {
        const id = ++configRequest.current;
        setConfigPending(true);
        const config = environmentConnection.refreshConfig().then(value => {
            if (id !== configRequest.current) return;
            const version = value.latest_version?.replace(/^v/, '') ?? '';
            setConfigError(!version);
            if (version) {
                setTargetVersion(version);
                setConfigRefreshed(true);
            }
        }, () => {
            if (id === configRequest.current) setConfigError(true);
        }).finally(() => {
            if (id === configRequest.current) setConfigPending(false);
        });
        return Promise.all([config, Promise.resolve().then(onRecheck)]);
    };
    const bindingCheck = useRef<'idle' | 'requested' | 'checking'>('idle');
    const [manualCheck, setManualCheck] = useState<'idle' | 'running' | 'done' | 'failed'>('idle');
    const [checkedAt, setCheckedAt] = useState('');
    const manualRequest = useRef({ id: 0, pending: false, observedBusy: false });
    const finishCheck = (id: number, failed = false) => {
        if (manualRequest.current.id !== id || !manualRequest.current.pending) return;
        manualRequest.current.pending = false;
        setManualCheck(failed ? 'failed' : 'done');
        setCheckedAt(new Date().toLocaleTimeString('zh-CN', { hour12: false }));
    };
    const runCheck = (toolsOnly = false) => {
        if (manualRequest.current.pending || checking || checkingTools) return;
        polling.restart();
        const id = ++manualRequest.current.id;
        manualRequest.current.pending = true;
        manualRequest.current.observedBusy = false;
        bindingCheck.current = 'requested';
        setManualCheck('running');
        setCheckedAt('');
        try {
            const result = toolsOnly && onCheckTools ? onCheckTools() : refreshConnection();
            // Promise completion also covers responses too fast for a busy prop render.
            if (result && typeof result.then === 'function') {
                void result.then(() => finishCheck(id), () => finishCheck(id, true));
            }
        } catch { finishCheck(id, true); }
    };
    useEffect(() => {
        if (!manualRequest.current.pending) return;
        if (checking || checkingTools) manualRequest.current.observedBusy = true;
        else if (manualRequest.current.observedBusy) finishCheck(manualRequest.current.id);
    }, [checking, checkingTools]);
    useEffect(() => {
        if (manualCheck !== 'running') return;
        const id = manualRequest.current.id;
        const timer = window.setTimeout(() => finishCheck(id, true), entry === 'menu' ? 65_000 : 15_000);
        return () => window.clearTimeout(timer);
    }, [manualCheck]);
    useEffect(() => {
        setManualCheck('idle'); setCheckedAt('');
        manualRequest.current.pending = false;
        manualRequest.current.id++;
        return () => { manualRequest.current.pending = false; manualRequest.current.id++; };
    }, [view, provider]);
    const checkBusy = manualCheck === 'running' || checking || checkingTools || configPending;
    const installed = useRef(false);
    const bindingObserved = useRef(false);
    const [recoveryStarted, setRecoveryStarted] = useState<number | null>(null);
    const [recoveryTimedOut, setRecoveryTimedOut] = useState(false);
    const [showRecoveryStart, setShowRecoveryStart] = useState(false);
    const stage = connectionStage({ ...props, permission, ...(environmentConnection.mismatch ? { upgradeRequired: false, localStatus: localStatus ? { ...localStatus, fatal_version: '' } : undefined } : {}), knownInstalled: props.knownInstalled || installed.current });
    const bindingInterrupted = bindingObserved.current && ['checking', 'platform-error', 'install', 'start', 'browser', 'network'].includes(stage);
    const recoveringBinding = !blocked && stage !== 'tools' && stage !== 'upgrade' && (recoveryStarted !== null || bindingInterrupted);
    useEffect(() => {
        if (localStatus || props.localOnline || gateway?.gateway_id) installed.current = true;
        if (stage === 'bind' || (replaceBinding && confirmed)) bindingObserved.current = true;
        if (stage === 'tools' && (!replaceBinding || recoveryStarted !== null)) {
            setReplaceBinding(false); setConfirmed(false); setBindingStart(undefined);
            bindingObserved.current = false;
            setRecoveryStarted(null);
            setRecoveryTimedOut(false);
            setShowRecoveryStart(false);
        } else if (bindingInterrupted && recoveryStarted === null) {
            setRecoveryStarted(Date.now());
        }
    }, [stage, localStatus, props.localOnline, gateway?.gateway_id, replaceBinding, confirmed, bindingInterrupted, recoveryStarted]);
    useEffect(() => {
        if (recoveryStarted === null) return;
        // A local restart can precede the platform's binding status update.
        // Keep one deadline across intermediate probes and never infer success.
        const timer = window.setTimeout(() => setRecoveryTimedOut(true), Math.max(0, recoveryStarted + 30_000 - Date.now()));
        return () => window.clearTimeout(timer);
    }, [recoveryStarted]);
    // Updating or replacing must finish against fresh observed facts, never against a copy click.
    useEffect(() => {
        if (bindingStart !== undefined && !props.platformError && props.localOnline && gateway?.online && gateway.gateway_id !== bindingStart) {
            setReplaceBinding(false); setConfirmed(false); setBindingStart(undefined);
        }
    }, [gateway?.gateway_id, gateway?.online, bindingStart, props.localOnline, props.platformError]);
    // Same-device credential renewal keeps its ID. After an explicit recheck, show
    // the observed usable connection instead of waiting forever for a different ID.
    useEffect(() => {
        if (bindingCheck.current === 'requested' && checking) bindingCheck.current = 'checking';
        if (bindingCheck.current !== 'checking' || checking) return;
        bindingCheck.current = 'idle';
        if (replaceBinding && gateway?.online && props.localOnline && !props.platformError) {
            setReplaceBinding(false); setConfirmed(false); setBindingStart(undefined);
        }
    }, [checking, gateway?.online, props.localOnline, props.platformError, stage, replaceBinding]);
    // The switch restarts Gateway. Keep the observed operation visible while its socket is unavailable.
    const awaitingStatus = environmentConnection.verified && (refreshingAfterAuthorization || checking)
        && ['checking', 'install', 'start', 'browser'].includes(stage);
    const needsAuthorization = canCheckEnvironment && !props.platformError && !environmentConnection.verified
        && (environmentConnection.mismatch || (environmentConnection.canConnect
            && (!environmentConnection.binding?.gateway_id || !environmentConnection.binding.online || replaceBinding)));
    const environmentStep = !blocked && view === 'setup' && stage !== 'upgrade'
        && (environmentConnection.busy || awaitingStatus || needsAuthorization);
    const updating = view === 'update' || stage === 'upgrade';
    const versionStatus = localStatus && configRefreshed ? { ...localStatus, latest_version: targetVersion } : localStatus;
    const recommendedUpdate = !blocked && view === 'setup' && !updating && !props.upgradeRequired && !isGatewayVersionFatal(localStatus) && getGatewayUpgradeNotice(versionStatus);
    const steps = ['环境配置', '授权连接', '环境检测'];
    const activeCLI = props.workflowTools && props.cliCapabilities?.find(item => item.provider === provider);
    const loginBlocked = activeCLI && (!activeCLI.installed || ['login_required', 'expired', 'not_installed'].includes(activeCLI.authentication?.state ?? ''));
    const toolsDetected = !loginBlocked && !updating && !environmentStep && stage === 'tools' && (entry === 'menu' ? getInstalledGatewayTools(localStatus).length > 0 : (gateway?.provider_capabilities ?? []).some(item => item.provider === provider && item.installed && item.available && (!managedSetup || item.setup?.readiness === 'ready')));
    const step = blocked || updating ? 0 : environmentStep || replaceBinding || recoveringBinding || ['bind', 'network', 'platform-error'].includes(stage) ? 1 : stage === 'tools' ? 2 : 0;
    const autoActive = (view === 'setup' || view === 'update') && (stage !== 'tools' || environmentStep || view === 'update');
    const polling = useConnectionPolling({
        active: autoActive,
        busy: !!checkBusy || desktopBusy,
        onPoll: refreshConnection,
    });
    const toolsProbe = useRef(onCheckTools);
    toolsProbe.current = onCheckTools;
    useEffect(() => {
        if (view === 'setup' && stage === 'tools' && !environmentStep && entry === 'execution' && (compactToolList || !managedSetup)) {
            void Promise.resolve(toolsProbe.current?.()).catch(() => {});
        }
    }, [view, stage, environmentStep, entry, provider, managedSetup, compactToolList]);
    useEffect(() => {
        if (view === 'update' && !preserveEnvironment && !maintenance.busy && !configError && !configPending && (configRefreshed || (updateFromVersion.current !== undefined && updateFromVersion.current !== targetVersion)) && targetVersion && !!localStatus?.gateway_version && compareGatewayVersions(localStatus.gateway_version, targetVersion) >= 0 && stage !== 'upgrade') setView('setup');
    }, [view, targetVersion, localStatus?.gateway_version, stage, maintenance.busy, configError, configPending, configRefreshed, preserveEnvironment]);
    useEffect(() => {
        // Keep the update step visible while the service restarts.
        if (view === 'setup' && stage === 'upgrade') setView('update');
    }, [view, stage]);
    const autostartRequested = useRef(false);
    useEffect(() => {
        if (stage !== 'tools' || maintenance.busy || maintenance.disconnected || !maintenance.state?.autostart_supported || maintenance.state.autostart || autostartRequested.current) return;
        autostartRequested.current = true;
        void maintenance.act('autostart', true);
    }, [stage, maintenance.busy, maintenance.disconnected, maintenance.state, maintenance.act]);
    const menuAuthenticationLabel = (key: string) => {
        const id = key.replace(/-cli$/, '');
        if (props.pendingProviders?.includes(id) ?? checkingTools) return '已安装，正在检查登录…';
        if (props.providerErrors?.[id]) return '已安装，' + props.providerErrors[id];
        if (!props.providerErrors && props.authCheckError) return '已安装，登录检测失败';
        const capability = props.cliCapabilities?.find(item => `${item.provider}-cli` === key);
        if (capability && !capability.installed) return '已安装，登录未验证';
        const auth = capability?.authentication;
        if (!auth) return capability ? '已安装，登录未验证（请更新 ShipHelm Gateway）' : '已安装，登录未验证';
        if (auth.error_code) return '已安装，登录检测失败';
        const labels: Record<string, string> = { authenticated: '已安装并登录', login_required: '已安装但未登录', expired: '已安装，但登录已过期', not_required: '已安装并使用现有配置', unknown: '已安装，登录状态待确认' };
        return labels[auth.state] ?? labels.unknown;
    };
    let checkResult = '';
    if (manualCheck === 'failed') checkResult = '检测失败，请检查连接后重试。';
    else if (manualCheck === 'done') {
        if (props.platformError) checkResult = '暂时无法确认账号连接，请检查网络或平台登录状态。';
        else if (['install', 'start'].includes(stage)) checkResult = '暂未检测到服务，请检查 AI 助手或终端的运行结果和浏览器的本地网络权限。';
        else if (stage === 'browser') checkResult = '浏览器暂时无法访问本机，请检查本地网络权限。';
        else if (view === 'update' || stage === 'upgrade') {
            const version = observedVersion?.replace(/^v/, '');
            checkResult = targetVersion && !!version && compareGatewayVersions(version, targetVersion) >= 0 && stage !== 'upgrade' && (!preserveEnvironment || !environmentConnection.upgradeRequired)
                ? `ShipHelm Gateway ${version}，版本检查通过。`
                : targetVersion ? `当前版本 ${version || '未检测到'}，尚未达到目标版本 ${targetVersion}，请检查 AI 助手或终端的更新结果。`
                : '暂时无法确认目标版本，请重新获取更新提示词。';
        } else if (stage === 'network') checkResult = '本机服务尚未连接平台，请检查网络和平台地址。';
        else if (stage === 'bind') checkResult = '账号尚未连接，请确认命令已成功运行。';
        else if (stage === 'disabled') checkResult = '本机服务已启动，尚未开启工具连接。';
        else if (stage === 'tools') {
            const count = getInstalledGatewayTools(localStatus).length;
            checkResult = entry === 'menu' ? props.authCheckError || (count ? '' : '未检测到本机工具，请检查安装情况后重试。')
                : checkMessage || ((gateway?.provider_capabilities ?? []).some(item => item.provider === provider && item.installed && item.available)
                    ? '当前工具可以执行。' : '当前工具尚不可用，请检查安装、登录或配置后重试。');
        } else checkResult = '暂时无法确认连接状态，请稍后重试。';
    }
    const checkFeedback = !autoActive && manualCheck !== 'idle' && (checkBusy || Boolean(checkResult)) && <div className="gateway-check-feedback" role="status" aria-live="polite" aria-atomic="true">
        {checkBusy ? <><InlineLoading size={14} /><span>正在检测，请稍候…</span></> : <span><strong>{manualCheck === 'failed' ? '检测失败' : '检测完成'} · {checkedAt}</strong><span>{checkResult}</span></span>}
    </div>;
    const check = () => autoActive ? null : <><div className="gateway-connection-actions"><Button className="gateway-recheck" type="secondary" size="xxs" disabled={checkBusy} onClick={() => runCheck()}>{checkBusy ? <><InlineLoading size={14} />检测中</> : '重新检测'}</Button></div>{checkFeedback}</>;
    const title = (name: string, description?: string) => <><h2>{name}</h2>{description && <p className="gateway-lead">{description}</p>}</>;
    const management = <details className="gateway-details"><summary>更多操作</summary><div className="gateway-secondary-actions">
        <Button type="secondary" size="xxs" onClick={() => setView('devices')}>已绑定设备</Button>
        <Button type="secondary" size="xxs" onClick={() => setView('service')}>服务管理</Button>
        <Button type="secondary" size="xxs" onClick={() => setView('update')}>更新 ShipHelm Gateway</Button>
        <Button type="secondary" size="xxs" onClick={() => setView('commands')}>常用命令</Button>
        {entry === 'execution' && gateway?.gateway_id && <Button type="secondary" size="xxs" onClick={() => setReplaceBinding(true)}>改用此电脑</Button>}
    </div></details>;
    const installGuide = () => <GeneratedGatewayCommand key={String(updating && preserveEnvironment)} preserveEnvironment={updating && preserveEnvironment} kind="install" updating={updating} onCopied={polling.restart} onConfig={config => { if (configRequest.current !== commandConfigRequest.current) return; updateFromVersion.current = localStatus?.gateway_version?.replace(/^v/, '') ?? ''; setTargetVersion(config.latest_version?.replace(/^v/, '') ?? ''); }} />;
    const retryInBindingFallback = !updating && (environmentStep
        ? !environmentConnection.busy && !environmentConnection.verified
        : !recoveringBinding && (((stage === 'bind' || (stage === 'network' && entry === 'execution')) && !replaceBinding) || (replaceBinding && confirmed)));
    const retryButton = <button type="button" className="gateway-retry-link" disabled={checkBusy} onClick={() => runCheck()}><IconRefresh size={14} aria-hidden="true" />重新检测</button>;
    const bindingFallback = <div className="gateway-binding-fallback">
        <details className="gateway-details" onToggle={e => setLegacyBinding(e.currentTarget.open)}>
            <summary>其他操作</summary>
            {legacyBinding && <>
                <div className="gateway-secondary-actions">
                    <GeneratedGatewayCommand kind="bind" copyButton onCopied={polling.restart} />
                    <Button type="secondary" size="xxs" onClick={() => setView('devices')}>已绑定设备</Button>
                    <Button type="secondary" size="xxs" onClick={() => setView('update')}>更新 ShipHelm Gateway</Button>
                    <Button type="secondary" size="xxs" onClick={() => setView('commands')}>查看状态命令</Button>
                </div>
                {check()}
            </>}
        </details>
        {autoActive && polling.timedOut && retryButton}
    </div>;
    const bindingGuide = <div className="gateway-binding-stage">
        <div className="gateway-binding-command" style={recoveringBinding ? { visibility: 'hidden' } : undefined} aria-hidden={recoveringBinding || undefined}>
            <p className="gateway-lead">连接当前 ShipHelm 账号{account ? `（${account}）` : ''}。</p>{modern ? <><p className="gateway-caption">点击后自动绑定并重启，已有工作目录保持不变。</p><Button type="primary" size="xxs" disabled={maintenance.busy} onClick={() => { polling.restart(); void maintenance.act('bind'); }}>绑定并连接</Button></> : <p className="gateway-caption">当前服务暂不支持一键绑定，请展开「其他操作」获取 Linux / Windows 绑定命令或更新 ShipHelm Gateway。</p>}{bindingFallback}
        </div>
        {recoveringBinding && <div className="gateway-binding-recovery" role="status" aria-live="polite">
            <div className="gateway-recovery-heading">{!recoveryTimedOut && <InlineLoading size={16} />}<strong>{recoveryTimedOut ? '连接尚未恢复' : '正在等待连接恢复…'}</strong></div>
            <p className="gateway-lead">{recoveryTimedOut ? '请查看终端执行结果。若提示绑定成功，无需再次绑定。' : '绑定过程中服务可能自动重启，无需重复运行命令。'}</p>
            {recoveryTimedOut && <><div className="gateway-connection-actions">
                {!autoActive && <Button type="secondary" size="xxs" disabled={checkBusy} onClick={() => runCheck()}>{checkBusy ? <><InlineLoading size={14} />检测中</> : '重新检测'}</Button>}
                <Button type="secondary" size="xxs" onClick={() => setShowRecoveryStart(true)}>查看启动命令</Button>
                {stage === 'bind' && <Button type="secondary" size="xxs" onClick={() => { setRecoveryStarted(null); setRecoveryTimedOut(false); setShowRecoveryStart(false); }}>查看连接命令</Button>}
            </div>{checkFeedback}{showRecoveryStart && <><GatewayCommand command="shiphelm-gateway start" /><p className="gateway-caption">仅在服务未启动时运行，保留已有配置和绑定（Windows 请使用 shiphelm-gateway.exe start）。</p></>}</>}
        </div>}
    </div>;
    let content;
    let retryInServiceGuide = false;
    if (view === 'devices') {
        content = <><div className="gateway-commands-heading">
                <button type="button" className="gateway-connection-back" aria-label="返回连接配置" onClick={() => setView('setup')}><IconArrowLeft size={18} aria-hidden="true" /></button>
                <h2>已绑定设备</h2>
            </div>
            <p className="gateway-caption">撤销设备后，该设备会立即断开连接且旧凭据失效，需使用新的一次性票据重新绑定。</p>
            <GatewayDeviceList onRevoked={() => void onRecheck()} />
        </>;
    } else if (view === 'commands') {
        content = <><div className="gateway-commands-heading">
                <button type="button" className="gateway-connection-back" aria-label="返回连接配置" onClick={() => setView('setup')}><IconArrowLeft size={18} aria-hidden="true" /></button>
                <h2>常用命令</h2>
            </div>
            {!modern && <p className="gateway-caption">启动、停止和重启需要新版 ShipHelm Gateway。请先在「连接管理」中选择「更新 ShipHelm Gateway」。</p>}
            <GatewayCommandReference />
            <p className="gateway-caption">停止或重启前，请先结束正在执行的任务。</p>
        </>;
    } else if (view === 'service') {
        content = <div className="gateway-service">
            {title('管理本机连接服务', '客户端和网页共用此服务，配置与账号连接保持不变。')}
            {modern ? <>
                <div className="gateway-service-settings">
                    <div className="gateway-service-setting">
                        <RotateCw size={18} aria-hidden="true" />
                        <div className="gateway-service-description"><strong>重启连接</strong><p>连接异常时，可尝试重新启动服务。</p></div>
                        <Button type="secondary" size="xxs" disabled={maintenance.busy} onClick={() => void maintenance.act('restart')}>重启连接</Button>
                    </div>
                    <div className="gateway-service-setting">
                        <Power size={18} aria-hidden="true" />
                        <div className="gateway-service-description"><strong>停止本机服务</strong><p>停止后，客户端和网页将暂时无法调用本机工具。</p></div>
                        <Button type="secondary" size="xxs" disabled={maintenance.busy} onClick={() => { if (window.confirm('停止后，网页将无法访问本机。再次使用需从客户端或启动命令恢复，是否停止？')) void maintenance.act('stop'); }}>停止服务</Button>
                    </div>
                </div>
                <div className="gateway-service-hint"><Info size={14} aria-hidden="true" /><p>重启或停止前会等待任务结束。停止后，可通过客户端或启动命令恢复。</p></div>
            </> : <><p className="gateway-notice">当前版本尚不支持页面管理。更新后可直接重启、停止服务和设置登录启动。</p><div className="gateway-connection-actions"><Button type="primary" size="xxs" onClick={() => setView('update')}>更新 ShipHelm Gateway</Button></div></>}
            <div className="gateway-connection-actions"><Button type="secondary" size="xxs" onClick={() => setView('devices')}>管理已绑定设备</Button></div>
            <div className="gateway-service-feedback"><MaintenanceProgress control={maintenance} actions={['restart', 'stop', 'autostart', 'cancel']} /></div>
        </div>;
    } else if (view === 'update' || stage === 'upgrade') {
        const version = observedVersion?.replace(/^v/, '');
        const updated = !configError && !configPending && !!targetVersion && !!version && compareGatewayVersions(version, targetVersion) >= 0 && stage !== 'upgrade' && (!preserveEnvironment || !environmentConnection.upgradeRequired);
        content = <><div className="gateway-environment-title"><h2>更新 ShipHelm Gateway</h2><Tooltip label="复制更新提示词或终端命令；更新会保留配置和账号连接。完成后返回页面检查连接。" position="top" multiline withinPortal withArrow withClose={false}
                zIndex={APP_OVERLAY_Z_INDEX.gatewayModal + 1} events={{ hover: true, focus: true, touch: true }}
                styles={{ tooltip: { maxWidth: 'min(320px, calc(100vw - 32px))', lineHeight: 1.6 } }}>
                <button type="button" className="gateway-environment-help" aria-label="更新说明"><IconHelp size={18} stroke={1.5} aria-hidden="true" /></button>
            </Tooltip></div>{preserveEnvironment && <p className="gateway-caption">先更新程序，保留当前环境和账号连接；检测通过后再继续切换到{environmentConnection.target?.name}。</p>}{environmentConnection.updateUnavailable ? <p role="alert" className="gateway-notice">目标环境发布的版本不满足连接要求，请联系管理员检查版本配置和安装包。</p> : <div className="gateway-update-command">{installGuide()}{check()}</div>}
            <div className="gateway-update-status">
            <p className="gateway-caption" role="status">{updated ? `已检测到 ShipHelm Gateway ${version}，版本检查通过。` : targetVersion ? `当前版本：${version || '未检测到'}，等待目标版本 ${targetVersion}。` : '等待获取目标版本，暂不能确认更新完成。'}</p>
                {autoActive && polling.timedOut && retryButton}
            </div>
            {view === 'update' && updated && <div className="gateway-connection-actions"><Button type="primary" size="xxs" disabled={checkBusy} onClick={() => { environmentConnection.clearFailure(); setResumeEnvironment(preserveEnvironment); setView('setup'); }}>{preserveEnvironment ? '继续检查环境连接' : '继续检查连接'}</Button></div>}</>;
    } else if (environmentStep) {
        content = <><GatewayEnvironmentConnection control={environmentConnection} resume={resumeEnvironment} onUpdate={() => { setEnvironmentUpdate(true); setConfigRefreshed(false); setConfigError(false); setTargetVersion(''); setView('update'); polling.restart(); }} showRetry={false} timedOut={polling.timedOut} onRetry={polling.restart} />{!environmentConnection.busy && !environmentConnection.verified && bindingFallback}</>;
    } else if (recoveringBinding || (stage === 'bind' && !replaceBinding) || (!blocked && replaceBinding && confirmed)) {
        content = <>{title('连接账号')}{bindingGuide}</>;
    } else if (!blocked && replaceBinding) {
        content = <>{title('连接当前账号到此电脑')}{!confirmed ? <><p className="gateway-notice">执行新命令后，当前账号旧设备的凭据将失效。请确认原设备没有正在执行的任务。</p><div className="gateway-connection-actions"><Button type="primary" size="xxs" onClick={() => { setConfirmed(true); setBindingStart(gateway?.gateway_id ?? ''); }}>确认并生成命令</Button></div></> : <>{bindingGuide}</>}</>;
    } else if (stage === 'checking') {
        content = <div className="gateway-detecting" role="status"><InlineLoading size={16} />正在检查本机连接…</div>;
    } else if (stage === 'platform-error') {
        content = <>{title('暂时无法确认账号连接','请检查网络或平台登录状态，无需重新安装或连接账号。')}{check()}</>;
    } else if (stage === 'install' || stage === 'start' || stage === 'browser') {
        retryInServiceGuide = true;
        content = <ol className="gateway-setup-steps">
            <li>
                <section className="gateway-setup-option" aria-label="安装本机服务">
                    <h3>1. 安装 ShipHelm Gateway</h3>
                    <p className="gateway-lead gateway-caption">安装 ShipHelm Gateway（支持 Linux Bash 与 Windows PowerShell），让 ShipHelm 能使用本机的 AI 工具完成任务。</p>
                    {installGuide()}
                    <div className="gateway-connection-actions">
                        {desktopInstall && <Button type="secondary" size="xxs" disabled={desktopBusy} onClick={() => { polling.restart(); void installFromDesktop(); }}>{desktopBusy ? '正在连接…' : '安装本机服务'}</Button>}
                        <Button type="secondary" size="xxs" onClick={() => setView('devices')}>管理已绑定设备</Button>
                    </div>
                    {desktopError && <p role="alert">{desktopError}</p>}
                </section>
            </li>
            <li>
                <section>
                    <h3>2. 确认浏览器权限</h3>
                    <p className="gateway-caption">请参照下图确认「设备上的应用」权限已开启。开启后，您才能在 ShipHelm 中使用 ShipHelm Gateway。</p>
                    <div className="gateway-permission-example">
                        <img src={browserDevicePermission} width={504} height={284}
                            alt="点击浏览器地址栏左侧的网站设置图标，确认「设备上的应用」开关已打开。" />
                    </div>
                </section>
            </li>
        </ol>;
    } else if (stage === 'network') {
        content = <>{title(stage === 'network' ? '本机服务尚未连接平台' : '浏览器暂时无法访问本机',stage === 'network' ? '请检查网络、VPN 和 ShipHelm Gateway 配置的平台地址；本地绑定凭据已清除时，可重新绑定并连接。' : '请允许当前网站访问本地网络，并确认正在使用已连接的电脑。')}{stage === 'network' && entry === 'execution' && <>{modern && <Button type="primary" size="xxs" disabled={maintenance.busy} onClick={() => { polling.restart(); void maintenance.act('bind'); }}>绑定并连接</Button>}{bindingFallback}</>}{check()}<details className="gateway-details"><summary>查看连接详情</summary><p>本机服务：{localStatus || props.localOnline ? '可访问' : '不可访问'}；平台连接：{gateway?.online ? '已连接' : '未连接'}。</p><p>服务已运行但无法连接平台时，可运行状态命令查看原因（Windows 请使用 shiphelm-gateway.exe status）。</p><GatewayCommand command="shiphelm-gateway status" /></details>{management}</>;
    } else if (stage === 'disabled') {
        content = <>{title('本机服务已启动','开启连接后，可从菜单调用本机工具。')}<div className="gateway-connection-actions"><Button type="primary" size="xxs" disabled={checking} onClick={props.onEnable}>开启连接</Button></div>{management}</>;
    } else {
        const capabilities = gateway?.provider_capabilities ?? [];
        const tools = getInstalledGatewayTools(localStatus);
        const selected = capabilities.find(item => item.provider === provider);
        const ready = entry === 'menu' || toolsDetected;
        const toolFeedback = checkMessage || (!ready ? gatewayToolReadinessMessage(provider, selected) : '');
        content = <><p className="gateway-lead">{toolDetectionDescription(props)}</p>
            {compactToolList ? <div className="gateway-tool-list">
                {(['codex', 'cursor', 'claude'] as const).map(id => {
                    const capability = props.cliCapabilities?.find(item => item.provider === id);
                    const detected = tools.some(tool => tool.key === `${id}-cli`);
                    const installed = props.workflowTools ? capability?.installed ?? (detected || capabilities.some(item => item.provider === id && item.installed)) : capability?.installed || detected;
                    const checkingRow = props.pendingProviders?.includes(id) ?? checkingTools;
                    const probeError = props.providerErrors ? props.providerErrors[id] : props.authCheckError;
                    const auth = capability?.authentication;
                    const managedHelp = props.workflowTools && gateway?.gateway_id && supportsProviderSetup(gateway, id);
                    const label = installed ? menuAuthenticationLabel(`${id}-cli`) : (probeError || '未安装');
                    const authenticated = capability?.installed && !probeError && !auth?.error_code
                        && (auth?.state === 'authenticated' || auth?.state === 'not_required');
                    const state = authenticated ? 'authenticated' : !installed && !probeError ? 'missing' : 'loginRequired';
                    return <div className="gateway-tool-row" key={id}>
                        <div className="gateway-tool-label">
                            <strong>{id === 'claude' ? 'Claude Code' : id === 'codex' ? 'Codex' : 'Cursor'} CLI</strong>
                            {!checkingRow && state !== 'authenticated' && <ProviderInstallHelp provider={id} onOpenChange={setInstallHelpOpen}>
                                {managedHelp && gateway?.gateway_id && <ProviderSetupPanel gatewayID={gateway.gateway_id} provider={id} capability={capabilities.find(item => item.provider === id)} onChanged={() => { void onRecheck(); void onCheckTools?.(); }} onContinue={onClose} />}
                            </ProviderInstallHelp>}
                        </div>
                        {checkingRow ? <InlineLoading size={18} label={installed ? '正在检查登录' : '正在检测安装'} /> : <ToolStatus state={state} label={label} />}
                    </div>;
                })}
                {entry === 'menu' && tools.filter(tool => tool.mode === 'gui').map(tool => <div className="gateway-tool-row" key={tool.key}><strong>{tool.displayName}（客户端）</strong><ToolStatus state="installed" label="已安装" /></div>)}
            </div> : <div className="gateway-tool-list">{['codex','cursor','claude'].map(id => {
                const name = id === 'claude' ? 'Claude Code' : id === 'codex' ? 'Codex' : 'Cursor';
                const item = capabilities.find(cap => cap.provider === id);
                if (gateway?.gateway_id && supportsProviderSetup(gateway, id)) return <ProviderSetupPanel key={`${gateway.gateway_id}:${id}`} gatewayID={gateway.gateway_id} provider={id} compact current={provider === id} capability={item} onChanged={onRecheck} onContinue={onClose} />;
                const state = !item ? '尚未确认' : !item.installed ? '未检测到' : item.available ? '可以执行' : '已安装，需要检查登录或配置';
                return <section className="gateway-provider-tool" key={id}><div className="gateway-tool-row"><strong>{name} CLI{provider === id ? '（当前工具）' : ''}</strong><span>{state}</span></div><div className="gateway-provider-feedback"><ProviderSetupGuide provider={id} /></div></section>;
            })}</div>}
            {!compactToolList && manualCheck === 'idle' && toolFeedback && <p className={ready ? 'gateway-caption' : 'gateway-notice'} role="status">{toolFeedback}</p>}
            <div className="gateway-connection-actions"><Button type="secondary" size="xxs" disabled={checkBusy} onClick={() => runCheck(entry === 'execution')}>{checkBusy ? <InlineLoading size={16} label="检测中" /> : '重新检测'}</Button><Button type="primary" size="xxs" disabled={!ready || (entry !== 'menu' && checkBusy)} onClick={onClose}>完成</Button></div>{(!props.workflowTools || manualCheck === 'failed') && checkFeedback}{management}</>;
    }
    return <Dialog.Content title={<span className="sr-only">本机连接配置</span>} type="md" withCloseButton={false} closeOnEscape={!installHelpOpen} closeOnClickOutside zIndex={APP_OVERLAY_Z_INDEX.gatewayModal}
        styles={{ content: { width: 504, maxWidth: 'calc(100vw - 32px)' } }}
        classNames={{ content: `gateway-connection-modal${view === 'commands' ? ' gateway-commands-modal' : ''}`, header: 'gateway-connection-header', title: 'gateway-connection-title', body: 'gateway-connection-body' }}>
        <div className="gateway-connection" tabIndex={-1} data-autofocus>
        {(view === 'setup' || view === 'update') && <nav className="gateway-steps" aria-label="配置进度">{steps.map((label,index) => {
            const complete = (index < step || (index === steps.length - 1 && toolsDetected));
            const current = !complete && index === step;
            return <div className="gateway-step" key={label} data-state={complete ? 'done' : current ? 'current' : 'pending'} aria-current={current ? 'step' : undefined}><span className="gateway-step-marker" aria-label={complete ? '已完成' : undefined}>{complete ? <Check size={12} aria-hidden="true" /> : index + 1}{current && autoActive && !polling.timedOut && <span className="gateway-step-loading"><InlineLoading size={32} label={`正在检测${label}`} /></span>}</span><span>{label}</span></div>;
        })}</nav>}
        {content}
        {recommendedUpdate && <div className="gateway-update-suggestion" role="status">
            <span>有新版本可用{versionStatus?.gateway_version && versionStatus.latest_version ? ` · ${versionStatus.gateway_version} → ${versionStatus.latest_version}` : ''}</span>
            <button type="button" disabled={maintenance.busy || environmentConnection.busy} onClick={() => {
                commandConfigRequest.current = ++configRequest.current;
                setConfigPending(false);
                setConfigRefreshed(false);
                setConfigError(false);
                setTargetVersion('');
                setView('update');
                polling.restart();
            }}>更新 Codrive CLI</button>
        </div>}
        {autoActive && polling.timedOut && !updating && !retryInBindingFallback && !retryInServiceGuide && <div className="gateway-connection-actions">
            {retryButton}
        </div>}
        {view !== 'service' && view !== 'commands' && (!retryInServiceGuide || maintenance.feedbackJob) && <MaintenanceProgress control={maintenance} actions={view === 'update' || stage === 'upgrade' ? ['update', 'cancel'] : ['bind', 'autostart', 'cancel']} />}
        {retryInServiceGuide && <>{checkFeedback}<div className="gateway-installed-shortcut gateway-binding-fallback">
            <button type="button" onClick={() => setView('commands')}>查看常用命令</button>
            {retryButton}
        </div></>}
        </div>
    </Dialog.Content>;
}
