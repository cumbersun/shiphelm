import type { RequirementMemberRole } from '@/types/requirementWorkflow';
import type { BugCreateAssigneeOption } from './BugCreateSidebar';

/**
 * 所属端 × 经办人（REQ-4156 §2.3.1 简化版，纯前端）：
 * 从关联需求的 DEV 成员里，按名字 / 账号里的端标识（如 Wick-fe → FE）匹配所属端，命中的全部预填为经办人。
 */

export function extractRequirementDevOptions(members?: RequirementMemberRole[]): BugCreateAssigneeOption[] {
    const options = new Map<string, BugCreateAssigneeOption>();
    for (const role of members ?? []) {
        if (role.roleKey.trim().toUpperCase() !== 'DEV') continue;
        for (const user of role.users ?? []) {
            const value = user.userId?.trim() || user.id?.trim();
            if (!value || options.has(value)) continue;
            const username = user.username?.trim() || user.userKey?.trim() || value;
            options.set(value, {
                value,
                label: `${username}${user.userKey && user.userKey !== username ? ` (${user.userKey})` : ''}`,
                avatarUrl: user.avatarUrl,
            });
        }
    }
    return Array.from(options.values());
}

/** 端 → 名字里的额外标识：iOS / Android 的开发名字常写 App。BE 与 Web 各自只匹配自己的标识。 */
const CLIENT_TYPE_EXTRA_ALIASES: Record<string, readonly string[]> = {
    ios: ['app'],
    android: ['app'],
};

function nameTokens(text: string): Set<string> {
    return new Set(text.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean));
}

/** 返回名字 / 账号里带有任一已选所属端标识（枚举 key、label 或额外别名）的 DEV 用户 ID，保持成员顺序。 */
export function matchDevAssigneesByClientType(
    devs: BugCreateAssigneeOption[],
    clientTypes: readonly string[] | undefined,
    clientTypeOptions: ReadonlyArray<{ value: string; label: string }>,
): string[] {
    const aliases = new Set<string>();
    for (const clientType of clientTypes ?? []) {
        const key = clientType.trim().toLowerCase();
        if (!key) continue;
        aliases.add(key);
        for (const extra of CLIENT_TYPE_EXTRA_ALIASES[key] ?? []) aliases.add(extra);
        const label = clientTypeOptions.find((option) => option.value === clientType)?.label?.trim().toLowerCase();
        if (label) aliases.add(label);
    }
    if (aliases.size === 0) return [];
    return devs
        .filter((dev) => {
            const tokens = nameTokens(dev.label);
            for (const alias of aliases) {
                if (tokens.has(alias)) return true;
            }
            return false;
        })
        .map((dev) => dev.value);
}

/** 按所属端自动带出经办人：只有恰好匹配到 1 个 DEV 时才返回，0 人或多人都不自动填（留空）。 */
export function pickUniqueDevAssignee(
    devs: BugCreateAssigneeOption[],
    clientTypes: readonly string[] | undefined,
    clientTypeOptions: ReadonlyArray<{ value: string; label: string }>,
): string | null {
    const matched = matchDevAssigneesByClientType(devs, clientTypes, clientTypeOptions);
    return matched.length === 1 ? matched[0] : null;
}

/**
 * 所属端变化后经办人怎么变：唯一匹配 → 填这个人；0 人或多人 → 若当前经办人正是上一次自动带出的就清空，
 * 用户手动选的保留。返回 `next` 为 null 表示不改经办人；`autoAssigneeId` 为新的「自动带出」记录。
 */
export function resolveAutoAssigneeOnClientTypeChange({
    devs,
    clientTypes,
    clientTypeOptions,
    currentAssigneeIds,
    autoAssigneeId,
}: {
    devs: BugCreateAssigneeOption[];
    clientTypes: readonly string[] | undefined;
    clientTypeOptions: ReadonlyArray<{ value: string; label: string }>;
    currentAssigneeIds: readonly string[] | undefined;
    autoAssigneeId: string | null;
}): { next: string[] | null; autoAssigneeId: string | null } {
    const matched = pickUniqueDevAssignee(devs, clientTypes, clientTypeOptions);
    if (matched) return { next: [matched], autoAssigneeId: matched };
    const current = currentAssigneeIds ?? [];
    const currentIsAuto = current.length === 1 && current[0] === autoAssigneeId;
    return currentIsAuto ? { next: [], autoAssigneeId: null } : { next: null, autoAssigneeId };
}
