import type { ActivityTimelineItem } from '@/api/activityApi';

export function isProjectProgressTimelineItem(
    item: Pick<ActivityTimelineItem, 'objectType' | 'itemType' | 'subType'>,
) {
    return item.objectType === 'project' && item.itemType === 'topic' && item.subType === 'progress';
}

/** 项目进展 topic 的编辑/删除仅 PMO 或超管；回复权限沿用时间线默认值。 */
export function resolveProjectProgressItemPermissions(
    permissions: ActivityTimelineItem['permissions'] | undefined,
    canManageProjectProgress: boolean,
    deletedAt?: number | null,
): NonNullable<ActivityTimelineItem['permissions']> {
    return {
        canReply: permissions?.canReply === true,
        canEdit: canManageProjectProgress && !deletedAt,
        canDelete: canManageProjectProgress && !deletedAt,
    };
}
