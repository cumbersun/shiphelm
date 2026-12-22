import { LIMEN_PROXY_BASE_URL, withLimenSpaceContext } from './client';

/**
 * 移植自 limen webui 的 core/api/uploads.ts，去掉了它的网关 header 注入
 * （Abee 走同域代理，cookie 天然带，理由同 client.ts）。上传端点不需要提前建 thread，
 * 附件信息随后续 human 消息的 additional_kwargs.files 一起提交（见 useLimenFileUpload.ts）。
 */

export interface UploadedFileId {
    file_id: string;
    filename?: string;
    size?: number;
    path?: string;
    virtual_path?: string;
    extension?: string | null;
    is_current_turn_upload?: boolean;
    is_file_id_consumed?: boolean;
}

export interface UploadResponse {
    /** 服务端持久化后的附件对象；run/stream 时原样放入 additional_kwargs.files。 */
    file_ids: UploadedFileId[];
}

export interface UploadsConfig {
    allowed_extensions: string[];
    max_file_size_mb: number;
    max_total_size_mb: number;
    max_files_per_message: number;
    max_text_chars_per_file: number;
}

export async function uploadLimenFiles(files: File[]): Promise<UploadResponse> {
    const formData = new FormData();
    files.forEach((file) => {
        // 后端 FastAPI 参数是 list[UploadFile]，字段名必须重复使用 "files"（与 limen webui 一致）。
        formData.append('files', file);
    });

    const response = await fetch(`${LIMEN_PROXY_BASE_URL}/uploads`, withLimenSpaceContext({
        method: 'POST',
        credentials: 'include',
        body: formData,
    }));

    if (!response.ok) {
        // T70.2：原始响应体只打日志，不进 Error.message——避免任何调用方直接拿
        // e.message 渲染给用户时把后端原文带出去（呼应"不得直接显示原始报错"）。
        const detail = await response.text();
        if (detail) console.warn('[uploads] limen upload failed', response.status, detail);
        throw new Error('附件上传失败');
    }
    return response.json();
}

export async function fetchLimenUploadsConfig(): Promise<UploadsConfig> {
    const response = await fetch(`${LIMEN_PROXY_BASE_URL}/uploads/config`, withLimenSpaceContext({
        credentials: 'include',
    }));
    if (!response.ok) {
        throw new Error('获取附件上传配置失败');
    }
    return response.json();
}
