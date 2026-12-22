import type { WorkItem, WorkItemArtifact } from '@/types/requirementWorkflow';

export interface WorkItemArtifactSource<TArtifact> {
    artifacts?: TArtifact[] | null;
    finalArtifacts?: TArtifact[] | null;
}

export function resolveWorkItemArtifacts<TArtifact>(
    item: WorkItemArtifactSource<TArtifact>,
): TArtifact[] {
    if (item.finalArtifacts?.length) return item.finalArtifacts;
    return item.artifacts ?? [];
}

export interface WorkItemArtifactPreviewSource {
    id?: string;
    documentId?: string;
    artifactId?: string;
    title?: string;
    name?: string;
    fileName?: string;
}

function normalizeText(value: unknown): string {
    return typeof value === 'string' ? value.trim() : '';
}

export function resolveWorkItemArtifactId(artifact: WorkItemArtifactPreviewSource): string {
    const explicitArtifactId = normalizeText(artifact.artifactId);
    if (explicitArtifactId) return explicitArtifactId;

    const documentId = normalizeText(artifact.documentId);
    const id = normalizeText(artifact.id);
    return documentId ? '' : id;
}

export function resolveWorkItemArtifactName(artifact: WorkItemArtifactPreviewSource): string {
    return normalizeText(artifact.title)
        || normalizeText(artifact.name)
        || normalizeText(artifact.fileName)
        || '未命名文档';
}

export function getWorkItemArtifactPreviewResolveOptions() {
    return {
        forceRefresh: true,
        preferRemoteContent: true,
    } as const;
}

export interface WorkItemDocumentEntry {
    artifact: WorkItemArtifact;
    workItem: WorkItem;
    cardId: string;
    cardTitle: string;
}

export interface RequirementDocumentEntry {
    artifact: WorkItemArtifact;
    workItem?: never;
    cardId: string;
    cardTitle?: never;
}

export type DocumentEntry = WorkItemDocumentEntry | RequirementDocumentEntry;

export function resolveWorkItemCardId(item: WorkItem): string {
    const extraCardId = item.extra?.cardId;
    return item.nodeCode
        || (typeof extraCardId === 'string' ? extraCardId : '')
        || item.requirementNodeId;
}

export function workItemBelongsToCardKeys(item: WorkItem, cardKeys: string[]): boolean {
    if (cardKeys.length === 0) return false;
    const itemKeys = new Set<string>();
    const push = (value: unknown) => {
        if (typeof value === 'string' && value.trim()) itemKeys.add(value.trim());
    };
    push(item.nodeCode);
    push(item.requirementNodeId);
    push(item.extra?.cardId);
    return cardKeys.some((key) => itemKeys.has(key));
}

export function buildWorkItemFinalDocumentEntries(items: WorkItem[]): WorkItemDocumentEntry[] {
    const entries: WorkItemDocumentEntry[] = [];
    for (const item of items) {
        const artifacts = resolveWorkItemArtifacts(item);
        if (artifacts.length === 0) continue;
        const cardId = resolveWorkItemCardId(item);
        const cardTitle = item.nodeTitle || cardId;
        for (const artifact of artifacts) {
            entries.push({ artifact, workItem: item, cardId, cardTitle });
        }
    }
    return entries;
}

export function filterWorkItemDocumentEntriesByCardKeys(
    entries: WorkItemDocumentEntry[],
    cardKeys: string[],
): WorkItemDocumentEntry[] {
    if (cardKeys.length === 0) return [];
    return entries.filter((entry) => workItemBelongsToCardKeys(entry.workItem, cardKeys));
}

export function resolveWorkItemArtifactFormatBadge(artifact: WorkItemArtifact): string {
    const format = artifact.format?.trim().toLowerCase() ?? '';
    const fileName = resolveWorkItemArtifactName(artifact);
    const extension = fileName.match(/\.([a-z0-9]+)$/i)?.[1]?.toLowerCase() ?? '';
    if (format.includes('markdown') || extension === 'md') return 'MD';
    if (format.includes('html') || extension === 'html' || extension === 'htm') return 'HTML';
    if (extension === 'pdf') return 'PDF';
    if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg'].includes(extension)) return 'IMG';
    return extension ? extension.slice(0, 4).toUpperCase() : 'DOC';
}

function parseArtifactTime(value: unknown): Date | null {
    if (value == null || value === '') return null;
    if (typeof value === 'number') {
        const date = new Date(value);
        return Number.isNaN(date.getTime()) ? null : date;
    }
    const date = new Date(String(value));
    return Number.isNaN(date.getTime()) ? null : date;
}

type ArtifactTimeFormat = 'standard' | 'compact' | 'full';

