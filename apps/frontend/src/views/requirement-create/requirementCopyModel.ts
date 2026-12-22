import {
    getParticipantRoleIdentity,
    INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES,
} from '@/constants/roleConfig';
import type { Requirement, RequirementMemberUser } from '@/types/requirementWorkflow';

export interface CreateRequirementInitialUserOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

export interface CreateRequirementInitialValues {
    title?: string;
    description?: string;
    spaceId?: string;
    projectId?: string;
    templateId?: string;
    regionalInfo?: Requirement['regionalInfo'];
    infoReviewSites?: string[];
    priority?: Requirement['priority'];
    initiatingBusinessId?: string;
    leadBusinessId?: string;
    collaborationBusinessIds?: string[];
    iterationId?: string;
    expectedGoLive?: string | number | null;
    actualProposer?: string | null;
    participantRoles?: Array<{ role: string; required: boolean }>;
    participants?: Record<string, string[]>;
    watcherIds?: string[];
    userOptions?: CreateRequirementInitialUserOption[];
    relatedRequirements?: NonNullable<Requirement['relatedRequirements']>;
}

function normalizeValue(value: unknown): string {
    return value == null ? '' : String(value).trim();
}

function getMemberUserId(user: RequirementMemberUser): string {
    return normalizeValue(user.userId || user.id);
}

function isWatcherMemberGroup(memberType: unknown): boolean {
    return normalizeValue(memberType).toUpperCase() === 'WATCHER';
}

function appendUnique(target: string[], values: string[]) {
    const seen = new Set(target);
    values.forEach((value) => {
        if (!value || seen.has(value)) return;
        seen.add(value);
        target.push(value);
    });
}

/** 将需求详情映射为新建需求允许预填的白名单字段。 */
export function buildRequirementCopyInitialValues(requirement: Requirement): CreateRequirementInitialValues {
    const roleOrder: string[] = [];
    const roleRequired = new Map<string, boolean>();
    const participants: Record<string, string[]> = {};
    const watcherIds: string[] = [];
    const usersById = new Map<string, CreateRequirementInitialUserOption>();

    const rememberRole = (rawRole: string, required = false) => {
        const role = getParticipantRoleIdentity(rawRole);
        if (!role) return '';
        if (!roleRequired.has(role)) roleOrder.push(role);
        roleRequired.set(role, roleRequired.get(role) || required);
        participants[role] ??= [];
        return role;
    };
    const rememberUser = (user: RequirementMemberUser) => {
        const value = getMemberUserId(user);
        if (!value) return '';
        usersById.set(value, {
            value,
            label: normalizeValue(user.username || user.userKey) || value,
            avatarUrl: normalizeValue(user.avatarUrl) || undefined,
        });
        return value;
    };

    INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES.forEach(({ role, required }) => {
        rememberRole(role, required);
    });
    (requirement.enabledRoleKeys ?? []).forEach((role) => rememberRole(role));
    Object.keys(requirement.participants ?? {}).forEach((rawRole) => {
        // participants 是用于展示的人员名称，members 才包含表单提交所需的用户 ID。
        // 两者同时写入会让同一个人以“名称 + ID”重复选中。
        rememberRole(rawRole);
    });
    (requirement.members ?? []).forEach((member) => {
        const memberUserIds = (member.users ?? []).map(rememberUser).filter(Boolean);
        if (isWatcherMemberGroup(member.memberType)) {
            appendUnique(watcherIds, memberUserIds);
            return;
        }
        const role = rememberRole(member.roleKey);
        if (role) appendUnique(participants[role], memberUserIds);
    });

    return {
        title: requirement.title ?? '',
        description: requirement.description ?? '',
        spaceId: normalizeValue(requirement.spaceId) || undefined,
        projectId: normalizeValue(requirement.projectId) || undefined,
        templateId: normalizeValue(requirement.templateId) || undefined,
        ...(requirement.regionalInfo ? {
            regionalInfo: { ...requirement.regionalInfo },
            infoReviewSites: [...(requirement.infoReviewSites ?? [])],
        } : {}),
        priority: requirement.priority,
        initiatingBusinessId: normalizeValue(requirement.businessId) || undefined,
        leadBusinessId: normalizeValue(requirement.leadBusinessId) || undefined,
        collaborationBusinessIds: (requirement.businessIds ?? []).map(normalizeValue).filter(Boolean),
        iterationId: normalizeValue(requirement.iterationId) || undefined,
        expectedGoLive: requirement.expectedGoLive,
        actualProposer: requirement.actualProposer,
        participantRoles: roleOrder.map((role) => ({ role, required: roleRequired.get(role) ?? false })),
        participants,
        watcherIds,
        userOptions: [...usersById.values()],
        relatedRequirements: requirement.relatedRequirements ?? [],
    };
}
