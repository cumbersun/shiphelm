import { useEffect, useState } from 'react';
import { Button } from '@/ui/compat';
import { DEFAULT_GATEWAY_URL, fetchGatewayConfig, fetchLocalGateway, type GatewayConfigData, type GatewayStatusData } from '@/api/gatewayApi';
import { GatewayCommand, GatewayInstallationControls, GatewayPlatformTabs } from './gateway-connection/GatewayCommand';
import {
    buildGatewayServiceCommand,
    detectDefaultGatewayPlatform,
    type GatewayServiceAction,
    type GatewayTargetPlatform,
} from './gateway-connection/gatewayPlatformCommands';

const managementCommands: { action: GatewayServiceAction; description: string }[] = [
    { action: 'start', description: '后台启动服务，已启动时不会重复启动。' },
    { action: 'stop', description: '停止服务，保留配置和账号绑定。' },
    { action: 'status', description: '查看服务运行状态、绑定及平台连接状态。' },
    { action: 'restart', description: '重启服务，加载最新配置和绑定凭据。' },
];

/** Installation never requests account credentials. */
export function GatewayInstallCommand() {
    const [platform, setPlatform] = useState<GatewayTargetPlatform>(() => detectDefaultGatewayPlatform());
    const [command, setCommand] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [config, setConfig] = useState<GatewayConfigData>();
    const [check, setCheck] = useState(0);
    const [feedback, setFeedback] = useState('');
    useEffect(() => {
        if (!config || !check) return;
        let disposed = false;
        let timer: ReturnType<typeof setTimeout>;
        const deadline = Date.now() + 120_000;
        setFeedback('正在等待本机服务…');
        const poll = async () => {
            let ready = false;
            let text = '';
            try {
                const url = config.gateway_url || DEFAULT_GATEWAY_URL;
                const [health, status] = await Promise.all([
                    fetchLocalGateway<{ status: string }>(url, '/api/health', {}, 3000),
                    fetchLocalGateway<GatewayStatusData>(url, '/api/gateway/status', {}, 3000),
                ]);
                const expected = config.latest_version?.replace(/^v/, '');
                ready = health.status === 'ok' && !!expected && status.gateway_version?.replace(/^v/, '') === expected;
                text = ready ? `ShipHelm Gateway ${status.gateway_version} 已就绪。已有绑定无需重复操作；首次使用请前往执行页绑定账号。`
                    : `检测到 ShipHelm Gateway ${status.gateway_version || '未知版本'}，${expected ? `等待目标版本 ${expected}` : '服务端未配置目标版本，暂不能确认更新完成'}。`;
            } catch {
                text = '暂未检测到本机服务。可能仍在安装，或浏览器未允许访问本机；不代表安装失败。请检查 AI 助手或终端的安装结果及浏览器权限。';
            }
            if (disposed) return;
            setFeedback(text);
            if (!ready && Date.now() < deadline) timer = setTimeout(() => void poll(), 2000);
            else if (!ready) setFeedback(`${text} 自动检测已暂停，可点击“检查安装结果”重试。`);
        };
        void poll();
        return () => { disposed = true; clearTimeout(timer); };
    }, [config, check]);
    async function generate() {
        if (busy) return;
        setBusy(true); setError(''); setCommand(''); setConfig(undefined); setCheck(0); setFeedback('');
        try {
            const next = await fetchGatewayConfig();
            setCommand(next.install_command?.trim() || 'shiphelm-gateway');
            setConfig(next);
        }
        catch { setError('无法读取安装配置，请检查平台连接后重试。'); }
        finally { setBusy(false); }
    }
    return <div className="space-y-3">
        <p>安装或更新 ShipHelm Gateway 会保留已有配置和账号连接，无需先卸载。首次安装后，请使用一次性票据绑定账号。更新前请先结束正在执行的任务。</p>
        <Button disabled={busy} onClick={() => void generate()}>{busy ? '读取中…' : '获取安装指引'}</Button>
        {command && config && <><GatewayInstallationControls config={config} onCopied={() => setCheck(value => value + 1)} /><Button onClick={() => setCheck((value) => value + 1)}>检查安装结果</Button></>}
        {feedback && <p role="status">{feedback}</p>}
        {error && <p role="status">{error}</p>}
        <section aria-label="安装后常用命令" className="space-y-3">
            <h3 className="m-0">安装后常用命令</h3>
            <p className="m-0">安装完成后，按需切换目标操作系统并复制下方单条命令到终端执行。服务在后台运行，可关闭终端。停止或重启前请先结束正在执行的任务。</p>
            <GatewayPlatformTabs platform={platform} onChange={setPlatform} ariaLabel="常用命令平台" />
            {managementCommands.map(({ action, description }) => {
                const managementCommand = buildGatewayServiceCommand(action, platform);
                return <div key={action} className="space-y-1">
                    <GatewayCommand command={managementCommand} copyLabel={`复制 ${managementCommand}`} />
                    <p className="m-0">{description}</p>
                </div>;
            })}
        </section>
    </div>;
}
