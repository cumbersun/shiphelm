import type { NotificationGroup } from '@/api/notificationsApi';
export function notificationListNumber(group: NotificationGroup) {
    if (group.category === 'system') return '';
    if (group.objectType === 'bug' || group.objectType === 'requirement') return group.objectNo?.trim() || '';
    if (group.objectType === 'task' || group.objectType === 'mission') return group.requirementNo?.trim() || '';
    return '';
}
export function notificationParentRequirement(group: NotificationGroup) {
    if (group.category === 'system' || group.objectType === 'requirement' || !group.requirementId || !(group.requirementTitle || group.requirementNo)) return null;
    return {
        label: [group.requirementNo, group.requirementTitle].filter(Boolean).join(' '),
        target: { ...group, objectType: 'requirement' as const, objectId: group.requirementId, objectTitle: group.requirementTitle || '需求', objectNo: group.requirementNo, rootId: '', latestId: '', kind: undefined, nodeCode: undefined, taskCompleted: undefined },
    };
}
export function notificationTitleContext(group: NotificationGroup) {
    if (group.category === 'system') return '';
    const parent = notificationParentRequirement(group);
    const context = parent && group.requirementTitle ? group.requirementTitle : group.projectName || group.contextLabel;
    return context && context !== group.objectTitle ? context : '';
}
export function notificationTitle(group: NotificationGroup) {
    const title = group.objectTitle || '未命名事项';
    const context = notificationTitleContext(group);
    return context ? `${title}，${context}` : title;
}
export const notificationWidthKey = 'codrive.notifications.list-width';
export function readNotificationWidth() {
    try { return clampNotificationWidth(Number(localStorage.getItem(notificationWidthKey)) || 408, 2000); } catch { return 408; }
}
export function notificationObjectURL(item: NotificationGroup) {
    if (item.kind === 'announcement') return null;
    const params = new URLSearchParams(item.kind === 'task_urge' ? {} : { comment: item.latestId, parentComment: item.rootId });
    if (item.objectType === 'feedback') {
        if (!item.spaceId) return null;
        params.set('spaceId', item.spaceId);
        return `/project-space/feedbacks/${encodeURIComponent(item.objectId)}?${params}`;
    }
    if (item.objectType === 'mission') {
        params.set('independentTask', item.objectId);
        if (item.spaceId) params.set('spaceId', item.spaceId);
    } else if (item.objectType === 'task') {
        if (!item.requirementId) return null;
        params.set('requirement', item.requirementId);
        params.set('workItem', item.objectId);
    } else params.set(item.objectType, item.objectId);
    return `/?${params}`;
}
export function notificationExcerpt(text: string) {
    return text.replace(/!\[[^\]]*\]\([^)]+\)/g, '[图片]').replace(/\[([^\]]+)\]\([^)]+\)/g, '$1').replace(/<[^>]*>/g, '').replace(/[#*_`~>|]/g, '').replace(/\s+/g, ' ').trim();
}
export function clampNotificationWidth(width: number, available: number) {
    return Math.max(340, Math.min(640, Math.max(340, available - 420), width));
}
