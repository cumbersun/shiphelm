/**
 * @file src/views/project-space/project-manage/projectRoleCatalog.ts
 * @module project-space/project-manage
 * @description 项目创建与详情共用的固定核心成员角色目录。
 * @owner miquel-fe
 */
import { getParticipantRoleIdentity } from '@/constants/roleConfig';

export interface ProjectCoreMemberRowConfig {
    key: string;
    label: string;
    roleKey: string;
}

export const PROJECT_CORE_MEMBER_ROLE_KEYS = ['PMO', 'PDO', 'TO', 'QCO'] as const;

export const PROJECT_OWNER_PMO_ROLE_KEY = 'PMO' as const;

/** OWNER 类型 PMO 至少保留 1 位成员。 */
export function hasProjectOwnerPmoMember(userIds?: readonly string[]) {
    return (userIds ?? []).some((userId) => userId.trim().length > 0);
}

/** PMO 在前端按单选处理；兼容历史数组数据时只保留第一位有效成员。 */
export function toSingleProjectPmoUserIds(userIds?: readonly string[]) {
    const firstUserId = (userIds ?? []).map((userId) => userId.trim()).find(Boolean);
    return firstUserId ? [firstUserId] : [];
}

const PROJECT_CORE_MEMBER_LABEL_BY_ROLE_KEY: Record<(typeof PROJECT_CORE_MEMBER_ROLE_KEYS)[number], string> = {
    PMO: 'PMO',
    PDO: 'PDO',
    TO: 'TO',
    QCO: 'QCO',
};

export function buildProjectCoreMemberRows(): ProjectCoreMemberRowConfig[] {
    return PROJECT_CORE_MEMBER_ROLE_KEYS.map((roleKey) => ({
        key: roleKey,
        label: PROJECT_CORE_MEMBER_LABEL_BY_ROLE_KEY[roleKey],
        roleKey,
    }));
}

/** 项目详情「对接人」可通过新增角色启用的完整角色目录。 */
export const PROJECT_DETAIL_PARTICIPANT_ROLE_KEYS = [
    'PMO', 'PD', 'DEV', 'QC', 'OPS', 'TS', 'UI', 'SEC', 'GA',
] as const;

const PROJECT_DETAIL_PARTICIPANT_ROLE_LABELS: Record<string, string> = {
    DEV: 'Dev',
    PM: 'PMO',
};

export function getProjectDetailParticipantRoleLabel(roleKey: string) {
    const identity = getParticipantRoleIdentity(roleKey);
    return PROJECT_DETAIL_PARTICIPANT_ROLE_LABELS[identity] ?? identity;
}

/** 按对接人角色目录固定顺序排列当前已启用的角色。 */
export function buildProjectDetailVisibleParticipantRoles(presentRoleKeys: readonly string[]) {
    const present = new Set(presentRoleKeys.map((roleKey) => getParticipantRoleIdentity(roleKey)));
    return PROJECT_DETAIL_PARTICIPANT_ROLE_KEYS.filter((roleKey) => present.has(roleKey));
}

export function buildProjectDetailAddableParticipantRoles(visibleRoles: readonly string[]) {
    const visible = new Set(visibleRoles.map((roleKey) => getParticipantRoleIdentity(roleKey)));
    return PROJECT_DETAIL_PARTICIPANT_ROLE_KEYS
        .filter((roleKey) => !visible.has(roleKey))
        .map((roleKey) => ({
            value: roleKey,
            label: getProjectDetailParticipantRoleLabel(roleKey),
        }));
}

/** 核心成员由 OWNER 数据提供；旧对接角色仅隐藏，保留历史数据。 */
export function buildProjectManagerParticipantRoles(presentRoleKeys: readonly string[]) {
    return buildProjectDetailVisibleParticipantRoles(presentRoleKeys).filter((role) => !['PMO', 'PD', 'DEV', 'QC'].includes(role));
}

export function buildProjectManagerAddableRoles(visibleRoles: readonly string[]) {
    return buildProjectDetailAddableParticipantRoles(visibleRoles).filter((role) => !['PMO', 'PD', 'DEV', 'QC'].includes(role.value));
}

/** PMO 对接角色行不可删除，但允许清空成员。 */
export function isProjectDetailParticipantRoleRemovable(roleKey: string) {
    return getParticipantRoleIdentity(roleKey) !== 'PMO';
}
