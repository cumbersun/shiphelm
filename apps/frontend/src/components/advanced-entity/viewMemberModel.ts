/**
 * @file src/components/advanced-entity/viewMemberModel.ts
 * @module query-views
 * @description 视图表单中成员与团队选项的标识转换。
 * @owner hankin
 */
import type { EntityView, ViewCollaborator } from './advancedEntityTypes';
export const viewMemberKey = (member: ViewCollaborator) => member.type === 'group' ? `group:${member.id}` : member.id;
export function viewMemberFromKey(key: string, role: ViewCollaborator['role'], name?: string): ViewCollaborator {
    return { type: key.startsWith('group:') ? 'group' : 'user', id: key.replace(/^group:/, ''), role, name };
}

export function buildViewMemberPayload(
    collaborators: ViewCollaborator[] | undefined,
    visibility: EntityView['visibility'],
) {
    if (visibility === 'private') return { readUserIds: [], writeUserIds: [], readGroupIds: [], writeGroupIds: [] };
    const viewers = collaborators?.filter((item) => item.type === 'user' && item.role === 'viewer') ?? [];
    const editors = collaborators?.filter((item) => item.type === 'user' && item.role === 'editor') ?? [];
    const writeUserIds = uniqueIds(editors.map((item) => item.id));
    const groups = collaborators?.filter((item) => item.type === 'group') ?? [];
    const writeGroupIds = uniqueIds(groups.filter((item) => item.role === 'editor').map((item) => item.id));
    return {
        readGroupIds: uniqueIds(groups.map((item) => item.id)), writeGroupIds,
        readUserIds: uniqueIds([...viewers.map((item) => item.id), ...writeUserIds]),
        writeUserIds,
    };
}

function uniqueIds(values: string[]) { return [...new Set(values.map((value) => value.trim()).filter(Boolean))]; }
