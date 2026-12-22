import dayjs from 'dayjs';
import { hasDraftChanges } from '@/utils/formDraft';
import { isRichTextBlank } from '@/utils/richTextBlank';
import { isRequirementDescriptionTemplate } from './requirementDescriptionTemplate';

/**
 * 新建需求的本地草稿快照。
 *
 * 只收可 JSON 序列化的字段：排期日期转成 YYYY-MM-DD 字符串，附件（File）一律不进草稿。
 * 参与人角色行是表单外的独立 state，一并存下来，否则恢复出的 participants 没有对应的角色行可落。
 */
export interface RequirementCreateDraftUserOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

export interface RequirementCreateDraftSnapshot {
    values: Record<string, unknown>;
    participantRoles?: Array<{ role: string; required: boolean }>;
    /**
     * 草稿里只存了用户 ID，而用户列表是分页拉的 —— 恢复时选中的人多半不在首页里，
     * 没有这份展示信息，「资源」和关注人会退化成一串 userId。
     */
    userOptions?: RequirementCreateDraftUserOption[];
    /** 同理：关联需求的候选项来自搜索接口，不带上标题就只剩需求 ID。 */
    relatedRequirementOptions?: Array<{ value: string; label: string }>;
}

/** 会被写进草稿的表单字段。spaceId 由所在空间决定，属于 storage key 的一部分，不重复存。 */
export const REQUIREMENT_CREATE_DRAFT_FIELDS = [
    'title',
    'description',
    'priority',
    'project',
    'templateId',
    'regionalInfo',
    'infoReviewSites',
    'initiatingBusinessId',
    'leadBusinessId',
    'collaborationBusinessIds',
    'iterationId',
    'actualProposer',
    'participants',
    'watcherIds',
    'relatedRequirementIds',
] as const;

const DRAFT_DATE_FORMAT = 'YYYY-MM-DD';

/** 表单里当前被选中的所有用户 ID：各角色的资源成员 + 关注人。 */
export function collectRequirementDraftUserIds(values: Record<string, unknown>): string[] {
    const ids = new Set<string>();
    const participants = values.participants;
    if (participants && typeof participants === 'object' && !Array.isArray(participants)) {
        Object.values(participants as Record<string, unknown>).forEach((userIds) => {
            if (!Array.isArray(userIds)) return;
            userIds.forEach((userId) => {
                if (typeof userId === 'string' && userId) ids.add(userId);
            });
        });
    }
    const watcherIds = values.watcherIds;
    if (Array.isArray(watcherIds)) {
        watcherIds.forEach((userId) => {
            if (typeof userId === 'string' && userId) ids.add(userId);
        });
    }
    return [...ids];
}

/**
 * 补齐角色行。
 * participants 里出现过的角色一定要有对应的行，否则恢复出来的人没有地方显示。
 */
export function resolveRequirementDraftParticipantRoles(
    values: Record<string, unknown>,
    participantRoles?: Array<{ role: string; required: boolean }>,
): Array<{ role: string; required: boolean }> {
    const roles = [...(participantRoles ?? [])];
    const known = new Set(roles.map((item) => item.role));
    const participants = values.participants;
    if (participants && typeof participants === 'object' && !Array.isArray(participants)) {
        Object.entries(participants as Record<string, unknown>).forEach(([role, userIds]) => {
            if (known.has(role)) return;
            if (!Array.isArray(userIds) || userIds.length === 0) return;
            roles.push({ role, required: false });
            known.add(role);
        });
    }
    return roles;
}

