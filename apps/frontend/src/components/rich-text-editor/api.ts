import { request } from '@/utils/request';

export const MAX_MEDIA_BYTES = 20 * 1024 * 1024;
export const VIDEO_TYPES = ['video/mp4', 'video/webm', 'video/quicktime'];

/** 编辑器只负责行内媒体接口，不感知需求的保存、权限和生命周期。 */
export async function uploadEditorMedia(file: File, projectId: string | null | undefined, signal: AbortSignal): Promise<{ url: string }> {
    const form = new FormData();
    form.append('file', file);
    if (projectId?.trim()) form.append('projectId', projectId.trim());
    const { data } = await request.post<{ url: string }>('/api/projects/materials', form, {
        headers: { 'Content-Type': 'multipart/form-data' }, signal,
    });
    return data;
}
