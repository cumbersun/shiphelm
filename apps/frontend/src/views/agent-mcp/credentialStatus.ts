import type { AgentMcpCredentialItem } from '@/api/agentMcpCredentialApi';

/** 「即将到期」窗口：14×24 小时。 */
export const EXPIRING_SOON_WINDOW_MS = 14 * 24 * 60 * 60 * 1000;

export type CredentialStatusKind = 'active' | 'expiring' | 'revoked' | 'expired';

export const CREDENTIAL_STATUS_LABELS: Record<CredentialStatusKind, string> = {
    active: '生效中',
    expiring: '即将到期',
    revoked: '已撤销',
    expired: '已过期',
};

const STATUS_ORDER: Record<CredentialStatusKind, number> = {
    active: 0,
    expiring: 1,
    expired: 2,
    revoked: 3,
};

function parseTime(value?: string | null): number | null {
    if (!value) return null;
    const parsed = Date.parse(value);
    return Number.isFinite(parsed) ? parsed : null;
}

/**
 * 状态判定：
 * 1. 已撤销优先级最高（撤销后不可恢复）；
 * 2. 已过期次之；
 * 3. 14 天内到期为「即将到期」；
 * 4. 其余为「生效中」。
 */
export function resolveCredentialStatus(item: AgentMcpCredentialItem, now: number): CredentialStatusKind {
    if (item.status === 'revoked' || Boolean(item.revoked_at)) return 'revoked';
    const expiresAt = parseTime(item.expires_at);
    if (item.status === 'expired' || (expiresAt !== null && expiresAt <= now)) return 'expired';
    if (expiresAt !== null && expiresAt - now <= EXPIRING_SOON_WINDOW_MS) return 'expiring';
    return 'active';
}

export function isCredentialActive(status: CredentialStatusKind): boolean {
    return status === 'active' || status === 'expiring';
}

/** 排序：生效中 → 即将到期 → 已过期 → 已撤销；同状态内按创建时间倒序。 */
export function sortCredentials(items: AgentMcpCredentialItem[], now: number): AgentMcpCredentialItem[] {
    return [...items].sort((left, right) => {
        const delta = STATUS_ORDER[resolveCredentialStatus(left, now)] - STATUS_ORDER[resolveCredentialStatus(right, now)];
        if (delta !== 0) return delta;
        return (parseTime(right.created_at) ?? 0) - (parseTime(left.created_at) ?? 0);
    });
}

export interface CredentialSummary {
    /** 全部个人 Token 数量（含已撤销/已过期记录） */
    total: number;
    /** 生效中（含即将到期），计入每用户活跃 Token 上限 */
    active: number;
    /** 已撤销数量 */
    revoked: number;
    /** 限制了指定空间作用域的数量 */
    scoped: number;
    /** 14 天内即将到期的生效 Token 数量 */
    expiringSoon: number;
}

export function summarizeCredentials(items: AgentMcpCredentialItem[], now: number): CredentialSummary {
    return items.reduce<CredentialSummary>((summary, item) => {
        const status = resolveCredentialStatus(item, now);
        summary.total += 1;
        if (isCredentialActive(status)) summary.active += 1;
        if (status === 'revoked') summary.revoked += 1;
        if ((item.space_ids?.length ?? 0) > 0) summary.scoped += 1;
        if (status === 'expiring') summary.expiringSoon += 1;
        return summary;
    }, { total: 0, active: 0, revoked: 0, scoped: 0, expiringSoon: 0 });
}

export interface CredentialActions {
    rotate: boolean;
    revoke: boolean;
}

/** 只有生效中/即将到期的 Token 允许轮换或撤销；已撤销和已过期 Token 不可再轮换。 */
export function credentialActions(status: CredentialStatusKind): CredentialActions {
    const active = isCredentialActive(status);
    return {
        rotate: active,
        revoke: active,
    };
}

export function formatTimestamp(value?: string | null, fallback = '—'): string {
    const parsed = parseTime(value);
    if (parsed === null) return fallback;
    const date = new Date(parsed);
    const pad = (v: number) => String(v).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function formatExpiry(item: AgentMcpCredentialItem): string {
    return formatTimestamp(item.expires_at, '无到期时间');
}

export function formatScopeSummary(spaceIds: string[] | undefined): string {
    if (!spaceIds || spaceIds.length === 0) return '全部授权空间';
    if (spaceIds.length === 1) return `空间 ${spaceIds[0]}`;
    return `${spaceIds.length} 个指定空间`;
}

export interface CredentialDangerAction {
    type: 'rotate' | 'revoke';
    item: AgentMcpCredentialItem;
}

export function dangerActionDescription(action: CredentialDangerAction | null): string {
    if (!action) return '';
    const name = action.item.name;
    if (action.type === 'rotate') {
        return `轮换「${name}」后，旧 Token 将立即失效，系统会签发一个新 Token 且仅在此弹窗中展示一次明文。请及时更新已配置的 IDE / MCP 客户端。`;
    }
    return `撤销「${name}」后不可恢复，所有使用该 Token 的 IDE / MCP 客户端将立即失去访问权限。`;
}
