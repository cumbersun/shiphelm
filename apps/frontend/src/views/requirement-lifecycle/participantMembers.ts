import type { Requirement } from '../../types/requirementWorkflow';
import { getParticipantRoleIdentity, isLegacyPmRoleKey } from '../../constants/roleConfig';

export type NodeRoleParticipantTaskNotice = {
    effect: 'create' | 'delete';
    title: string;
    description: string;
};

type ParticipantMemberPayload = {
    roleKey: string;
    users: string[];
};

export type RequirementWatcherMember = {
    userId: string;
    roleKey: string;
    username?: string;
    avatarUrl?: string;
};

export type RequirementWatcherDelta = {
    added: string[];
    removed: RequirementWatcherMember[];
};

type RoleCatalogLike = {
    roleKey?: string;
};

type CardRoleLike = {
    roleKey?: string;
};

type ArtifactProtectedCardLike = {
    id?: string;
    cardId?: string;
    nodeId?: string;
    nodeCode?: string;
    requirementNodeId?: string;
    roleKey?: string;
    roles?: CardRoleLike[];
    skipTaskGeneration?: boolean;
};

type ArtifactProtectedWorkItemLike = {
    requirementNodeId?: string;
    nodeCode?: string;
    roleKey?: string;
    artifacts?: unknown[] | null;
    finalArtifacts?: unknown[] | null;
    extra?: Record<string, unknown> | null;
};

type AddableParticipantRolesInput = {
    rolesCatalog: RoleCatalogLike[];
    visibleParticipantRoles: string[];
    toDisplayRoleKey?: (roleKey: string) => string;
};

type ParticipantRoleOption = {
    value: string;
    label: string;
};

type ArtifactProtectedRoleKeysInput = {
    cards: ArtifactProtectedCardLike[];
    workItems: ArtifactProtectedWorkItemLike[];
    resolveRoleKeys?: (card: ArtifactProtectedCardLike) => string[];
    toDisplayRoleKey?: (roleKey: string) => string;
};

type RoleNodeCountsInput = {
    cards: ArtifactProtectedCardLike[];
    resolveRoleKeys?: (card: ArtifactProtectedCardLike) => string[];
    toDisplayRoleKey?: (roleKey: string) => string;
};

type HasParticipantDraftChangesInput = {
    baselineMembers?: Requirement['members'];
    participantDraft: Record<string, string[]>;
    visibleParticipantRoles?: string[];
    enabledRoleKeys?: string[];
    toDisplayRoleKey?: (roleKey: string) => string;
};

function normalizeParticipantValue(value: unknown): string {
    if (value == null) return '';
    return String(value).trim();
}

export function isRequirementWatcherMemberGroup(
    group: NonNullable<Requirement['members']>[number],
): boolean {
    return normalizeParticipantValue(group.memberType).toUpperCase() === 'WATCHER';
}

export function getRequirementWatcherMembers(
    members?: Requirement['members'],
): RequirementWatcherMember[] {
    const byUserId = new Map<string, RequirementWatcherMember>();
    for (const group of members ?? []) {
        if (!isRequirementWatcherMemberGroup(group)) continue;
        const roleKey = normalizeParticipantValue(group.roleKey);
        for (const user of group.users ?? []) {
            const userId = normalizeParticipantValue(user.userId);
            if (!userId || byUserId.has(userId)) continue;
            byUserId.set(userId, {
                userId,
                roleKey,
                username: normalizeParticipantValue(user.username) || undefined,
                avatarUrl: normalizeParticipantValue(user.avatarUrl) || undefined,
            });
        }
    }
    return [...byUserId.values()];
}

export function buildRequirementWatcherDelta(
    baselineMembers: Requirement['members'],
    watcherIds: string[],
): RequirementWatcherDelta {
    const baseline = getRequirementWatcherMembers(baselineMembers);
    const baselineIds = new Set(baseline.map((watcher) => watcher.userId));
    const nextIds = new Set(uniqueNormalizedValues(watcherIds));
    return {
        added: [...nextIds].filter((userId) => !baselineIds.has(userId)),
        removed: baseline.filter((watcher) => !nextIds.has(watcher.userId)),
    };
}

function uniqueNormalizedValues(values: unknown[]): string[] {
    return [...new Set(values.map((value) => normalizeParticipantValue(value)).filter(Boolean))];
}

function normalizeRoleKeys(roleKeys: unknown[]): string[] {
    return uniqueNormalizedValues(roleKeys);
}

function hasWorkItemArtifacts(item: ArtifactProtectedWorkItemLike): boolean {
    return (item.artifacts?.length ?? 0) > 0 || (item.finalArtifacts?.length ?? 0) > 0;
}

