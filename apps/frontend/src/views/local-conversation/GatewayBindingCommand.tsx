import { useEffect, useRef, useState } from 'react';
import { Button, showNotification } from '@gate/gate-ui';
import { createGatewayBindingCommand, type GatewayBindingCommandData } from '@/api/gatewayApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { copyText } from '@/utils/clipboard';

/** Mount only while the modal is open; never cache personal binding tokens. */
export function GatewayBindingCommand({ bound }: { bound: boolean }) {
    const userID = useCurrentUserStore((state) => state.user?.userId);
    return <BindingCommandContent key={userID ?? 'anonymous'} bound={bound} />;
}

function BindingCommandContent({ bound }: { bound: boolean }) {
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

    return <div className="space-y-3">
        <p className="m-0 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
            绑定已安装的 Gateway，沿用安装时保存的环境配置。安装版绑定成功后自动重启；开发命令带 -f 时只保存凭据，请手动重启。绑定前请先结束正在执行的任务。
        </p>
        {!bound && <Button type="secondary" size="sm" disabled={busy} onClick={() => void generate()}>{busy ? '生成中…' : '绑定当前账号'}</Button>}
        {bound && <Button type="secondary" size="sm" disabled={busy} onClick={() => setConfirmRebind(true)}>重新绑定并覆盖</Button>}
        {confirmRebind && <div role="alert">
            <p>生成命令不会立即改变绑定。执行命令并成功绑定后，当前账号旧设备的凭据将失效，是否继续？</p>
            <Button type="secondary" size="sm" onClick={() => void generate()}>确认生成覆盖绑定命令</Button>
            <Button type="secondary" size="sm" onClick={() => setConfirmRebind(false)}>取消</Button>
        </div>}
        {result && <>
            <p className="m-0">包含当前账号的一次性绑定凭证，10 分钟有效，请勿分享。服务重启后页面会自动检查连接。安装版自动重启失败无需重新绑定，可执行 codriver-gateway restart 重试；使用 -f 的开发者请用同一配置手动重启。</p>
            <pre className="overflow-x-auto whitespace-pre-wrap break-all rounded-lg bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-3 text-xs">{result.bind_command}</pre>
            <Button type="secondary" size="sm" onClick={async () => {
                const ok = await copyText(result.bind_command);
                if (mounted.current) showNotification({ type: ok ? 'success' : 'error', message: ok ? '绑定命令已复制' : '复制失败，请手动复制上方命令' });
            }}>复制绑定命令</Button>
        </>}
        {expired && <p role="status">绑定凭证已过期，请重新生成。</p>}
        {feedback && <p role="status">{feedback}</p>}
    </div>;
}
