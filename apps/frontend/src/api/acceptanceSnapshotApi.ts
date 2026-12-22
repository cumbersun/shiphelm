import type { AcceptanceReportContent } from '@/api/acceptanceReportApi';
import { request } from '@/utils/request';

export interface AcceptanceSnapshotMetadata {
    id: string;
    requirementId: string;
    workItemId: string;
    reportVersion: number;
    submittedBy: string;
    submittedAt: string;
    completedAt: string;
}

export interface AcceptanceReviewContext {
    requirementId: string;
    requirementNo: string;
    title: string;
    spaceId: string;
    readOnly: true;
    snapshots: AcceptanceSnapshotMetadata[];
}

export interface AcceptanceSnapshotAttachment {
    id: string;
    fileName: string;
    contentType: string;
    sizeBytes: number;
    contentUrl: string;
}

export interface AcceptanceSnapshot extends AcceptanceSnapshotMetadata {
    content: AcceptanceReportContent;
    bugIds: string[];
    attachments: AcceptanceSnapshotAttachment[];
    readOnly: true;
}

function requirementPath(requirementId: string): string {
    return `/api/requirements/${encodeURIComponent(requirementId)}`;
}

function snapshotPath(requirementId: string, snapshotId: string): string {
    return `${requirementPath(requirementId)}/acceptance-snapshots/${encodeURIComponent(snapshotId)}`;
}

export async function getAcceptanceReviewContext(requirementId: string, signal?: AbortSignal): Promise<AcceptanceReviewContext> {
    const { data } = await request.get<AcceptanceReviewContext>(`${requirementPath(requirementId)}/acceptance-review-context`, { signal, skipErrorToast: true });
    return data;
}

export async function listAcceptanceSnapshots(requirementId: string, signal?: AbortSignal): Promise<AcceptanceSnapshotMetadata[]> {
    const { data } = await request.get<{ snapshots: AcceptanceSnapshotMetadata[] }>(`${requirementPath(requirementId)}/acceptance-snapshots`, { signal, skipErrorToast: true });
    return data.snapshots;
}

export async function getAcceptanceSnapshot(requirementId: string, snapshotId: string, signal?: AbortSignal): Promise<AcceptanceSnapshot> {
    const { data } = await request.get<AcceptanceSnapshot>(snapshotPath(requirementId, snapshotId), { signal, skipErrorToast: true });
    return data;
}

// Always use the authenticated content endpoint. Neither a report link nor a
// returned contentUrl may redirect attachment requests to an object-storage URL.
export async function getAcceptanceSnapshotAttachment(requirementId: string, snapshotId: string, attachmentId: string, signal?: AbortSignal): Promise<Blob> {
    const { data } = await request.get<Blob>(`${snapshotPath(requirementId, snapshotId)}/attachments/${encodeURIComponent(attachmentId)}/content`, {
        responseType: 'blob', signal, skipErrorToast: true,
    });
    return data;
}