function rememberCardKeys(map: Map<string, ArtifactProtectedCardLike>, card: ArtifactProtectedCardLike) {
    [
        card.id,
        card.cardId,
        card.nodeId,
        card.nodeCode,
        card.requirementNodeId,
    ].forEach((key) => {
        const normalized = normalizeParticipantValue(key);
        if (normalized) map.set(normalized, card);
    });
}

function getWorkItemCardKeys(item: ArtifactProtectedWorkItemLike): string[] {
    return normalizeRoleKeys([
        item.requirementNodeId,
        item.nodeCode,
        item.extra?.cardId,
        item.extra?.nodeId,
        item.extra?.nodeCode,
    ]);
}

function getDraftRoleKeys(
    participantDraft: Record<string, string[]>,
    visibleParticipantRoles: string[] = [],
): string[] {
    const draftKeys = Object.keys(participantDraft);
    const visibleDraftKeys = visibleParticipantRoles.filter((roleKey) => (
        Object.prototype.hasOwnProperty.call(participantDraft, roleKey)
    ));
    return normalizeRoleKeys([...draftKeys, ...visibleDraftKeys]);
}

export function buildRequirementParticipantMembers(
    roleKeys: string[],
    participantDraft: Record<string, string[]>,
): ParticipantMemberPayload[] {
    return normalizeRoleKeys(roleKeys).map((roleKey) => ({
        roleKey,
        users: uniqueNormalizedValues(participantDraft[roleKey] ?? []),
    }));
}

export function buildAddableRequirementParticipantRoles({
    rolesCatalog,
    visibleParticipantRoles,
    toDisplayRoleKey = (roleKey) => roleKey,
}: AddableParticipantRolesInput): ParticipantRoleOption[] {
    const visibleSet = new Set(
        normalizeRoleKeys(visibleParticipantRoles).map((roleKey) => getParticipantRoleIdentity(roleKey)),
    );
    const seenRoleIdentities = new Set<string>();
    return rolesCatalog.flatMap((role) => {
        const rawRoleKey = normalizeParticipantValue(role.roleKey);
        if (!rawRoleKey || isLegacyPmRoleKey(rawRoleKey)) return [];
        const roleKey = normalizeParticipantValue(toDisplayRoleKey(rawRoleKey));
        const identity = getParticipantRoleIdentity(roleKey);
        if (!identity || visibleSet.has(identity) || seenRoleIdentities.has(identity)) return [];
        seenRoleIdentities.add(identity);
        return [{ value: roleKey, label: roleKey }];
    });
}

export function buildArtifactProtectedRequirementParticipantRoleKeys({
    cards,
    workItems,
    resolveRoleKeys,
    toDisplayRoleKey = (roleKey) => roleKey,
}: ArtifactProtectedRoleKeysInput): string[] {
    const cardByKey = new Map<string, ArtifactProtectedCardLike>();
    cards.forEach((card) => rememberCardKeys(cardByKey, card));

    const protectedRoleKeys = new Set<string>();
    for (const item of workItems) {
        if (!hasWorkItemArtifacts(item)) continue;
        const relatedCard = getWorkItemCardKeys(item)
            .map((key) => cardByKey.get(key))
            .find((card): card is ArtifactProtectedCardLike => Boolean(card));
        const taskRoleKey = normalizeParticipantValue(item.roleKey);
        const fallbackRoleKeys = relatedCard
            ? normalizeRoleKeys(resolveRoleKeys?.(relatedCard) ?? [
                relatedCard.roleKey,
                ...(relatedCard.roles ?? []).map((role) => role.roleKey),
            ])
            : [];
        // A shared node's role catalog does not establish ownership of an artifact.
        // Missing task roles can only fall back to an unambiguous legacy node role.
        const rawRoleKeys = taskRoleKey ? [taskRoleKey] : fallbackRoleKeys.length === 1 ? fallbackRoleKeys : [];
        normalizeRoleKeys(rawRoleKeys)
            .map((roleKey) => normalizeParticipantValue(toDisplayRoleKey(roleKey)))
            .filter(Boolean)
            .forEach((roleKey) => protectedRoleKeys.add(roleKey));
    }

    return Array.from(protectedRoleKeys);
}

