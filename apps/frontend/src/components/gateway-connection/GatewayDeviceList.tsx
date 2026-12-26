import { useCallback, useEffect, useState } from 'react';
import { Alert, Button, showNotification } from '@/ui/compat';
import { EmptyState } from '@/ui/EmptyState';
import { InlineLoading, Tag } from '@/ui';
import {
    fetchLocalGatewayDevices,
    revokeLocalGatewayDevice,
    type LocalGatewayDeviceSummary,
} from '@/api/gatewayApi';
import { getApiErrorCode } from '@/utils/request';
import { formatGatewayDevicePlatform } from './gatewayPlatformCommands';

export interface GatewayDeviceListProps {
    onRevoked?: (device: LocalGatewayDeviceSummary) => void;
}

function formatDeviceTime(value?: string | null): string {
    if (!value) return '—';
    const parsed = Date.parse(value);
    if (!Number.isFinite(parsed)) return '—';
    const date = new Date(parsed);
    const pad = (v: number) => String(v).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function GatewayDeviceList({ onRevoked }: GatewayDeviceListProps) {
    const [devices, setDevices] = useState<LocalGatewayDeviceSummary[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState('');
    const [confirmingId, setConfirmingId] = useState<string | null>(null);
    const [revokingId, setRevokingId] = useState<string | null>(null);

    const loadDevices = useCallback(async () => {
        setLoading(true);
        setError('');
        try {
            const response = await fetchLocalGatewayDevices();
            setDevices(response.items);
        } catch (err) {
            setError(err instanceof Error ? err.message : '无法加载已绑定设备列表，请重试。');
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => {
        void loadDevices();
    }, [loadDevices]);

    const handleRevoke = async (device: LocalGatewayDeviceSummary) => {
        setRevokingId(device.gateway_id);
        try {
            const revoked = await revokeLocalGatewayDevice(device.gateway_id);
            setDevices((prev) =>
                prev.map((item) => (item.gateway_id === device.gateway_id ? { ...item, ...revoked, revoked: true, online: false } : item)),
            );
            setConfirmingId(null);
            showNotification({ type: 'success', message: `已撤销设备「${device.device_name || device.gateway_id}」` });
            onRevoked?.(revoked);
        } catch (err) {
            const code = getApiErrorCode(err);
            const message = code === 'gateway_device_forbidden'
                ? '无权限撤销其他账号的设备'
                : code === 'gateway_device_not_found'
                    ? '设备不存在或已被移除'
                    : err instanceof Error ? err.message : '撤销设备失败，请重试';
            showNotification({ type: 'error', message });
        } finally {
            setRevokingId(null);
        }
    };

    if (loading) {
        return (
            <div className="gateway-command gateway-command-loading" role="status">
                <InlineLoading size={14} />正在加载已绑定设备…
            </div>
        );
    }

    if (error) {
        return (
            <Alert type="error" title="已绑定设备加载失败">
                <div className="flex flex-wrap items-center gap-2">
                    <span>{error}</span>
                    <Button type="secondary" size="xxs" onClick={() => void loadDevices()}>重试</Button>
                </div>
            </Alert>
        );
    }

    if (devices.length === 0) {
        return <EmptyState label="暂无已绑定 Gateway 设备" className="py-4" />;
    }

    return (
        <div className="flex flex-col gap-2" data-testid="gateway-device-list">
            {devices.map((device) => {
                const isConfirming = confirmingId === device.gateway_id;
                const isRevoking = revokingId === device.gateway_id;
                const statusLabel = device.revoked ? '已撤销' : device.online ? '在线' : '离线';
                const statusTone = device.revoked ? 'slate' : device.online ? 'green' : 'amber';
                return (
                    <div
                        key={device.gateway_id}
                        data-testid={`gateway-device-row-${device.gateway_id}`}
                        className="flex flex-col gap-2 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] p-3"
                    >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex min-w-0 flex-wrap items-center gap-2">
                                <strong className="truncate text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">
                                    {device.device_name || device.gateway_id}
                                </strong>
                                <Tag variant="category" tone="slate">
                                    {formatGatewayDevicePlatform(device.platform, device.arch)}
                                </Tag>
                                <Tag variant="category" tone={statusTone}>
                                    {statusLabel}
                                </Tag>
                            </div>
                            {!device.revoked ? (
                                isConfirming ? (
                                    <div className="flex items-center gap-1.5">
                                        <Button
                                            type="primary"
                                            size="xxs"
                                            loading={isRevoking}
                                            onClick={() => void handleRevoke(device)}
                                        >
                                            确认撤销
                                        </Button>
                                        <Button
                                            type="secondary"
                                            size="xxs"
                                            disabled={isRevoking}
                                            onClick={() => setConfirmingId(null)}
                                        >
                                            取消
                                        </Button>
                                    </div>
                                ) : (
                                    <Button
                                        type="secondary"
                                        size="xxs"
                                        aria-label={`撤销设备 ${device.device_name || device.gateway_id}`}
                                        onClick={() => setConfirmingId(device.gateway_id)}
                                    >
                                        撤销设备
                                    </Button>
                                )
                            ) : null}
                        </div>
                        <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                            <span>设备 ID：<code className="font-mono">{device.gateway_id}</code></span>
                            {device.version ? <span>版本：{device.version}</span> : null}
                            <span>最近活跃：{formatDeviceTime(device.last_seen_at)}</span>
                        </div>
                        {isConfirming ? (
                            <p role="alert" className="m-0 text-[12px] text-[var(--color-function-error,var(--app-danger))]">
                                撤销后该设备将立即断开连接且无法继续使用旧凭据，需重新生成一次性票据绑定。
                            </p>
                        ) : null}
                    </div>
                );
            })}
        </div>
    );
}
