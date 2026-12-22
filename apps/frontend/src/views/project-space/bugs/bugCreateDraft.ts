import type { CreateBugFormValues } from './BugCreateModal';

/**
 * 新建 BUG 的本地草稿快照。
 *
 * 表单里存的是经办人 / 关联需求的 ID，而这两份候选列表都是分页拉的：
 * 草稿恢复时选中项多半不在首页那批里，只存 ID 会让界面显示成一串 uuid。
 * 所以连它们的展示信息一起存下来，恢复时先灌回各自的 option 缓存。
 */
export interface BugCreateDraftOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

export interface BugCreateDraftSnapshot {
    values: Partial<CreateBugFormValues>;
    assigneeOptions?: BugCreateDraftOption[];
    requirementOptions?: BugCreateDraftOption[];
}

function pickOptions(
    options: BugCreateDraftOption[] | undefined,
    selectedValues: Set<string>,
): BugCreateDraftOption[] {
    return (options ?? []).filter((option) => (
        option
        && typeof option.value === 'string'
        && typeof option.label === 'string'
        && option.label !== option.value
        && selectedValues.has(option.value)
    ));
}

export function toBugCreateDraftSnapshot(
    values: Partial<CreateBugFormValues>,
    lookups?: {
        assigneeOptions?: BugCreateDraftOption[];
        requirementOptions?: BugCreateDraftOption[];
    },
): BugCreateDraftSnapshot {
    const assigneeIds = new Set((values.assigneeUserIds ?? []).filter(Boolean));
    const requirementIds = new Set([values.requirementId].filter((id): id is string => Boolean(id)));
    const assigneeOptions = pickOptions(lookups?.assigneeOptions, assigneeIds);
    const requirementOptions = pickOptions(lookups?.requirementOptions, requirementIds);
    return {
        values,
        ...(assigneeOptions.length ? { assigneeOptions } : {}),
        ...(requirementOptions.length ? { requirementOptions } : {}),
    };
}

export function isBugCreateDraftSnapshot(value: unknown): value is BugCreateDraftSnapshot {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
    const snapshot = value as Partial<BugCreateDraftSnapshot>;
    if (!snapshot.values || typeof snapshot.values !== 'object' || Array.isArray(snapshot.values)) return false;
    if (snapshot.assigneeOptions !== undefined && !Array.isArray(snapshot.assigneeOptions)) return false;
    if (snapshot.requirementOptions !== undefined && !Array.isArray(snapshot.requirementOptions)) return false;
    return true;
}

export function toBugDraftOptionRecord(
    options: BugCreateDraftOption[] | undefined,
): Record<string, BugCreateDraftOption> {
    return Object.fromEntries((options ?? [])
        .filter((option) => option && typeof option.value === 'string' && typeof option.label === 'string')
        .map((option) => [option.value, option]));
}