export function formatWorkItemArtifactTime(value?: string | number | null, format: ArtifactTimeFormat = 'standard'): string {
    const date = parseArtifactTime(value);
    if (!date) return '';
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    const hour = String(date.getHours()).padStart(2, '0');
    const minute = String(date.getMinutes()).padStart(2, '0');
    const second = String(date.getSeconds()).padStart(2, '0');
    const dayAndMinute = `${month}-${day} ${hour}:${minute}`;
    if (format === 'compact') return dayAndMinute;
    return `${format === 'full' ? `${date.getFullYear()}-` : ''}${dayAndMinute}:${second}`;
}

export function resolveWorkItemArtifactProducerName(
    artifact: WorkItemArtifact,
    workItem?: WorkItem,
): string {
    const fromArtifact = artifact.producer?.username || artifact.producer?.userKey || '';
    if (fromArtifact) return fromArtifact;
    return workItem?.assigneeName || workItem?.assigneeUserKey || '';
}

export function resolveWorkItemArtifactProducerAvatar(
    artifact: WorkItemArtifact,
    workItem?: WorkItem,
): string {
    const fromArtifact = artifact.producer?.avatarUrl?.trim() ?? '';
    if (fromArtifact) return fromArtifact;
    return workItem?.assigneeAvatarUrl?.trim() ?? '';
}

export function resolveWorkItemArtifactProducerUserKey(
    artifact: WorkItemArtifact,
    workItem?: WorkItem,
): string {
    const fromArtifact = artifact.producer?.userKey?.trim() ?? '';
    if (fromArtifact) return fromArtifact;
    return workItem?.assigneeUserKey?.trim() ?? '';
}

export function resolveWorkItemArtifactDisplayTime(
    artifact: WorkItemArtifact,
    workItem?: WorkItem,
    format: ArtifactTimeFormat = 'standard',
): string {
    const fromArtifact = formatWorkItemArtifactTime(artifact.updatedAt ?? artifact.createdAt, format);
    if (fromArtifact) return fromArtifact;
    return formatWorkItemArtifactTime(
        workItem?.completedAt ?? workItem?.updatedAt ?? workItem?.createdAt,
        format,
    );
}

export function resolveWorkItemArtifactMeta(artifact: WorkItemArtifact): string {
    const producer = artifact.producer?.username || artifact.producer?.userKey || '';
    return [producer, formatWorkItemArtifactTime(artifact.updatedAt || artifact.createdAt)].filter(Boolean).join(' · ');
}

export function resolveWorkItemDocumentEntryKey(entry: DocumentEntry): string {
    const { artifact, cardId } = entry;
    return artifact.documentId
        || artifact.artifactId
        || artifact.id
        || `${cardId}:${resolveWorkItemArtifactName(artifact)}`;
}

export function normalizeWorkItemArtifactUserIdentity(value?: string | null): string {
    return String(value ?? '').trim().toLowerCase();
}

export function isCurrentUserWorkItemArtifactProducer(
    artifact: WorkItemArtifact,
    _workItem: WorkItem | undefined,
    currentUser: { userId?: string; user_key?: string; username?: string } | null | undefined,
): boolean {
    if (!currentUser || !artifact.producer) return false;
    const currentIds = [currentUser.userId, currentUser.user_key, currentUser.username]
        .map(normalizeWorkItemArtifactUserIdentity)
        .filter(Boolean);
    if (currentIds.length === 0) return false;

    const producerIds = [artifact.producer.id, artifact.producer.userKey, artifact.producer.username]
        .map(normalizeWorkItemArtifactUserIdentity)
        .filter(Boolean);
    return producerIds.some((identity) => currentIds.includes(identity));
}

export function resolveWorkItemArtifactDeleteTarget(artifact: WorkItemArtifact): {
    artifactId?: string;
    documentId?: string;
} {
    const artifactId = normalizeText(artifact.artifactId);
    const documentId = normalizeText(artifact.documentId);
    const id = normalizeText(artifact.id);

    if (artifactId) {
        return documentId ? { artifactId, documentId } : { artifactId };
    }
    if (documentId) {
        return { documentId };
    }
    if (id) {
        // work_item.finalArtifacts 等场景仅返回 task_artifacts.id，应走 /artifacts 删除。
        return { artifactId: id };
    }
    return {};
}

export function canCurrentUserDeleteWorkItemArtifact(
    artifact: WorkItemArtifact,
    workItem: WorkItem | undefined,
    currentUser: { userId?: string; user_key?: string; username?: string } | null | undefined,
    isSuperAdmin: boolean,
): boolean {
    const { artifactId, documentId } = resolveWorkItemArtifactDeleteTarget(artifact);
    if (!artifactId && !documentId) return false;
    if (isSuperAdmin) return true;
    return isCurrentUserWorkItemArtifactProducer(artifact, workItem, currentUser);
}
