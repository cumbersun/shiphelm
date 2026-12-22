import { useEffect, useState } from 'react';
import { Popover } from 'antd';
import { ApiOutlined } from '@ant-design/icons';
import { DEFAULT_GATEWAY_URL, LOCAL_GATEWAY_STATUS_REFRESH_EVENT } from '@/api/gatewayApi';

// Header status indicator: shows whether the local gateway and the backend are
// reachable. Desktop shows
// gateway + backend; browser shows backend only.
const POLL_MS = 10_000;

type Ok = boolean | undefined;
const COLOR = (ok: Ok) => (ok === undefined ? '#9ca3af' : ok ? '#22c55e' : '#ef4444');
const TEXT = (ok: Ok) => (ok === undefined ? '检测中' : ok ? '在线' : '离线');

function Row({ label, ok }: { label: string; ok: Ok }) {
    return (
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 16, padding: '3px 2px', fontSize: 12 }}>
            <span style={{ color: 'var(--app-text-muted)' }}>{label}</span>
            <span style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <span style={{ width: 7, height: 7, borderRadius: 999, background: COLOR(ok) }} />
                <span style={{ color: COLOR(ok) }}>{TEXT(ok)}</span>
            </span>
        </div>
    );
}

export function HeaderServerStatus() {
    const desktop = Boolean(window.aicpDesktop?.isDesktop);
    const [gatewayOk, setGatewayOk] = useState<Ok>(undefined);
    const [backendOk, setBackendOk] = useState<Ok>(undefined);

    useEffect(() => {
        let cancelled = false;
        const apiBase = (import.meta.env.VITE_API_BASE_URL as string | undefined) ?? '';

        const probe = async () => {
            // backend: any HTTP response (even 401) means reachable; network error = down.
            try {
                await fetch(`${apiBase}/api/user/me`, { credentials: 'include' });
                if (!cancelled) setBackendOk(true);
            } catch {
                if (!cancelled) setBackendOk(false);
            }
            if (desktop) {
                try {
                    const r = await fetch(`${DEFAULT_GATEWAY_URL}/api/health`);
                    if (!cancelled) setGatewayOk(r.ok);
                } catch {
                    if (!cancelled) setGatewayOk(false);
                }
            }
        };
        void probe();
        const t = setInterval(probe, POLL_MS);
        window.addEventListener(LOCAL_GATEWAY_STATUS_REFRESH_EVENT, probe);
        return () => {
            cancelled = true;
            clearInterval(t);
            window.removeEventListener(LOCAL_GATEWAY_STATUS_REFRESH_EVENT, probe);
        };
    }, [desktop]);

    const checks: Ok[] = desktop ? [gatewayOk, backendOk] : [backendOk];
    const aggregate: Ok = checks.some((v) => v === false) ? false : checks.some((v) => v === undefined) ? undefined : true;
    const label = aggregate === true ? '所有服务在线' : aggregate === false ? '部分服务离线' : '检测中';

    return (
        <Popover
            placement="bottomRight"
            content={
                <div style={{ minWidth: 150 }}>
                    {desktop && <Row label="本地网关" ok={gatewayOk} />}
                    <Row label="后端服务" ok={backendOk} />
                </div>
            }
        >
            <span
                role="status"
                aria-label={label}
                style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    width: 24,
                    height: 24,
                    borderRadius: 6,
                    color: COLOR(aggregate),
                    cursor: 'default',
                }}
            >
                <ApiOutlined />
            </span>
        </Popover>
    );
}