export function buildRequirementParticipantRoleNodeCounts({
    cards,
    resolveRoleKeys,
    toDisplayRoleKey = (roleKey) => roleKey,
}: RoleNodeCountsInput): Record<string, number> {
    const counts: Record<string, number> = {};
    for (const card of cards) {
        const rawRoleKeys = resolveRoleKeys?.(card) ?? [
            card.roleKey,
            ...(card.roles ?? []).map((role) => role.roleKey),
        ];
        const roleKeys = normalizeRoleKeys(rawRoleKeys)
            .map((roleKey) => normalizeParticipantValue(toDisplayRoleKey(roleKey)))
            .filter(Boolean);
        for (const roleKey of [...new Set(roleKeys)]) {
            counts[roleKey] = (counts[roleKey] ?? 0) + 1;
        }
    }
    return counts;
}

/** 会生成任务的节点角色。跳过任务生成的节点（例如快速流程「新建」）不计入。 */
export function buildTaskLinkedParticipantRoleKeys({
    cards,
    resolveRoleKeys,
    toDisplayRoleKey = (roleKey) => roleKey,
}: RoleNodeCountsInput): string[] {
    const counts = buildRequirementParticipantRoleNodeCounts({
        cards: cards.filter((card) => !card.skipTaskGeneration),
        resolveRoleKeys,
        toDisplayRoleKey,
    });
    return Object.entries(counts)
        .filter(([, count]) => count > 0)
        .map(([roleKey]) => roleKey);
}

export type ParticipantDraftState = {
    draft: Record<string, string[]>;
    visibleRoles: string[];
    labels: Record<string, string>;
    avatars: Record<string, string>;
};

type BuildParticipantDraftStateInput = {
    members?: Requirement['members'];
    enabledRoleKeys?: string[];
    fallbackRoleKeys?: string[];
    toDisplayRoleKey?: (roleKey: string) => string;
};

/** 从服务端 members / enabledRoleKeys 重建参与人 draft，供初始化与保存失败回滚共用。 */
export function buildParticipantDraftStateFromRequirement({
    members,
    enabledRoleKeys,
    fallbackRoleKeys = [],
    toDisplayRoleKey = (roleKey) => roleKey,
}: BuildParticipantDraftStateInput): ParticipantDraftState {
    const draft: Record<string, string[]> = {};
    const labels: Record<string, string> = {};
    const avatars: Record<string, string> = {};
    const visible = new Set<string>();

    for (const role of members ?? []) {
        if (isRequirementWatcherMemberGroup(role)) continue;
        const ids: string[] = [];
        for (const user of role.users ?? []) {
            const userId = normalizeParticipantValue(user.userId);
            if (!userId) continue;
            ids.push(userId);
            if (user.username?.trim()) {
                labels[userId] = user.username.trim();
            }
            if (user.avatarUrl?.trim()) {
                avatars[userId] = user.avatarUrl.trim();
            }
        }
        const displayRoleKey = normalizeParticipantValue(toDisplayRoleKey(role.roleKey));
        if (!displayRoleKey) continue;
        draft[displayRoleKey] = uniqueNormalizedValues([...(draft[displayRoleKey] ?? []), ...ids]);
        visible.add(displayRoleKey);
    }

    for (const roleKey of enabledRoleKeys ?? []) {
        const displayRoleKey = normalizeParticipantValue(toDisplayRoleKey(roleKey));
        if (!displayRoleKey) continue;
        visible.add(displayRoleKey);
        if (!Object.prototype.hasOwnProperty.call(draft, displayRoleKey)) {
            draft[displayRoleKey] = [];
        }
    }

    if (visible.size === 0) {
        for (const roleKey of fallbackRoleKeys) {
            const displayRoleKey = normalizeParticipantValue(toDisplayRoleKey(roleKey));
            if (displayRoleKey) visible.add(displayRoleKey);
        }
    }

    return {
        draft,
        visibleRoles: Array.from(visible),
        labels,
        avatars,
    };
}

/**
 * 会生成任务的节点角色，人员变动会创建或删除任务。提示只说明这次保存会触发哪一种，不让用户改操作。
 * 不生成任务的角色（例如快速需求里只挂在「新建」上的 PD）、没有节点的角色、PM/PMO，以及删掉整个角色槽，都不在这里提示。
 * 改人、加人、删人都走同一判断：有人被移除提示删除任务，只新增提示创建任务。
 */
