// 需求流程节点的「可见性」判定。
//
// ⚠️ 规则的真源已经搬到后端：apps/backend/internal/logic/requirement_flow_visibility.go
//
// 为什么搬：这套规则原来只住在本文件里，后端把全量节点连同 enabledRoleKeys 一起吐出来，
// 由页面自己算哪些该显示。页面是唯一消费者时这没问题；但现在 Abee/Agent 也要读同一份
// 需求数据（走 MCP 工具），它拿不到本文件的逻辑，于是把用户根本没启用的节点当成"待处理"，
// 回答"这条需求卡在哪"时指向了压根不存在的节点——2026-08-20 实测：REQ-1861 只启用了
// PD验收和收益评估，Abee 却报"卡在 V1 技术架构预研"。
//
// 一条业务规则有两个消费者，却只实现在其中一个消费者里，另一个必然跟它漂移。
// 所以规则下沉到后端，两端共用一份。
//
// 现在的做法：后端在每张卡片上返回 `visible` 字段，本文件**优先采信它**；
// 只有后端没给这个字段时（老接口、缓存的旧数据、单测桩数据）才回落到下面的本地实现。
// 回落分支是过渡期的安全网，等确认线上稳定后可以整段删掉。
//
// 👉 如果你发现页面显示和这里的判定对不上，**不要在前端加补丁绕过去**——那样两端又会分裂。
//    直接找 Jory（Codriver AI 负责人）改后端那一份，一处改、两端生效。有不明白的也找他。

type RoleCatalogLike = {
    roleId?: string;
    roleKey?: string;
    category?: string | null;
};

type RequirementMemberLike = {
    roleKey?: string;
    memberType?: string;
    users?: Array<{
        id?: string;
        userId?: string;
        userKey?: string;
        username?: string;
    }>;
};

type RequirementParticipantLike = Record<string, string[] | undefined>;

type RequirementRoleSource = {
    members?: RequirementMemberLike[];
    participants?: RequirementParticipantLike;
    enabledRoleKeys?: string[];
};

type FlowCardRoleLike = {
    roleId?: string;
    roleKey?: string;
    roleName?: string;
};

export type RequirementFlowCardLike = {
    nodeCode?: string;
    integrationType?: string;
    roleKey?: string;
    roles?: FlowCardRoleLike[];
    series?: string;
    skipTaskGeneration?: boolean;
    /** 后端算好的可见性（真源见 requirement_flow_visibility.go）。存在时以它为准。 */
    visible?: boolean;
};

/** 产品已取消翻译流程节点；兼容存量模板数据，前端不再渲染该节点。 */
export function isTranslationFlowCard(card: RequirementFlowCardLike): boolean {
    return normalizeRawRoleKey(card.nodeCode) === 'TRANSLATION'
        || normalizeRawRoleKey(card.integrationType) === 'TRANSFLOW';
}

function normalizeRawRoleKey(roleKey: unknown): string {
    return String(roleKey ?? '').trim().toUpperCase();
}

function hasMemberUsers(users: RequirementMemberLike['users']): boolean {
    return (users ?? []).some((user) => (
        Boolean(user.userId?.trim())
        || Boolean(user.id?.trim())
        || Boolean(user.username?.trim())
        || Boolean(user.userKey?.trim())
    ));
}

function hasParticipantUsers(users: string[] | undefined): boolean {
    return (users ?? []).some((name) => {
        const trimmed = String(name ?? '').trim();
        return trimmed !== '' && trimmed !== '-';
    });
}

function buildRoleCatalogMaps(roleCatalog: RoleCatalogLike[]) {
    const roleKeyByRoleId = new Map<string, string>();
    for (const role of roleCatalog) {
        const roleKey = normalizeRawRoleKey(role.roleKey);
        if (!roleKey) continue;
        if (role.roleId?.trim()) {
            roleKeyByRoleId.set(role.roleId.trim(), roleKey);
        }
    }
    return { roleKeyByRoleId };
}

function normalizeRequirementRoleKey(roleKey: unknown): string {
    return normalizeRawRoleKey(roleKey);
}

export function buildRequirementActiveRoleKeys(
    requirement: RequirementRoleSource,
    _roleCatalog: RoleCatalogLike[] = [],
): Set<string> {
    const activeRoles = new Set<string>();
    for (const roleKey of requirement.enabledRoleKeys ?? []) {
        const normalizedRoleKey = normalizeRequirementRoleKey(roleKey);
        if (normalizedRoleKey) activeRoles.add(normalizedRoleKey);
    }
    for (const member of requirement.members ?? []) {
        if (normalizeRawRoleKey(member.memberType) === 'WATCHER') continue;
        if (!hasMemberUsers(member.users)) continue;
        const roleKey = normalizeRequirementRoleKey(member.roleKey);
        if (roleKey) activeRoles.add(roleKey);
    }
    for (const [roleKey, users] of Object.entries(requirement.participants ?? {})) {
        if (!hasParticipantUsers(users)) continue;
        const normalizedRoleKey = normalizeRequirementRoleKey(roleKey);
        if (normalizedRoleKey) activeRoles.add(normalizedRoleKey);
    }
    return activeRoles;
}

export function getRequirementFlowCardRoleKeys(
    card: RequirementFlowCardLike,
    roleCatalog: RoleCatalogLike[] = [],
): string[] {
    const { roleKeyByRoleId } = buildRoleCatalogMaps(roleCatalog);
    const rawRoleKeys = new Set<string>();
    for (const role of card.roles ?? []) {
        const rawRoleKey = normalizeRawRoleKey(role.roleKey) || (role.roleId ? roleKeyByRoleId.get(role.roleId.trim()) ?? '' : '');
        if (rawRoleKey) rawRoleKeys.add(rawRoleKey);
    }
    const nodeRoleKey = normalizeRawRoleKey(card.roleKey);
    if (nodeRoleKey) rawRoleKeys.add(nodeRoleKey);
    return Array.from(rawRoleKeys)
        .map((roleKey) => normalizeRequirementRoleKey(roleKey))
        .filter((roleKey, index, arr) => roleKey !== '' && arr.indexOf(roleKey) === index);
}

export function shouldShowRequirementFlowCard(
    card: RequirementFlowCardLike,
    activeRoleKeys: Set<string>,
    roleCatalog: RoleCatalogLike[] = [],
): boolean {
    // 后端给了就以后端为准——这是规则下沉之后的正常路径。
    if (typeof card.visible === 'boolean') return card.visible;
    // 以下为过渡期回落实现，与后端 requirement_flow_visibility.go 的规则逐条对齐。
    // 改这里之前请先确认后端那份是不是也要改；正常情况下你只该改后端。
    if (card.skipTaskGeneration) return true;
    const cardRoleKeys = getRequirementFlowCardRoleKeys(card, roleCatalog);
    if (cardRoleKeys.length === 0) return false;
    return cardRoleKeys.some((roleKey) => activeRoleKeys.has(roleKey));
}
