import { request } from '@/utils/request';

export interface ArtifactItem {
    artifact_id: string;
    task_id?: string;
    file_name: string;
    format: string;
    mime_type: string;
    title?: string;
    size_bytes: number;
    created_at?: number;
    created_by?: string;
    artifact_type?: string;
}

export async function listArtifactsByWorkItem(workItemId: string): Promise<ArtifactItem[]> {
    const sp = new URLSearchParams();
    sp.set('workItemId', workItemId);
    const { data } = await request.get<ArtifactItem[]>(`/api/artifacts?${sp.toString()}`);
    return data;
}

export async function getArtifactContent(artifactId: string): Promise<string> {
    const res = await fetch(`/api/artifacts/${encodeURIComponent(artifactId)}/content`);
    if (!res.ok) throw new Error(`Failed to fetch artifact content: ${res.status}`);
    return res.text();
}