export function describeNodeRoleParticipantTaskNotice({
    baselineMembers,
    participantDraft,
    nodeLinkedRoleKeys,
    toDisplayRoleKey = (roleKey) => roleKey,
}: {
    baselineMembers?: Requirement['members'];
    participantDraft: Record<string, string[]>;
    nodeLinkedRoleKeys: Iterable<string>;
    toDisplayRoleKey?: (roleKey: string) => string;
}): NodeRoleParticipantTaskNotice | null {
    const linked = new Set<string>();
    for (const roleKey of nodeLinkedRoleKeys) {
        const displayRoleKey = normalizeParticipantValue(toDisplayRoleKey(roleKey));
        if (!displayRoleKey || getParticipantRoleIdentity(displayRoleKey) === 'PMO') continue;
        linked.add(displayRoleKey);
    }

    let createsTask = false;
    let deletesTask = false;
    for (const roleKey of linked) {
        if (!Object.prototype.hasOwnProperty.call(participantDraft, roleKey)) continue;
        const baseline = new Set<string>();
        for (const group of baselineMembers ?? []) {
            if (isRequirementWatcherMemberGroup(group)) continue;
            if (normalizeParticipantValue(toDisplayRoleKey(group.roleKey)) !== roleKey) continue;
            for (const user of group.users ?? []) {
                const userId = normalizeParticipantValue(user.userId);
                if (userId) baseline.add(userId);
            }
        }
        const next = new Set(uniqueNormalizedValues(participantDraft[roleKey] ?? []));
        for (const userId of next) {
            if (!baseline.has(userId)) createsTask = true;
        }
        for (const userId of baseline) {
            if (!next.has(userId)) deletesTask = true;
        }
    }

    if (deletesTask) {
        return {
            effect: 'delete',
            title: '参与人员变更',
            description: '本次人员调整将删除相关任务。',
        };
    }
    if (createsTask) {
        return {
            effect: 'create',
            title: '参与人员变更',
            description: '本次人员调整将为新增参与人创建任务。',
        };
    }
    return null;
}

export function hasParticipantRoleUserChanges(
    roleKey: string,
    baselineMembers: Requirement['members'],
    participantDraft: Record<string, string[]>,
    toDisplayRoleKey: (roleKey: string) => string = (value) => value,
): boolean {
    const displayRoleKey = normalizeParticipantValue(toDisplayRoleKey(roleKey));
    if (!displayRoleKey) return false;

    const baselineUsers: string[] = [];
    for (const group of baselineMembers ?? []) {
        if (isRequirementWatcherMemberGroup(group)) continue;
        const groupDisplayRole = normalizeParticipantValue(toDisplayRoleKey(group.roleKey));
        if (groupDisplayRole !== displayRoleKey) continue;
        baselineUsers.push(...(group.users ?? []).map((user) => user.userId));
    }
    const left = uniqueNormalizedValues(baselineUsers).sort();
    const right = uniqueNormalizedValues(participantDraft[displayRoleKey] ?? []).sort();
    if (left.length !== right.length) return true;
    return left.some((userId, index) => userId !== right[index]);
}

export function hasRequirementParticipantDraftChanges({
    baselineMembers,
    participantDraft,
    visibleParticipantRoles,
    enabledRoleKeys,
    toDisplayRoleKey = (roleKey) => roleKey,
}: HasParticipantDraftChangesInput): boolean {
    const baseline = new Map<string, string[]>();
    for (const group of baselineMembers ?? []) {
        if (isRequirementWatcherMemberGroup(group)) continue;
        const rawRoleKey = normalizeParticipantValue(group.roleKey);
        const displayRoleKey = normalizeParticipantValue(toDisplayRoleKey(rawRoleKey));
        if (!displayRoleKey) continue;
        const previous = baseline.get(displayRoleKey) ?? [];
        const users = uniqueNormalizedValues((group.users ?? []).map((user) => user.userId));
        baseline.set(displayRoleKey, uniqueNormalizedValues([...previous, ...users]).sort());
    }
    for (const roleKey of enabledRoleKeys ?? []) {
        const displayRoleKey = normalizeParticipantValue(toDisplayRoleKey(roleKey));
        if (displayRoleKey && !baseline.has(displayRoleKey)) {
            baseline.set(displayRoleKey, []);
        }
    }

    const nextRoleKeys = getDraftRoleKeys(participantDraft, visibleParticipantRoles);
    const next = new Map(
        buildRequirementParticipantMembers(nextRoleKeys, participantDraft)
            .map((group) => [group.roleKey, [...group.users].sort()] as const),
    );

    if (next.size !== baseline.size) return true;
    const roleKeys = new Set<string>([...Array.from(next.keys()), ...Array.from(baseline.keys())]);
    for (const roleKey of roleKeys) {
        if (!next.has(roleKey) || !baseline.has(roleKey)) return true;
        const left = next.get(roleKey) ?? [];
        const right = baseline.get(roleKey) ?? [];
        if (left.length !== right.length) return true;
        if (left.some((userId, index) => userId !== right[index])) return true;
    }
    return false;
}
