import { type ReactNode, useEffect, useRef, useState } from 'react';
import { Button, Tabs, showNotification } from '@/ui/compat';
import { IconCode, IconSparkles, IconCheck as Check, IconCopy as Copy } from '@/ui/icons';
import './gatewayConnection.css';
import { InlineLoading } from '@/ui';
import {
    compareGatewayVersions,
    createGatewayBindingCommand,
    fetchGatewayConfig,
    type GatewayBindingCommandData,
    type GatewayConfigData,
} from '@/api/gatewayApi';
import { copyText } from '@/utils/clipboard';
import { gatewayInstallPrompt } from './gatewayInstallPrompt';
import {
    buildGatewayBindCommand,
    buildGatewayInstallGuide,
    buildGatewayServiceCommand,
    detectDefaultGatewayPlatform,
    GATEWAY_PLATFORMS,
    type GatewayServiceAction,
    type GatewayTargetPlatform,
} from './gatewayPlatformCommands';

export function GatewayPlatformTabs({
    platform,
    onChange,
    ariaLabel = '目标操作系统',
}: {
    platform: GatewayTargetPlatform;
    onChange: (platform: GatewayTargetPlatform) => void;
    ariaLabel?: string;
}) {
    return (
        <Tabs
            className="gateway-install-snippet"
            value={platform}
            onChange={(value) => onChange(value as GatewayTargetPlatform)}
            type="capsules"
            size="sm"
            classNames={{ slider: 'gateway-install-slider' }}
        >
            <div className="gateway-install-choice">
                <Tabs.List className="gateway-install-tabs" aria-label={ariaLabel}>
                    {GATEWAY_PLATFORMS.map((item) => (
                        <Tabs.Tab key={item.id} value={item.id}>{item.label}</Tabs.Tab>
                    ))}
                </Tabs.List>
            </div>
        </Tabs>
    );
}

export function GatewayCommand({ command, onCopied, isValid, copyLabel = '复制命令', buttonOnly = false, compact = false, buttonLabel = '复制安装命令', initialMessage, copiedMessage = '命令已经复制，请到终端安装' }: { command: string; onCopied?: () => void; isValid?: () => boolean; copyLabel?: string; buttonOnly?: boolean; compact?: boolean; buttonLabel?: string; initialMessage?: string; copiedMessage?: string }) {
    const [feedback, setFeedback] = useState('');
    const timer = useRef<ReturnType<typeof setTimeout>>();
    const request = useRef(0);
    useEffect(() => {
        setFeedback('');
        return () => { request.current += 1; clearTimeout(timer.current); };
    }, [command]);
    const copied = feedback === '已复制';
    const copy = async () => {
        if (isValid && !isValid()) return;
        const requestId = ++request.current;
        const ok = await copyText(command).catch(() => false);
        if (requestId !== request.current) return;
        clearTimeout(timer.current);
        setFeedback(ok ? '已复制' : '复制失败，请手动复制');
        if (ok) {
            if (!buttonOnly) timer.current = setTimeout(() => setFeedback(''), 2000);
            onCopied?.();
        } else if (!buttonOnly) showNotification({ type: 'error', message: '复制失败，请手动复制' });
    };
    if (buttonOnly) return <><div className="gateway-connection-actions"><strong className="gateway-install-copy-feedback" role="status" aria-live="polite">{copied ? copiedMessage : feedback || initialMessage}</strong><Button type="secondary" size="xxs" onClick={() => void copy()}>{buttonLabel}</Button></div>{feedback && !copied && <div className="gateway-command"><code>{command}</code></div>}</>;
    return <div className={`gateway-command${compact ? ' gateway-command-compact' : ''}`}>
        <code tabIndex={compact ? 0 : undefined}>{command}</code>
        <button type="button" className="gateway-command-copy" data-copied={copied || undefined} aria-label={copyLabel} title={copied ? '复制成功' : copyLabel} onClick={() => void copy()}>{copied ? <Check size={16} aria-hidden="true" /> : <Copy size={16} aria-hidden="true" />}</button>
        <span className={feedback && !copied ? 'gateway-copy-feedback' : 'sr-only'} role="status" aria-live="polite">{feedback}</span>
    </div>;
}

