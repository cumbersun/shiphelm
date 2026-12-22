import type { ActivityDisplaySnapshot, ActivityTimelineItem } from '@/api/activityApi';
import {
    REQUIREMENT_PREVIEW_ID_PARAM,
    REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM,
} from '@/views/requirement-lifecycle/requirementDetailPreview';

export type ActivityRelationTarget = {
    objectType: string;
    objectId: string;
    objectName?: string;
    spaceId?: string;
    taskKind?: string;
    missionNo?: string;
    deleted?: boolean;
    href?: string;
};

const REQUIREMENT_LIST_PATH = '/project-space/requirements-v2';

function detailTargetOf(item: ActivityTimelineItem): Record<string, unknown> | undefined {
    const top = item.detailTarget;
    if (top && typeof top === 'object') {
        return top as Record<string, unknown>;
    }
    const detail = item.detail as { detailTarget?: Record<string, unknown> } | undefined;
    return detail?.detailTarget;
}

/**
 * 解析系统事件 detailTarget 中 targetType=relation 的关联对象，生成新窗口打开用的站内深链。
 * 反馈的每个关联值只使用服务端按当前权限重新校验的导航目标。
 */
export function resolveActivityRelationTarget(item: ActivityTimelineItem, value?: ActivityDisplaySnapshot | null): ActivityRelationTarget | null {
    const raw: Record<string, unknown> | undefined = item.objectType === 'feedback'
        ? (value?.type === 'relation' && value.relationTarget ? { targetType: 'relation', ...value.relationTarget } : undefined)
        : detailTargetOf(item);
    if (!raw || raw.targetType !== 'relation') return null;

    const objectType = typeof raw.objectType === 'string' ? raw.objectType : '';
    const objectId = typeof raw.objectId === 'string' ? raw.objectId : '';
    const spaceId = typeof raw.spaceId === 'string' ? raw.spaceId : '';
    const objectName = typeof raw.objectName === 'string' ? raw.objectName : undefined;
    const taskKind = typeof raw.taskKind === 'string' ? raw.taskKind.trim().toLowerCase() : undefined;
    const missionNo = typeof raw.missionNo === 'string' ? raw.missionNo.trim() : undefined;
    const deleted = raw.deleted === true;
    if (!objectType || !objectId) return null;
    if (deleted) return { objectType, objectId, objectName, spaceId, taskKind, missionNo, deleted };
    if (!spaceId) return { objectType, objectId, objectName, spaceId, taskKind, missionNo, deleted };
    const params = new URLSearchParams();
    params.set('spaceId', spaceId);
    if (objectType === 'mission') {
        params.set('independentTask', objectId);
        return {objectType, objectId, spaceId, missionNo, href: `/project-space/tasks?${params.toString()}`};
    }
    if (objectType === 'bug' && item.objectType === 'feedback') {
        return { objectType, objectId, spaceId, href: `/project-space/bugs/${encodeURIComponent(objectId)}?${params.toString()}` };
    }
    if (objectType === 'requirement') {
        params.set(REQUIREMENT_PREVIEW_ID_PARAM, objectId);
    } else if (objectType === 'task') {
        const requirementId = item.objectId;
        if (!requirementId) return null;
        params.set(REQUIREMENT_PREVIEW_ID_PARAM, requirementId);
        params.set(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM, objectId);
    } else {
        return null;
    }

    return {
        objectType,
        objectId,
        objectName,
        spaceId,
        taskKind,
        deleted,
        href: `${REQUIREMENT_LIST_PATH}?${params.toString()}`,
    };
}
