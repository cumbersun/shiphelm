import { isGatewayVersionFatal, type GatewayStatusData } from '@/api/gatewayApi';
import type { Capability, GatewayStatus } from '@/views/local-conversation/api';

export type ConnectionEntry = 'menu' | 'execution';
export type ConnectionStage = 'checking' | 'platform-error' | 'install' | 'start' | 'browser' | 'network' | 'upgrade' | 'disabled' | 'bind' | 'tools';
export interface ConnectionSnapshot {
    entry: ConnectionEntry;
    checked: boolean;
    platformError?: boolean;
    localStatus?: GatewayStatusData;
    localOnline: boolean;
    permission?: PermissionState;
    knownInstalled?: boolean;
    gateway?: GatewayStatus;
    upgradeRequired?: boolean;
}

export function needsBrowserPermission(permission?: PermissionState) {
    return permission === 'denied' || permission === 'prompt';
}

// Across environments the Gateway can allow the environment probe while denying status and directory reads.
export function canCheckGatewayEnvironment(localStatus: GatewayStatusData | undefined, localOnline: boolean, permission?: PermissionState, environmentResponded = false) {
    return !needsBrowserPermission(permission) && (!!localStatus || localOnline || environmentResponded);
}

/** Local reachability, menu enablement and account binding are independent facts. */
export function connectionStage(value: ConnectionSnapshot): ConnectionStage {
    if (needsBrowserPermission(value.permission)) return 'browser';
    if (!value.checked) return 'checking';
    const reachable = !!value.localStatus;
    if (value.entry === 'execution' && value.platformError) return 'platform-error';
    if (value.upgradeRequired || isGatewayVersionFatal(value.localStatus)) return 'upgrade';
    if (!reachable && !value.localOnline) {
        if (value.gateway?.online) return 'browser';
        return value.gateway?.gateway_id || value.knownInstalled ? 'start' : 'install';
    }
    if (value.entry === 'menu') return value.localStatus?.enabled ? 'tools' : 'disabled';
    if (!value.gateway?.gateway_id) return 'bind';
    if (!value.gateway.online) return 'network';
    if (!value.localOnline) return 'browser';
    return 'tools';
}

/** Setup completion requires availability; installation alone is not an execution check. */
export function gatewayToolReadinessMessage(provider: string, capability?: Capability): string {
    const name = provider === 'claude' ? 'Claude Code' : provider === 'cursor' ? 'Cursor' : 'Codex';
    if (!capability?.installed) return `未检测到 ${name} CLI，请安装后重新检查`;
    if (!capability.available) return `${name} CLI 已安装，请检查登录或配置后重新检测。`;
    return `${name} 已就绪，可以执行`;
}
