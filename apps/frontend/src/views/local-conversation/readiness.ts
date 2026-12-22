import type { Capability, GatewayStatus } from './api';
import { isGatewayVersionFatal, type GatewayStatusData } from '@/api/gatewayApi';

export function needsGatewayUpgrade(gateway: GatewayStatus | undefined, local: GatewayStatusData | undefined, missingExecutionAPI: boolean) {
    // A fresh binding has no capabilities yet; absence alone is not old-version evidence.
    return isGatewayVersionFatal(local) || Boolean(local?.gateway_version && missingExecutionAPI)
        || Boolean(gateway?.online && (gateway.upgrade_required || gateway.supports_conversation_ws_v1 === false));
}

// Binding is a Backend fact; connectivity and installed tools are separate checks.
export function environmentReadiness(gateway: GatewayStatus | undefined, checked: boolean, statusError: boolean, localOnline: boolean, upgradeRequired = false, provider = 'codex', nativeStatus?: Pick<Capability, 'provider' | 'installed' | 'authentication'>, permission?: PermissionState, requireTool = true) {
    if (permission === 'prompt') return { ready: false, message: '连接本机工具时，请在浏览器弹出的权限提示中选择「允许」。', action: '检查浏览器权限' };
    if (permission === 'denied') return { ready: false, message: '浏览器已阻止访问本机工具。请开启「设备上的应用」权限。', action: '检查浏览器权限' };
    if (checked && upgradeRequired) return { ready: false, message: '当前 Codrive CLI 版本不支持本地会话执行，请先更新。更新将保留已有配置和绑定，无需卸载。', action: '更新 Codrive CLI' };
    if (statusError) return { ready: false, message: '无法获取 Codrive CLI 状态，请检查 服务连接', action: '检查连接' };
    if (!checked) return { ready: false, message: '正在检测执行环境', action: '检测中' };
    if (!gateway?.gateway_id) return { ready: false, message: '首次使用，请配置这台电脑的执行环境。', action: '配置环境' };
    if (!gateway.online) return { ready: false, message: localOnline ? 'Codrive CLI 本机服务可访问，但尚未连接平台，请检查网络和平台地址' : 'Codrive CLI 已绑定，但当前离线，请启动本机服务', action: '检查连接' };
    if (gateway.upgrade_required || !gateway.supports_conversation_ws_v1) return { ready: false, message: 'Codrive CLI 缺少会话能力，请升级后重启', action: '更新 Codrive CLI' };
    if (!localOnline) return { ready: false, message: 'Codrive CLI 已绑定，浏览器暂时无法访问本机工作目录', action: '检查本机连接' };
    if (!requireTool) return { ready: true, message: '', action: '' };
    const capability = gateway.provider_capabilities?.find(item => item.provider === provider);
    const observed = nativeStatus?.provider === provider ? nativeStatus : undefined;
    const name = provider === 'claude' ? 'Claude Code' : provider === 'cursor' ? 'Cursor' : 'Codex';
    const auth = observed?.authentication ?? capability?.authentication;
    const state = auth?.error_code ? undefined : auth?.state;
    if (!(observed?.installed ?? capability?.installed) || state === 'not_installed') return { ready: false, message: `${name} CLI 尚未安装。请先安装。`, action: '检查安装', toolWarning: '未安装' };
    const login = state ?? (supportsProviderSetup(gateway, provider) ? capability?.setup?.authentication_state : undefined);
    if (login === 'login_required' || login === 'expired') return { ready: false, message: `${name} CLI ${login === 'expired' ? '登录已过期' : '尚未登录'}。请先登录。`, action: '登录工具', toolWarning: login === 'expired' ? '登录已过期' : '未登录' };
    return { ready: true, message: '', action: '' };
}

export function supportsProviderSetup(gateway: GatewayStatus | undefined, provider: string): boolean {
    return !!gateway?.supports_provider_setup_v1 && !!gateway.setup_providers?.includes(provider)
        && gateway.provider_capabilities?.some(item => item.provider === provider && item.setup?.protocol_version === 1 && item.setup.actions.includes('prepare'));
}

export function cursorReadinessMessage(capability?: Capability): string {
    return capability?.installed ? 'Cursor CLI 已安装，可以发送消息' : '未检测到 Cursor CLI，请安装后重新检查';
}

export function claudeReadinessMessage(capability?: Capability): string {
    return capability?.installed ? 'Claude Code CLI 已安装，可以发送消息' : '未检测到 Claude Code CLI，请安装后重新检查';
}