export function toRequirementCreateDraftSnapshot(
    values: Record<string, unknown>,
    participantRoles?: Array<{ role: string; required: boolean }>,
    userOptions?: RequirementCreateDraftUserOption[],
    relatedRequirementOptions?: Array<{ value: string; label: string }>,
): RequirementCreateDraftSnapshot {
    const picked: Record<string, unknown> = {};
    for (const field of REQUIREMENT_CREATE_DRAFT_FIELDS) {
        const value = values[field];
        if (value !== undefined) picked[field] = value;
    }
    const date = values.date;
    if (date) {
        const parsed = dayjs(date as never);
        if (parsed.isValid()) picked.date = parsed.format(DRAFT_DATE_FORMAT);
    }
    const selectedUserIds = new Set(collectRequirementDraftUserIds(picked));
    const pickedUserOptions = (userOptions ?? []).filter((option) => selectedUserIds.has(option.value));
    const selectedRelatedIds = new Set(
        (Array.isArray(picked.relatedRequirementIds) ? picked.relatedRequirementIds : [])
            .filter((id): id is string => typeof id === 'string' && Boolean(id)),
    );
    // 兜底生成的 { value, label: value } 存下来没有意义，恢复时照样是一串 ID
    const pickedRelatedOptions = (relatedRequirementOptions ?? []).filter((option) => (
        option && selectedRelatedIds.has(option.value) && option.label && option.label !== option.value
    ));
    return {
        values: picked,
        participantRoles,
        ...(pickedUserOptions.length ? { userOptions: pickedUserOptions } : {}),
        ...(pickedRelatedOptions.length ? { relatedRequirementOptions: pickedRelatedOptions } : {}),
    };
}

export function fromRequirementCreateDraftSnapshot(snapshot: RequirementCreateDraftSnapshot) {
    const values: Record<string, unknown> = { ...snapshot.values };
    if (typeof values.date === 'string') {
        const parsed = dayjs(values.date, DRAFT_DATE_FORMAT);
        if (parsed.isValid()) values.date = parsed;
        else delete values.date;
    }
    return {
        values,
        participantRoles: resolveRequirementDraftParticipantRoles(values, snapshot.participantRoles),
        userOptions: (snapshot.userOptions ?? []).filter((option) => (
            option && typeof option.value === 'string' && typeof option.label === 'string'
        )),
        relatedRequirementOptions: (snapshot.relatedRequirementOptions ?? []).filter((option) => (
            option && typeof option.value === 'string' && typeof option.label === 'string'
        )),
    };
}

export function isRequirementCreateDraftSnapshot(value: unknown): value is RequirementCreateDraftSnapshot {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
    const snapshot = value as Partial<RequirementCreateDraftSnapshot>;
    if (!snapshot.values || typeof snapshot.values !== 'object' || Array.isArray(snapshot.values)) return false;
    if (snapshot.participantRoles !== undefined && !Array.isArray(snapshot.participantRoles)) return false;
    if (snapshot.userOptions !== undefined && !Array.isArray(snapshot.userOptions)) return false;
    if (snapshot.relatedRequirementOptions !== undefined && !Array.isArray(snapshot.relatedRequirementOptions)) return false;
    return true;
}

/**
 * 这份草稿值不值得恢复。
 *
 * 除了「相对默认基线有实质改动」，还要求标题或描述至少有一个填了内容：
 * 只顺手选了业务线、迭代之类的草稿恢复回来，用户既想不起来自己填过什么，
 * 又挡掉了默认值那一档（默认值反而更有用），不如直接走默认值。
 *
 * 判定为不可恢复时不删草稿——用户可能只是切走了，留着按 7 天的过期规则自然清掉。
 */
export function isRequirementCreateDraftRestorable(
    values: Record<string, unknown>,
    baseline: Record<string, unknown>,
): boolean {
    if (!hasDraftChanges(values, baseline)) return false;
    const title = typeof values.title === 'string' ? values.title.trim() : '';
    const description = typeof values.description === 'string' ? values.description : '';
    // 预填的描述模板没被改过时等同于空——只选了业务线之类的字段仍走默认值那一档
    const descriptionFilled = !isRichTextBlank(description) && !isRequirementDescriptionTemplate(description);
    return title.length > 0 || descriptionFilled;
}
