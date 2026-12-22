export const REQUIREMENT_TABLE_TITLE_COLUMN_KEY = 'title';

export const REQUIREMENT_TABLE_ALL_COLUMN_KEYS = [
    REQUIREMENT_TABLE_TITLE_COLUMN_KEY,
    'projectName',
    'status',
    'priority',
    'PM',
    'PD',
    'DEV',
    'QC',
    'updatedAt',
] as const;

export type RequirementTableColumnKey = typeof REQUIREMENT_TABLE_ALL_COLUMN_KEYS[number];

export const DEFAULT_REQUIREMENT_TABLE_VISIBLE_COLUMN_KEYS: RequirementTableColumnKey[] = [
    REQUIREMENT_TABLE_TITLE_COLUMN_KEY,
    'projectName',
    'status',
    'priority',
    'PM',
    'PD',
    'updatedAt',
];

export const SERVER_SORTABLE_REQUIREMENT_TABLE_COLUMN_KEYS = [
    'status',
    'priority',
    'updatedAt',
] as const;

export type RequirementTableServerSortableColumnKey = typeof SERVER_SORTABLE_REQUIREMENT_TABLE_COLUMN_KEYS[number];

export const DEFAULT_REQUIREMENT_TABLE_COLUMN_WIDTHS: Record<RequirementTableColumnKey, number> = {
    title: 360,
    projectName: 180,
    status: 100,
    priority: 90,
    PM: 160,
    PD: 160,
    DEV: 180,
    QC: 140,
    updatedAt: 160,
};

const REQUIREMENT_TABLE_COLUMN_MIN_WIDTHS: Record<RequirementTableColumnKey, number> = {
    title: 220,
    projectName: 120,
    status: 88,
    priority: 82,
    PM: 96,
    PD: 96,
    DEV: 96,
    QC: 96,
    updatedAt: 140,
};

const REQUIREMENT_TABLE_COLUMN_MAX_WIDTHS: Record<RequirementTableColumnKey, number> = {
    title: 640,
    projectName: 360,
    status: 180,
    priority: 160,
    PM: 320,
    PD: 320,
    DEV: 360,
    QC: 320,
    updatedAt: 260,
};

const REQUIREMENT_TABLE_CONFIG_STORAGE_PREFIX = 'aicp.dashboard.requirement-table-config.v1';
const REQUIREMENT_TABLE_DEV_COMPATIBLE_ROLE_KEYS = new Set(['DEV', 'FE', 'WBE']);
// PMO 是当前角色 key，PM 是历史遗留 key（见 roleConfig.ts 的 isLegacyPmRoleKey/getParticipantRoleIdentity），
// 后端查询引擎按 upper(role_key) IN ('PMO','PM') 同等对待——这里必须同步，否则 PM 列渲染不出 PMO 参与人。
const REQUIREMENT_TABLE_PM_COMPATIBLE_ROLE_KEYS = new Set(['PM', 'PMO']);

export type RequirementTableConfig = {
    visibleColumnKeys: RequirementTableColumnKey[];
    columnOrder: RequirementTableColumnKey[];
    columnWidths: Record<RequirementTableColumnKey, number>;
};

export type RequirementTableConfigInput = {
    visibleColumnKeys?: unknown;
    columnOrder?: unknown;
    columnWidths?: unknown;
};

export type RequirementTableRoleMemberUser = {
    userId?: string;
    userKey?: string;
    username?: string;
    avatarUrl?: string;
};

export type RequirementTableRoleMember = {
    roleKey?: string;
    users?: RequirementTableRoleMemberUser[];
};

export function buildRequirementTableStorageKey(userId?: string | null) {
    const suffix = String(userId ?? '').trim() || 'anonymous';
    return `${REQUIREMENT_TABLE_CONFIG_STORAGE_PREFIX}.${suffix}`;
}

export function normalizeRequirementTableConfig(input?: RequirementTableConfigInput | null): RequirementTableConfig {
    const visibleColumnKeys = normalizeVisibleColumnKeys(input?.visibleColumnKeys);
    const columnOrder = normalizeColumnOrder(input?.columnOrder);
    const columnWidths = normalizeColumnWidths(input?.columnWidths);

    return {
        visibleColumnKeys,
        columnOrder,
        columnWidths,
    };
}

export function moveRequirementTableColumn(
    columnOrder: readonly string[],
    activeKey: string,
    targetKey: string,
): RequirementTableColumnKey[] {
    if (
        activeKey === REQUIREMENT_TABLE_TITLE_COLUMN_KEY ||
        targetKey === REQUIREMENT_TABLE_TITLE_COLUMN_KEY ||
        activeKey === targetKey ||
        !isRequirementTableColumnKey(activeKey) ||
        !isRequirementTableColumnKey(targetKey)
    ) {
        return normalizeColumnOrder(columnOrder);
    }

    const current = normalizeColumnOrder(columnOrder).filter((key) => key !== REQUIREMENT_TABLE_TITLE_COLUMN_KEY);
    const movableActiveKey = activeKey as typeof current[number];
    const movableTargetKey = targetKey as typeof current[number];
    const fromIndex = current.indexOf(movableActiveKey);
    const toIndex = current.indexOf(movableTargetKey);
    if (fromIndex < 0 || toIndex < 0) {
        return normalizeColumnOrder(columnOrder);
    }

    const next = [...current];
    const [moved] = next.splice(fromIndex, 1);
    next.splice(toIndex, 0, moved);
    return [REQUIREMENT_TABLE_TITLE_COLUMN_KEY, ...next];
}

