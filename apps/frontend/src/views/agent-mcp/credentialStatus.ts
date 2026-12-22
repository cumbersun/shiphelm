import type { AgentMcpCredentialItem, AgentMcpCredentialScope } from '@/api/agentMcpCredentialApi';

/** 「即将到期」的窗口：14×24 小时，与后端到期判定用的都是精确时刻，不按自然日取整。 */
export const EXPIRING_SOON_WINDOW_MS = 14 * 24 * 60 * 60 * 1000;

export type CredentialStatusKind = 'active' | 'expiring' | 'disabled' | 'expired';

export const CREDENTIAL_STATUS_LABELS: Record<CredentialStatusKind, string> = {
    active: '正常',
    expiring: '即将到期',
    disabled: '已禁用',
    expired: '已过期',
};

const STATUS_ORDER: Record<CredentialStatusKind, number> = {
    active: 0,
    expiring: 1,
    disabled: 2,
    expired: 3,
};

function parseTime(value?: string | null): number | null {
    if (!value) return null;
    const parsed = Date.parse(value);
    return Number.isFinite(parsed) ? parsed : null;
}

/**
 * 状态判定，过期优先级最高：已过期的凭证即使处于禁用态也只显示「已过期」，
 * 因为它已经不能再启用了，显示成「已禁用」会让用户以为还能恢复。
 * expires_at 为空表示历史长期有效凭证。
 */
export function resolveCredentialStatus(item: AgentMcpCredentialItem, now: number): CredentialStatusKind {
    const expiresAt = parseTime(item.expires_at);
    if (expiresAt !== null && expiresAt <= now) return 'expired';
    if (item.status !== 'active') return 'disabled';
    if (expiresAt !== null && expiresAt - now <= EXPIRING_SOON_WINDOW_MS) return 'expiring';
    return 'active';
}

export function isCredentialEnabled(status: CredentialStatusKind): boolean {
    return status === 'active' || status === 'expiring';
}

/** 永久凭证＝升级前就存在的老凭证：不占额度、删除时要给更重的提示。 */
export function isPermanentCredential(item: AgentMcpCredentialItem): boolean {
    return !item.expires_at;
}

export function hasWriteScope(scopes: AgentMcpCredentialScope[] | undefined): boolean {
    return (scopes ?? []).includes('codrive:write');
}

/** 排序：正常 → 即将到期 → 已禁用 → 已过期；同状态内按创建时间倒序。 */
export function sortCredentials(items: AgentMcpCredentialItem[], now: number): AgentMcpCredentialItem[] {
    return [...items].sort((left, right) => {
        const delta = STATUS_ORDER[resolveCredentialStatus(left, now)] - STATUS_ORDER[resolveCredentialStatus(right, now)];
        if (delta !== 0) return delta;
        return (parseTime(right.created_at) ?? 0) - (parseTime(left.created_at) ?? 0);
    });
}

export interface CredentialSummary {
    /** 未删除的凭证总数（含老的永久凭证） */
    total: number;
    /** 有到期时间的凭证数量——只有这部分计入 5 个上限，老的永久凭证不占额度 */
    dated: number;
    /** 仍可用于鉴权的数量：正常 + 即将到期 */
    enabled: number;
    /** 具有读写权限的数量（含已禁用、已过期） */
    readWrite: number;
    /** 已启用且将在 14×24 小时内到期的数量 */
    expiringSoon: number;
}

/** 统计与列表同源：不新增独立统计接口，避免两处口径漂移。 */
export function summarizeCredentials(items: AgentMcpCredentialItem[], now: number): CredentialSummary {
    return items.reduce<CredentialSummary>((summary, item) => {
        const status = resolveCredentialStatus(item, now);
        summary.total += 1;
        if (item.expires_at) summary.dated += 1;
        if (isCredentialEnabled(status)) summary.enabled += 1;
        if (hasWriteScope(item.scopes)) summary.readWrite += 1;
        if (status === 'expiring') summary.expiringSoon += 1;
        return summary;
    }, { total: 0, dated: 0, enabled: 0, readWrite: 0, expiringSoon: 0 });
}

export interface CredentialActions {
    rename: boolean;
    disable: boolean;
    enable: boolean;
    remove: boolean;
}

/** 操作矩阵：重命名与删除任何状态可用；禁用只对生效中的；重新启用只对未过期的禁用凭证。 */
export function credentialActions(status: CredentialStatusKind): CredentialActions {
    return {
        rename: true,
        disable: isCredentialEnabled(status),
        enable: status === 'disabled',
        remove: true,
    };
}

/** 有效期展示：老凭证没有到期时间，写「永久」而不是留空。 */
export function formatExpiry(item: AgentMcpCredentialItem): string {
    const expiresAt = parseTime(item.expires_at);
    if (expiresAt === null) return '永久';
    const date = new Date(expiresAt);
    const pad = (value: number) => String(value).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export interface CredentialDangerAction {
    type: 'disable' | 'delete';
    item: AgentMcpCredentialItem;
}

/**
 * 危险操作的确认文案。放在纯函数模块而不是页面组件里：
 * 页面组件会把 gate-ui 等运行时依赖一并拖进来，文案就没法单独测。
 *
 * 永久凭证里混着服务端在用的长期凭证（删了不会自动重建），说法必须更重。
 */
export function dangerActionDescription(action: CredentialDangerAction | null): string {
    if (!action) return '';
    const name = action.item.name;
    if (action.type === 'disable') {
        return `禁用后，所有使用「${name}」的客户端会立即失败。未过期前可以重新启用。`;
    }
    if (isPermanentCredential(action.item)) {
        return `「${name}」是升级前创建的长期凭证，可能有服务正在使用它。删除后不可恢复，也不会自动重建，正在使用它的客户端和服务会立即失效。确认要删除吗？`;
    }
    return `「${name}」将被永久删除且不可恢复，正在使用它的客户端会立即失效。`;
}
