import type { ActivityTimelineItem } from '@/api/activityApi';

export type ActivityFinalizedArtifactTarget = {
    artifactId: string;
    fileName: string;
    artifactKind?: string;
    sourceUrl?: string;
};

function asRecord(value: unknown): Record<string, unknown> | null {
    return value && typeof value === 'object' ? value as Record<string, unknown> : null;
}

function readString(value: unknown): string {
    return typeof value === 'string' ? value.trim() : '';
}

/**
 * Extracts the task_artifacts id carried by requirement_artifact_finalized.
 * Timeline item id is the activity event id; the actual artifact id lives in
 * detailTarget.objectId.
 */
export function resolveFinalizedArtifactFromActivityItem(
    item: ActivityTimelineItem,
): ActivityFinalizedArtifactTarget | null {
    if (item.objectType !== 'requirement') return null;
    if (item.itemType !== 'system_event') return null;
    if (item.eventType !== 'requirement_artifact_finalized') return null;

    const target = asRecord(item.detailTarget) ?? asRecord(item.detail?.detailTarget);
    if (target?.targetType !== 'artifact') return null;

    const artifactId = readString(target.objectId);
    if (!artifactId) return null;

    const change = item.detail?.changes?.find((entry) => entry.field === 'artifact') ?? item.detail?.changes?.[0];
    const fileName = readString(change?.newDisplay?.display)
        || readString(change?.newValue)
        || '产物';

    const artifactKind = readString(target.artifactKind);
    const sourceUrl = readString(target.sourceUrl);

    return { artifactId, fileName, artifactKind, sourceUrl };
}

export function isFinalizedArtifactLink(target: ActivityFinalizedArtifactTarget): boolean {
    if (target.sourceUrl?.trim()) return true;
    return target.artifactKind?.trim().toUpperCase() === 'LINK';
}

export function openFinalizedArtifactLink(sourceUrl?: string): boolean {
    const url = sourceUrl?.trim();
    if (!url) return false;
    try {
        const parsedURL = new URL(url);
        if (parsedURL.protocol !== 'http:' && parsedURL.protocol !== 'https:') return false;
        window.open(parsedURL.toString(), '_blank', 'noopener,noreferrer');
        return true;
    } catch {
        return false;
    }
}