export function clampRequirementTableColumnWidth(key: RequirementTableColumnKey, width: number) {
    const minWidth = REQUIREMENT_TABLE_COLUMN_MIN_WIDTHS[key];
    const maxWidth = REQUIREMENT_TABLE_COLUMN_MAX_WIDTHS[key];
    if (!Number.isFinite(width)) return DEFAULT_REQUIREMENT_TABLE_COLUMN_WIDTHS[key];
    return Math.min(maxWidth, Math.max(minWidth, Math.round(width)));
}

export function isRequirementTableColumnKey(value: string): value is RequirementTableColumnKey {
    return (REQUIREMENT_TABLE_ALL_COLUMN_KEYS as readonly string[]).includes(value);
}

export function getRequirementTableRoleUserNames(
    members: RequirementTableRoleMember[] | undefined,
    roleKey: RequirementTableColumnKey,
) {
    const targetRoleKey = roleKey.trim().toUpperCase();
    const names: string[] = [];
    const seen = new Set<string>();

    for (const member of members ?? []) {
        const memberRoleKey = String(member.roleKey ?? '').trim().toUpperCase();
        if (!isRequirementTableRoleKeyMatch(memberRoleKey, targetRoleKey)) continue;

        for (const user of member.users ?? []) {
            const name = user.username || user.userKey || user.userId;
            const identity = user.userId || user.userKey || user.username;
            if (!name || !identity || seen.has(identity)) continue;

            seen.add(identity);
            names.push(name);
        }
    }

    return names;
}

export type RequirementTableRoleUser = {
    name: string;
    avatarUrl?: string;
};

export function getRequirementTableRoleUsers(
    members: RequirementTableRoleMember[] | undefined,
    roleKey: RequirementTableColumnKey,
): RequirementTableRoleUser[] {
    const targetRoleKey = roleKey.trim().toUpperCase();
    const result: RequirementTableRoleUser[] = [];
    const seen = new Set<string>();

    for (const member of members ?? []) {
        const memberRoleKey = String(member.roleKey ?? '').trim().toUpperCase();
        if (!isRequirementTableRoleKeyMatch(memberRoleKey, targetRoleKey)) continue;

        for (const user of member.users ?? []) {
            const name = user.username || user.userKey || user.userId;
            const identity = user.userId || user.userKey || user.username;
            if (!name || !identity || seen.has(identity)) continue;

            seen.add(identity);
            result.push({ name, avatarUrl: user.avatarUrl?.trim() || undefined });
        }
    }

    return result;
}

function isRequirementTableRoleKeyMatch(memberRoleKey: string, targetRoleKey: string) {
    if (memberRoleKey === targetRoleKey) return true;
    if (targetRoleKey === 'DEV') return REQUIREMENT_TABLE_DEV_COMPATIBLE_ROLE_KEYS.has(memberRoleKey);
    if (targetRoleKey === 'PM') return REQUIREMENT_TABLE_PM_COMPATIBLE_ROLE_KEYS.has(memberRoleKey);
    return false;
}

function normalizeVisibleColumnKeys(value: unknown): RequirementTableColumnKey[] {
    if (!Array.isArray(value)) {
        return [...DEFAULT_REQUIREMENT_TABLE_VISIBLE_COLUMN_KEYS];
    }

    const visible = uniqueKnownColumnKeys(value);
    const withoutTitle = visible.filter((key) => key !== REQUIREMENT_TABLE_TITLE_COLUMN_KEY);
    return [REQUIREMENT_TABLE_TITLE_COLUMN_KEY, ...withoutTitle];
}

function normalizeColumnOrder(value: unknown): RequirementTableColumnKey[] {
    const requestedOrder = Array.isArray(value) ? uniqueKnownColumnKeys(value) : [];
    const orderedWithoutTitle = requestedOrder.filter((key) => key !== REQUIREMENT_TABLE_TITLE_COLUMN_KEY);
    const requestedSet = new Set(orderedWithoutTitle);
    const remaining = REQUIREMENT_TABLE_ALL_COLUMN_KEYS.filter(
        (key) => key !== REQUIREMENT_TABLE_TITLE_COLUMN_KEY && !requestedSet.has(key),
    );

    return [REQUIREMENT_TABLE_TITLE_COLUMN_KEY, ...orderedWithoutTitle, ...remaining];
}

function normalizeColumnWidths(value: unknown): Record<RequirementTableColumnKey, number> {
    const raw = isRecord(value) ? value : {};
    const widths = {} as Record<RequirementTableColumnKey, number>;

    for (const key of REQUIREMENT_TABLE_ALL_COLUMN_KEYS) {
        const width = raw[key];
        widths[key] = typeof width === 'number'
            ? clampRequirementTableColumnWidth(key, width)
            : DEFAULT_REQUIREMENT_TABLE_COLUMN_WIDTHS[key];
    }

    return widths;
}

function uniqueKnownColumnKeys(values: unknown[]): RequirementTableColumnKey[] {
    const seen = new Set<RequirementTableColumnKey>();
    const result: RequirementTableColumnKey[] = [];

    for (const value of values) {
        if (typeof value !== 'string' || !isRequirementTableColumnKey(value) || seen.has(value)) {
            continue;
        }
        seen.add(value);
        result.push(value);
    }

    return result;
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}
