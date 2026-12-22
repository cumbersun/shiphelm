/**
 * @file src/api/projectMemberModel.ts
 * @module api
 * @description 项目成员接口缓存的纯数据合并逻辑。
 * @owner miquel-fe
 */
import { getParticipantRoleIdentity } from '@/constants/roleConfig';

export interface ProjectMemberRoleGroupLike {
    roleKey: string;
    memberType?: string;
    user?: { userId?: string | null } | null;
    users?: Array<{ userId?: string | null }>;
}

export const PROJECT_MEMBERS_PAGE_SIZE = 100;

export interface ProjectMembersPageLike<TGroup extends ProjectMemberRoleGroupLike> {
    members: TGroup[];
    total: number;
}

function normalizeProjectMemberType(memberType?: string | null) {
    const value = String(memberType ?? '').trim().toUpperCase();
    if (value === 'OWNER' || value === 'WATCHER') return value;
    return 'PARTICIPANT';
}

function matchesProjectMemberRoleGroup(
    member: ProjectMemberRoleGroupLike,
    memberType: string,
    roleKey: string,
) {
    if (normalizeProjectMemberType(member.memberType) !== memberType) return false;
    return getParticipantRoleIdentity(member.roleKey) === getParticipantRoleIdentity(roleKey);
}

function extractProjectMemberRoleUserIds(group: ProjectMemberRoleGroupLike) {
    const users = group.user ? [group.user] : group.users ?? [];
    return users
        .map((user) => String(user?.userId ?? '').trim())
        .filter(Boolean);
}

function extractProjectMemberRoleUsers(group?: ProjectMemberRoleGroupLike) {
    if (!group) return [];
    return group.user ? [group.user] : group.users ?? [];
}

/** Fetches every page and combines paginated rows back into role groups. */
export async function fetchAllProjectMemberPages<TGroup extends ProjectMemberRoleGroupLike>(
    fetchPage: (page: number, pageSize: number) => Promise<ProjectMembersPageLike<TGroup>>,
): Promise<ProjectMembersPageLike<TGroup>> {
    const groups = new Map<string, TGroup>();
    let page = 1;
    let total = 0;

    while (page === 1 || (page - 1) * PROJECT_MEMBERS_PAGE_SIZE < total) {
        const response = await fetchPage(page, PROJECT_MEMBERS_PAGE_SIZE);
        total = response.total;

        for (const group of response.members) {
            const key = `${normalizeProjectMemberType(group.memberType)}|${getParticipantRoleIdentity(group.roleKey)}`;
            const existing = groups.get(key);
            const seenUserIds = new Set<string>();
            const users: NonNullable<TGroup['users']> = [];

            for (const user of [...extractProjectMemberRoleUsers(existing), ...extractProjectMemberRoleUsers(group)]) {
                const userId = String(user?.userId ?? '').trim();
                if (userId && seenUserIds.has(userId)) continue;
                if (userId) seenUserIds.add(userId);
                users.push(user as NonNullable<TGroup['users']>[number]);
            }

            groups.set(key, {
                ...(existing ?? group),
                users,
                user: undefined,
            } as TGroup);
        }

        page += 1;
    }

    return { members: [...groups.values()], total };
}

function selectProjectMemberRoleGroup(
    members: readonly ProjectMemberRoleGroupLike[],
    memberType: 'OWNER' | 'PARTICIPANT' | 'WATCHER',
    roleKey: string,
) {
    const matching = members.filter((group) => matchesProjectMemberRoleGroup(group, memberType, roleKey));
    if (matching.length <= 1) return matching[0];
    const canonicalRoleKey = getParticipantRoleIdentity(roleKey);
    return matching.find((group) => String(group.roleKey ?? '').trim().toUpperCase() === canonicalRoleKey)
        ?? matching.find((group) => Array.isArray(group.users))
        ?? matching[matching.length - 1];
}

/** 从 members 接口分组结构读取指定角色下的人员 id（含 users 为空的分组）。 */
export function collectProjectMemberRoleUserIds(
    members: readonly ProjectMemberRoleGroupLike[] | undefined,
    memberType: 'OWNER' | 'PARTICIPANT' | 'WATCHER',
    roleKey?: string,
) {
    if (roleKey != null) {
        const group = selectProjectMemberRoleGroup(members ?? [], memberType, roleKey);
        return group ? extractProjectMemberRoleUserIds(group) : [];
    }
    const ids: string[] = [];
    for (const group of members ?? []) {
        if (normalizeProjectMemberType(group.memberType) !== memberType) continue;
        ids.push(...extractProjectMemberRoleUserIds(group));
    }
    return ids;
}

export interface ProjectMemberMutationLike {
    roleKey?: string;
    memberType: string;
    users: string[];
    action?: 'replace' | 'delete';
}

export function mergePatchedProjectMemberGroup<T extends ProjectMemberRoleGroupLike>(
    members: T[] | undefined,
    patchedGroup: T,
    input: ProjectMemberMutationLike,
): T[] {
    const memberType = normalizeProjectMemberType(patchedGroup.memberType ?? input.memberType);
    const roleKey = String(patchedGroup.roleKey ?? input.roleKey ?? '').trim();
    const nextGroup = {
        ...patchedGroup,
        memberType,
        roleKey: patchedGroup.roleKey || input.roleKey || '',
        users: patchedGroup.users ?? [],
        user: undefined,
    } as T;
    const remaining = (members ?? []).filter((member) => !matchesProjectMemberRoleGroup(member, memberType, roleKey));
    return input.action === 'delete' ? remaining : [...remaining, nextGroup];
}
