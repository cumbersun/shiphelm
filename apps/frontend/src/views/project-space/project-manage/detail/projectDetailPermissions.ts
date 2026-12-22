/**
 * @file src/views/project-space/project-manage/detail/projectDetailPermissions.ts
 * @module project-space/project-manage/detail
 * @description 项目详情编辑权限：OWNER PMO / 超管全量；OWNER PDO/TO/QCO 仅对接人与关注人；其余可见用户仅动态与关联需求。
 * @owner miquel-fe
 */
import type { Project, ProjectDetailMemberRole } from '@/api/requirementApi';
import { getParticipantRoleIdentity } from '@/constants/roleConfig';

const SYSTEM_ADMIN_ROLES = new Set(['SYSTEM_ADMIN', 'SUPER_ADMIN']);
const OWNER_PMO_ROLE_KEYS = new Set(['PMO', 'PM']);
const OWNER_COLLABORATOR_ROLE_KEYS = ['PDO', 'TO', 'QCO'] as const;

export type ProjectPermissionUser = {
    userId?: string;
    is_super_admin?: boolean;
    roles?: string[];
    admin_space_ids?: string[];
};

function normalizeMemberType(memberType?: string | null) {
    return String(memberType ?? '').trim().toUpperCase();
}

function isOwnerMemberType(memberType?: string | null) {
    return normalizeMemberType(memberType) === 'OWNER';
}

function collectOwnerUsersFromRole(role: ProjectDetailMemberRole) {
    const users = role.user ? [role.user] : role.users ?? [];
    if (role.memberType) {
        return isOwnerMemberType(role.memberType) ? users : [];
    }
    return users.filter((user) => isOwnerMemberType(user.memberType));
}

function collectProjectOwnerRoleUserIds(
    members: ProjectDetailMemberRole[] | undefined,
    roleKey: string,
): string[] {
    const normalizedRoleKey = getParticipantRoleIdentity(roleKey).toUpperCase();
    const targetRoleKeys = normalizedRoleKey === 'PMO'
        ? OWNER_PMO_ROLE_KEYS
        : new Set([normalizedRoleKey]);
    const ids: string[] = [];
    (members ?? []).forEach((role) => {
        const identity = getParticipantRoleIdentity(role.roleKey).toUpperCase();
        if (!targetRoleKeys.has(identity)) return;
        collectOwnerUsersFromRole(role).forEach((user) => {
            if (user.userId) ids.push(user.userId);
        });
    });
    return ids;
}

export function isSystemAdminUser(user?: ProjectPermissionUser | null): boolean {
    return user?.is_super_admin === true
        || (user?.roles ?? []).some((role) => SYSTEM_ADMIN_ROLES.has(role.toUpperCase()));
}

/** 当前项目 OWNER PMO（含 legacy PM）。 */
export function isProjectPmoUser(
    project: Pick<Project, 'members'> | null | undefined,
    userId?: string | null,
): boolean {
    if (!userId) return false;
    return collectProjectOwnerRoleUserIds(project?.members, 'PMO').includes(userId);
}

function isProjectOwnerCollaboratorUser(
    project: Pick<Project, 'members'> | null | undefined,
    userId?: string | null,
): boolean {
    if (!userId) return false;
    return OWNER_COLLABORATOR_ROLE_KEYS.some(
        (roleKey) => collectProjectOwnerRoleUserIds(project?.members, roleKey).includes(userId),
    );
}

/** 仅后端确认的系统管理员可删除项目。 */
export function canDeleteProject(
    user?: ProjectPermissionUser | null,
): boolean {
    return user?.is_super_admin === true;
}

/** OWNER PMO 或系统管理员：属性、核心成员、项目进展、关联项目等全量管理。 */
export function canManageProjectAsPmoOrAdmin(
    project: Pick<Project, 'members'> | null | undefined,
    user?: ProjectPermissionUser | null,
): boolean {
    if (!user?.userId) return false;
    return isSystemAdminUser(user) || isProjectPmoUser(project, user.userId);
}

/** 与项目进展发布权限一致：侧栏属性、概览描述/文档等字段编辑。 */
export function canEditProjectDetailFields(
    project: Pick<Project, 'members'> | null | undefined,
    user?: ProjectPermissionUser | null,
): boolean {
    return canManageProjectAsPmoOrAdmin(project, user);
}

/** OWNER PDO/TO/QCO 与 PMO/超管可改对接人、关注人人员；不可增删角色行。 */
export function canEditProjectParticipantMembers(
    project: Pick<Project, 'members'> | null | undefined,
    user?: ProjectPermissionUser | null,
): boolean {
    if (!user?.userId) return false;
    return canManageProjectAsPmoOrAdmin(project, user)
        || isProjectOwnerCollaboratorUser(project, user.userId);
}

/** 对接人角色行的新增与删除，仅 PMO / 超管。 */
export function canManageProjectParticipantRoles(
    project: Pick<Project, 'members'> | null | undefined,
    user?: ProjectPermissionUser | null,
): boolean {
    return canManageProjectAsPmoOrAdmin(project, user);
}
