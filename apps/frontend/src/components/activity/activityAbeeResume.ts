import type { ActivityObjectType, ActivityReplyParentItemType } from '@/api/activityApi';

/** 同标签页刷新后接回动态区 @Abee：落库锚点 + limen thread，不碰悬浮窗会话。 */
export const ACTIVITY_ABEE_RESUME_STORAGE_PREFIX = 'codrive:activity-abee-resume:';

export type ActivityAbeeResumePersist = {
    parentItemType: ActivityReplyParentItemType;
    itemId: string;
    threadItemId: string;
};

export type ActivityAbeeResumeSnapshot = {
    v: 1;
    objectType: ActivityObjectType;
    objectId: string;
    threadId: string;
    replyId: string;
    baselineMessageCount: number;
    phase: 'running' | 'awaiting_user';
    persist: ActivityAbeeResumePersist;
    createdAt: number;
};

export type ActivityAbeeResumeStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

export function activityAbeeResumeStorageKey(objectType: ActivityObjectType, objectId: string): string {
    return `${ACTIVITY_ABEE_RESUME_STORAGE_PREFIX}${objectType}:${objectId}`;
}

function defaultStorage(): ActivityAbeeResumeStorage | null {
    if (typeof sessionStorage === 'undefined') return null;
    return sessionStorage;
}

function isResumePersist(value: unknown): value is ActivityAbeeResumePersist {
    if (!value || typeof value !== 'object') return false;
    const persist = value as Record<string, unknown>;
    return typeof persist.parentItemType === 'string'
        && typeof persist.itemId === 'string'
        && persist.itemId.trim() !== ''
        && typeof persist.threadItemId === 'string'
        && persist.threadItemId.trim() !== '';
}

export function parseActivityAbeeResumeSnapshot(raw: string | null | undefined): ActivityAbeeResumeSnapshot | null {
    if (!raw) return null;
    try {
        const parsed = JSON.parse(raw) as Partial<ActivityAbeeResumeSnapshot>;
        if (parsed.v !== 1) return null;
        if (typeof parsed.objectType !== 'string' || typeof parsed.objectId !== 'string') return null;
        if (typeof parsed.threadId !== 'string' || parsed.threadId.trim() === '') return null;
        if (typeof parsed.replyId !== 'string' || parsed.replyId.trim() === '') return null;
        if (typeof parsed.baselineMessageCount !== 'number' || !Number.isFinite(parsed.baselineMessageCount)) return null;
        if (parsed.phase !== 'running' && parsed.phase !== 'awaiting_user') return null;
        if (!isResumePersist(parsed.persist)) return null;
        if (typeof parsed.createdAt !== 'number' || !Number.isFinite(parsed.createdAt)) return null;
        return {
            v: 1,
            objectType: parsed.objectType as ActivityObjectType,
            objectId: parsed.objectId,
            threadId: parsed.threadId.trim(),
            replyId: parsed.replyId,
            baselineMessageCount: parsed.baselineMessageCount,
            phase: parsed.phase,
            persist: {
                parentItemType: parsed.persist.parentItemType,
                itemId: parsed.persist.itemId,
                threadItemId: parsed.persist.threadItemId,
            },
            createdAt: parsed.createdAt,
        };
    } catch {
        return null;
    }
}

export function readActivityAbeeResume(
    objectType: ActivityObjectType,
    objectId: string,
    storage: ActivityAbeeResumeStorage | null = defaultStorage(),
): ActivityAbeeResumeSnapshot | null {
    if (!storage || !objectId.trim()) return null;
    const snapshot = parseActivityAbeeResumeSnapshot(storage.getItem(activityAbeeResumeStorageKey(objectType, objectId)));
    if (!snapshot) return null;
    if (snapshot.objectType !== objectType || snapshot.objectId !== objectId) return null;
    return snapshot;
}

export function writeActivityAbeeResume(
    snapshot: ActivityAbeeResumeSnapshot,
    storage: ActivityAbeeResumeStorage | null = defaultStorage(),
): void {
    if (!storage || !snapshot.objectId.trim() || !snapshot.threadId.trim()) return;
    storage.setItem(
        activityAbeeResumeStorageKey(snapshot.objectType, snapshot.objectId),
        JSON.stringify(snapshot),
    );
}

export function clearActivityAbeeResume(
    objectType: ActivityObjectType,
    objectId: string,
    storage: ActivityAbeeResumeStorage | null = defaultStorage(),
): void {
    if (!storage || !objectId.trim()) return;
    storage.removeItem(activityAbeeResumeStorageKey(objectType, objectId));
}
