import { ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION, MAX_ARTIFACT_UPLOAD_SIZE_BYTES, getArtifactUploadFormat, isAllowedArtifactUploadFile } from '@/views/requirement-lifecycle/artifactUpload';
import { request } from '@/utils/request';

import type { RequirementArtifactItem } from '@/api/requirementApi';

export interface MissionArtifact extends RequirementArtifactItem { id: string; }
const artifactPath = (missionId: string) => `/api/missions/${encodeURIComponent(missionId)}/artifacts`;
export async function listMissionArtifacts(missionId: string): Promise<MissionArtifact[]> {
    const { data } = await request.get<{ artifacts: MissionArtifact[] }>(artifactPath(missionId));
    return data.artifacts ?? [];
}
export async function uploadMissionArtifact(missionId: string, file: File): Promise<void> {
    if (!isAllowedArtifactUploadFile(file)) throw new Error(`仅支持上传 ${ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION} 格式文件`);
    if (file.size > MAX_ARTIFACT_UPLOAD_SIZE_BYTES) throw new Error('本地产物不能超过 100 MiB');
    const form = new FormData();
    form.append('file', file);
    form.append('title', file.name);
    form.append('artifact_type', 'FINAL');
    const format = getArtifactUploadFormat(file.name);
    if (format) form.append('format', format);
    await request.post(artifactPath(missionId), form, {
        skipErrorToast: true,
        timeout: 120_000,
        transformRequest: [(body, headers) => {
            // 与 Work Item 上传一致，让浏览器生成 multipart boundary。
            if (body instanceof FormData) delete headers['Content-Type'];
            return body;
        }],
    });
}
export async function createMissionArtifactLink(missionId: string, title: string, url: string): Promise<void> {
    await request.post(`${artifactPath(missionId)}/links`, { artifact_type: 'FINAL', title, url });
}
export async function deleteMissionArtifact(missionId: string, artifactId: string): Promise<void> {
    await request.delete(`${artifactPath(missionId)}/${encodeURIComponent(artifactId)}`);
}

export async function patchMissionArtifact(missionId: string, artifactId: string, input: { title: string; content: string; format: string }): Promise<void> {
    await request.patch(`${artifactPath(missionId)}/${encodeURIComponent(artifactId)}`, input, { skipErrorToast: true });
}

/** Content routes return the raw body, not a JSON envelope. */
export async function getMissionArtifactContent(artifactId: string, missionId?: string): Promise<string> {
    const { data } = await request.get<string>(missionId ? `${artifactPath(missionId)}/${encodeURIComponent(artifactId)}/content` : `/api/artifacts/${encodeURIComponent(artifactId)}/content`, { responseType: 'text', skipErrorToast: true });
    return data;
}
