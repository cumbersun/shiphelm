import { LIMEN_PROXY_BASE_URL, withLimenSpaceContext } from './client';

/**
 * T13：读取 thread 附件内容（对话气泡缩略图用）。
 * 对应 limen `GET /threads/{thread_id}/files/content?path=&file_id=`（走 T1 代理白名单），
 * limen 侧按 thread 归属校验；file_id 用于「刚上传、session 文件尚未就绪」的回退读取。
 * 二进制以 base64 返回，超 1MB 截断（truncated=true 时前端应回退为文件名 chip）。
 */
export interface LimenFileContent {
    content: string;
    encoding: 'text' | 'base64';
    size: number;
    truncated: boolean;
}

export async function fetchLimenThreadFileContent(
    threadId: string,
    path: string,
    fileId?: string,
): Promise<LimenFileContent> {
    const params = new URLSearchParams({ path });
    if (fileId) params.set('file_id', fileId);
    const response = await fetch(`${LIMEN_PROXY_BASE_URL}/threads/${encodeURIComponent(threadId)}/files/content?${params.toString()}`, withLimenSpaceContext());
    if (!response.ok) throw new Error(`file content fetch failed: ${response.status}`);
    return (await response.json()) as LimenFileContent;
}