export function GatewayInstallationControls({ config, updating = false, legacyIdle = false, onCopied }: { config: GatewayConfigData; updating?: boolean; legacyIdle?: boolean; onCopied?: () => void }) {
    const [platform, setPlatform] = useState<GatewayTargetPlatform>(() => detectDefaultGatewayPlatform());
    const guide = buildGatewayInstallGuide(platform, config.install_command);
    const prompt = gatewayInstallPrompt(config, updating, legacyIdle, platform);
    const action = updating ? '更新' : '安装';
    const terminalCommand = platform === 'linux' && legacyIdle && config.install_command?.trim()
        ? `export CODRIVER_ALLOW_LEGACY_STOP=true; ${guide.installCommand}`
        : guide.installCommand;

    return <div className="flex flex-col gap-2">
        <GatewayPlatformTabs platform={platform} onChange={setPlatform} ariaLabel="安装目标平台" />
        <p className="gateway-reference-description m-0">{guide.downloadHint}</p>
        {prompt ? (
            <InstallationSnippet action={action} prompt={prompt} command={terminalCommand} onCopied={onCopied} />
        ) : (
            <GatewayCommand command={terminalCommand} compact copyLabel={`复制 ${guide.title} 安装命令`} onCopied={onCopied} />
        )}
    </div>;
}

const serviceCommands: { command: GatewayServiceAction; label: string; description: string }[] = [
    { command: 'status', label: '查看状态', description: '查看本机 ShipHelm Gateway 服务及平台连接状态' },
    { command: 'start', label: '启动', description: '后台启动 ShipHelm Gateway 服务' },
    { command: 'stop', label: '停止', description: '保留已有配置和账号连接' },
    { command: 'restart', label: '重启', description: '重新读取配置并启动' },
];

export function GatewayCommandReference() {
    const [platform, setPlatform] = useState<GatewayTargetPlatform>(() => detectDefaultGatewayPlatform());
    return <div className="flex flex-col gap-2">
        <GatewayPlatformTabs platform={platform} onChange={setPlatform} ariaLabel="命令目标平台" />
        <Tabs className="gateway-install-snippet" defaultValue="status" type="capsules" size="sm" classNames={{ slider: 'gateway-install-slider' }}>
            <div className="gateway-install-choice">
                <Tabs.List className="gateway-install-tabs" aria-label="常用命令">
                    {serviceCommands.map(({ command, label }) => <Tabs.Tab key={command} value={command}>{label}</Tabs.Tab>)}
                </Tabs.List>
            </div>
            {serviceCommands.map(({ command, label, description }) => <Tabs.Panel key={command} value={command} className="gateway-snippet-body">
                <p className="gateway-reference-description">{description}</p>
                <GatewayCommand command={buildGatewayServiceCommand(command, platform)} copyLabel={`复制${label}命令`} />
            </Tabs.Panel>)}
        </Tabs>
    </div>;
}

export function InstallationSnippet({ action = '安装', prompt, command, manualSteps, onCopied }: {
    action?: string; prompt: string; command?: string; manualSteps?: ReactNode; onCopied?: () => void;
}) {
    return <Tabs className="gateway-install-snippet" defaultValue="assistant" type="capsules" size="sm" classNames={{ slider: 'gateway-install-slider' }}>
        <div className="gateway-install-choice">
            <Tabs.List className="gateway-install-tabs" aria-label={action + '方式'}>
                <Tabs.Tab value="assistant"><IconSparkles size={14} aria-hidden />提示词{action}</Tabs.Tab>
                <Tabs.Tab value="terminal"><IconCode size={14} aria-hidden />{manualSteps ? '手动安装' : '终端' + action}</Tabs.Tab>
            </Tabs.List>
        </div>
        <Tabs.Panel value="assistant" className="gateway-snippet-body gateway-snippet-prompt">
            <GatewayCommand command={prompt} compact copyLabel={'复制' + action + '提示词'} onCopied={onCopied} />
        </Tabs.Panel>
        <Tabs.Panel value="terminal" className="gateway-snippet-body">
            {manualSteps ?? <GatewayCommand command={command!} compact copyLabel="复制命令" onCopied={onCopied} />}
        </Tabs.Panel>
    </Tabs>;
}

