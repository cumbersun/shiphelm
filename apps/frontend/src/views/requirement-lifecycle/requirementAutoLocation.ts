export interface DefaultTaskRuleLike {
    ruleKey?: string;
    roleId?: string;
}

interface RoleCatalogLike {
    roleId?: string;
    roleKey?: string;
}

interface MemberUserLike {
    id?: string;
    userId?: string;
    userKey?: string;
    username?: string;
}

interface MemberRoleLike {
    roleId?: string;
    roleKey?: string;
    users?: MemberUserLike[];
}

interface CurrentUserLike {
    userId?: string;
    user_key?: string;
    username?: string;
}

export interface DefaultTaskRuleLocationInput {
    rules?: DefaultTaskRuleLike[] | null;
    roleCatalog?: RoleCatalogLike[];
    members?: MemberRoleLike[];
    participants?: Record<string, string[] | undefined>;
    currentUser?: CurrentUserLike | null;
}

const normalize = (value: unknown) => String(value ?? '').trim().toUpperCase();

export function matchesDefaultTaskRuleLocation({
    rules,
    roleCatalog = [],
    members = [],
    participants = {},
    currentUser,
}: DefaultTaskRuleLocationInput): boolean {
    if (!currentUser || !rules || rules.length === 0) return false;

    const identities = new Set([
        currentUser.userId,
        currentUser.user_key,
        currentUser.username,
    ].map(normalize).filter(Boolean));
    if (identities.size === 0) return false;

    const roleKeyById = new Map(
        roleCatalog
            .map((role) => [normalize(role.roleId), normalize(role.roleKey)] as const)
            .filter(([roleId, roleKey]) => roleId && roleKey),
    );
    const ruleRoleKeys = new Set<string>();
    const ruleRoleIds = new Set<string>();
    for (const rule of rules) {
        const roleId = normalize(rule.roleId);
        const roleKey = roleId ? roleKeyById.get(roleId) : undefined;
        if (roleId) ruleRoleIds.add(roleId);
        if (roleKey) ruleRoleKeys.add(roleKey);
        const ruleKey = normalize(rule.ruleKey);
        if (ruleKey) ruleRoleKeys.add(ruleKey);
    }

    return members.some((member) => {
        const memberRoleId = normalize(member.roleId);
        const memberRoleKey = normalize(member.roleKey);
        if (!ruleRoleIds.has(memberRoleId) && !ruleRoleKeys.has(memberRoleKey)) return false;
        return (member.users ?? []).some((user) => [user.userId, user.id, user.userKey, user.username]
            .map(normalize)
            .some((identity) => identities.has(identity)));
    }) || Object.entries(participants).some(([roleKey, users]) => (
        ruleRoleKeys.has(normalize(roleKey))
        && (users ?? []).some((identity) => identities.has(normalize(identity)))
    ));
}
