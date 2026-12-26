import { useEffect, useRef, useState } from 'react';
import { Button, showNotification } from '@/ui/compat';
import { createGatewayBindingCommand, type GatewayBindingCommandData } from '@/api/gatewayApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { copyText } from '@/utils/clipboard';
import { GatewayPlatformTabs } from '@/components/gateway-connection/GatewayCommand';
import { GatewayDeviceList } from '@/components/gateway-connection/GatewayDeviceList';
import {
    buildGatewayBindCommand,
    buildGatewayServiceCommand,
    detectDefaultGatewayPlatform,
    type GatewayTargetPlatform,
} from '@/components/gateway-connection/gatewayPlatformCommands';

/** Mount only while the modal is open; never cache personal binding tokens. */
export function GatewayBindingCommand({ bound }: { bound: boolean }) {
    const userID = useCurrentUserStore((state) => state.user?.userId);
    return <BindingCommandContent key={userID ?? 'anonymous'} bound={bound} />;
}

function BindingCommandContent({ bound }: { bound: boolean }) {
    const [platform, setPlatform] = useState<GatewayTargetPlatform>(() => detectDefaultGatewayPlatform());
    const [result, setResult] = useState<GatewayBindingCommandData>();
    const [busy, setBusy] = useState(false);
    const [expired, setExpired] = useState(false);
    const [feedback, setFeedback] = useState('');
    const [confirmRebind, setConfirmRebind] = useState(false);
    const mounted = useRef(true);
    const pending = useRef(false);
    useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
    useEffect(() => {
        if (!result?.expires_in) return;
        const timer = window.setTimeout(() => { setExpired(true); setResult(undefined); }, result.expires_in * 1000);
        return () => window.clearTimeout(timer);
    }, [result]);

    async function generate() {
        if (pending.current) return;
        pending.current = true;
        setBusy(true); setFeedback(''); setResult(undefined); setExpired(false);
        setConfirmRebind(false);
        try {
            const next = await createGatewayBindingCommand();
            if (mounted.current) setResult(next);
        } catch {
            if (mounted.current) setFeedback('无法生成绑定命令，请检查登录状态及服务端绑定配置后重试。');
        } finally {
            pending.current = false;
            if (mounted.current) setBusy(false);
        }
    }

    const formattedCommand = result ? buildGatewayBindCommand(result, platform) : '';
    const restartCommand = buildGatewayServiceCommand('restart', platform);

    return <div className="space-y-3">
        <p className="m-0 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
            绑定已安装的 ShipHelm Gateway，支持 Linux（Bash）与 Windows（PowerShell）。绑定成功后自动重启；带 -f 参数的开发者模式请手动重启。绑定前请先结束正在执行的任务。
        </p>
        {!bound && <Button type="secondary" size="sm" disabled={busy} onClick={() => void generate()}>{busy ? '生成中…' : '绑定当前账号'}</Button>}
        {bound && <Button type="secondary" size="sm" disabled={busy} onClick={() => setConfirmRebind(true)}>重新绑定并覆盖</Button>}
        {confirmRebind && <div role="alert">
            <p>生成命令不会立即改变绑定。执行命令并成功绑定后，当前账号旧设备的凭据将失效，是否继续？</p>
            <Button type="secondary" size="sm" onClick={() => void generate()}>确认生成覆盖绑定命令</Button>
            <Button type="secondary" size="sm" onClick={() => setConfirmRebind(false)}>取消</Button>
        </div>}
        {result && <>
            <GatewayPlatformTabs platform={platform} onChange={setPlatform} ariaLabel="绑定命令目标平台" />
            <p className="m-0">包含当前账号的一次性绑定票据，10 分钟有效，请勿分享。服务重启后页面会自动检查连接。若自动重启失败，可执行 <code>{restartCommand}</code> 重试。</p>
            <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-3 text-xs">{formattedCommand}</pre>
            <Button type="secondary" size="sm" onClick={async () => {
                const ok = await copyText(formattedCommand);
                if (mounted.current) showNotification({ type: ok ? 'success' : 'error', message: ok ? '绑定命令已复制' : '复制失败，请手动复制上方命令' });
            }}>复制绑定命令</Button>
        </>}
        {expired && <p role="status">绑定凭证已过期，请重新生成。</p>}
        {feedback && <p role="status">{feedback}</p>}
        {bound && <section aria-label="已绑定设备" className="space-y-2 pt-2">
            <h4 className="m-0 text-[13px] font-medium">已绑定设备</h4>
            <GatewayDeviceList />
        </section>}
    </div>;
}