/** Commands containing credentials live only in this mounted step, never in storage/query cache. */
export function GeneratedGatewayCommand({ kind, onCopied, onConfig, copyButton = false, updating = false, preserveEnvironment = false }: { preserveEnvironment?: boolean; kind: 'install' | 'bind'; copyButton?: boolean; updating?: boolean; onCopied?: () => void; onConfig?: (config: GatewayConfigData) => void }) {
    const [platform, setPlatform] = useState<GatewayTargetPlatform>(() => detectDefaultGatewayPlatform());
    const [command, setCommand] = useState('');
    const [bindingData, setBindingData] = useState<GatewayBindingCommandData>();
    const [config, setConfig] = useState<GatewayConfigData>();
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(true);
    const [retry, setRetry] = useState(0);
    const validUntil = useRef(0);
    const configCallback = useRef(onConfig);
    configCallback.current = onConfig;
    const expire = () => {
        if (kind === 'bind' && validUntil.current && Date.now() >= validUntil.current) {
            setCommand(''); setBindingData(undefined); setError('连接命令已过期，请重新生成。');
            return false;
        }
        return true;
    };
    useEffect(() => {
        let disposed = false;
        let timer: ReturnType<typeof setTimeout>;
        setBusy(true); setError(''); setCommand(''); setBindingData(undefined); setConfig(undefined);
        validUntil.current = 0;
        const run = async () => {
            const requestedAt = Date.now();
            try {
                const result = kind === 'bind' ? await createGatewayBindingCommand() : await fetchGatewayConfig();
                const text = 'bind_command' in result ? result.bind_command : preserveEnvironment ? result.update_command : result.install_command;
                if (preserveEnvironment && !('bind_command' in result) && result.fatal_version && (!result.latest_version || compareGatewayVersions(result.latest_version, result.fatal_version) <= 0)) throw new Error('目标环境发布的版本不满足连接要求，请联系管理员检查版本配置和安装包。');
                if (disposed) return;
                if (kind === 'install') {
                    setConfig({ ...(result as GatewayConfigData), install_command: text });
                    configCallback.current?.(result as GatewayConfigData);
                    setCommand(text || 'shiphelm-gateway');
                } else {
                    if (!text?.trim() && !(result as GatewayBindingCommandData).install_token) throw new Error('missing command');
                    setBindingData(result as GatewayBindingCommandData);
                    setCommand(text ?? '');
                }
                if ('expires_in' in result) {
                    // Count from request start so slow responses never extend a credential's lifetime.
                    validUntil.current = requestedAt + result.expires_in * 1000;
                    const remaining = Math.max(0, validUntil.current - Date.now());
                    timer = setTimeout(() => { setCommand(''); setBindingData(undefined); setError('连接命令已过期，请重新生成。'); }, remaining);
                }
            } catch (e) {
                if (!disposed) setError(preserveEnvironment ? (e instanceof Error && e.message !== 'missing command' ? e.message : '暂时无法获取保留当前环境的更新命令，请联系管理员确认目标环境已部署更新接口。') : kind === 'bind' ? '无法生成连接命令，请检查登录状态和平台连接后重试。' : '暂时无法获取安装命令，请检查平台连接或联系管理员。');
            } finally { if (!disposed) setBusy(false); }
        };
        void run();
        return () => { disposed = true; clearTimeout(timer); };
    }, [kind, retry, preserveEnvironment]);
    useEffect(() => {
        const expireOnFocus = () => {
            if (kind === 'bind' && validUntil.current && Date.now() >= validUntil.current) {
                setCommand(''); setBindingData(undefined); setError('连接命令已过期，请重新生成。');
            }
        };
        window.addEventListener('focus', expireOnFocus);
        return () => window.removeEventListener('focus', expireOnFocus);
    }, [kind]);

    const resolvedBindCommand = bindingData ? buildGatewayBindCommand(bindingData, platform) : '';

    return <>
        {busy && <div className="gateway-command gateway-command-loading" role="status"><InlineLoading size={14} />正在获取命令…</div>}
        {command && kind === 'install' && config ? (
            <GatewayInstallationControls config={config} updating={updating} onCopied={onCopied} />
        ) : null}
        {resolvedBindCommand && kind === 'bind' ? (
            <div className="flex flex-col gap-2">
                <GatewayPlatformTabs platform={platform} onChange={setPlatform} ariaLabel="绑定命令目标平台" />
                <GatewayCommand
                    command={resolvedBindCommand}
                    onCopied={onCopied}
                    isValid={expire}
                    buttonOnly={copyButton}
                    buttonLabel="复制绑定命令"
                    copiedMessage="命令已经复制，请到终端执行绑定"
                />
            </div>
        ) : null}
        {error && <div className="gateway-notice" role="alert"><p>{error}</p><Button type="secondary" size="xxs" onClick={() => setRetry(value => value + 1)}>重新获取命令</Button></div>}
    </>;
}
