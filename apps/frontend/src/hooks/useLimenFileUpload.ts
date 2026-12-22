import { useCallback, useRef, useState } from 'react';
import { staticMessage } from '@/utils/antdStatic';
import { fetchLimenUploadsConfig, uploadLimenFiles, type UploadsConfig } from '@/api/limen/uploads';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import type { FileInMessage } from '@/hooks/useLimenThreadStream';

const IMAGE_EXTENSIONS = new Set(['.jpg', '.jpeg', '.png', '.gif', '.webp', '.heic']);
const TEXT_LIKE_EXTENSIONS = new Set(['.txt', '.md', '.csv', '.html']);

/**
 * T10：附件上传，裁剪移植自 limen webui 的 core/hooks/use-file-upload.ts。
 * 首期不做图片压缩（旧版用 browser-image-compression，Abee 前端未引入此依赖——
 * 50MB 限制内原图直传够用，压缩是流量优化不是功能前提，待有真实需求再补）。
 * 状态机（processing/uploaded/error）、大小/文本长度/总量/数量校验原样保留。
 *
 * 本期扩展名 = 纯文本类（.md/.txt）+ 图片（拍板 2026-08-14）：limen 内建
 * view_media 工具本来就支持图片，图片理解失败是 limen 侧 vision_model 兜底链路
 * 故障（见任务清单 T10 排查记录），不是不支持——失败时走 mediaAnalysisFailed
 * 友好提示（见 limenMessageAdapter.ts），不需要在上传层面拦截图片。docx/ppt
 * 等富格式/二进制类型未逐一验证过模型端能否真正读懂内容，仍延后到合并 master
 * 后专门升级——SUPPORTED_EXTENSIONS 是唯一收窄点，届时改这一处即可放开。
 *
 * .csv 追加于附件能力扩展第一批（2026-08-16）：CSV 是纯文本，走既有
 * read_file 工具即可读懂，不需要新增工具或 skill；复用上面已有的
 * TEXT_LIKE_EXTENSIONS 字符数校验路径，无需另写逻辑。
 *
 * .xlsx/.xls 追加于附件能力扩展第二批（2026-08-17）：二进制格式，read_file 读不了，
 * 靠 Abee 专家新增的 bash 工具 + xlsx-reading skill 处理，不走本文件的解析逻辑。
 * 和图片一样只进 SUPPORTED_EXTENSIONS、不进 TEXT_LIKE_EXTENSIONS——后者是对
 * file.text() 解码结果做字符数校验，用在二进制文件上没有意义，只受文件大小限制即可。
 *
 * .html 于 T23（2026-08-18）正式支持。此前 T20 曾短暂加入又撤回，原因是 limen 后端
 * （独立仓库 gate-ai-limen，Nacos 动态下发的 UploadsConfig.allowed_extensions）白名单里
 * 没有 .html，前端放行只会让用户卡在更难懂的后端 422。现 limen 侧已放开（2026-08-18
 * 实测 /api/abee/limen/uploads/config 返回 17 个扩展名、含 .html），故恢复放行。
 *
 * 注意 .html 同时进 TEXT_LIKE_EXTENSIONS：它是文本，必须套用平台配置的
 * max_text_chars_per_file（当前 120000 字符）做长度校验，在选文件阶段就挡住超大报告。
 * T20 当时只加进 SUPPORTED_EXTENSIONS、漏了这里，那样一个几十 MB 的 HTML 能传上去、
 * 再到沙箱里把上下文撑爆。解析逻辑全在 limen 专家的 bug-batch-import 技能里
 * （html_to_text.py），codrive 后端零改动。
 *
 * REQ-9370：拖拽、选择和粘贴共用本 hook；新增 .pdf，作为二进制附件直传，
 * 不进行纯文本字符数校验。文件选择器复用 LIMEN_UPLOAD_ACCEPT，避免格式白名单漂移。
 */
const OFFICE_EXTENSIONS = new Set(['.xlsx', '.xls']);
const SUPPORTED_EXTENSIONS = new Set(['.md', '.txt', '.csv', '.html', '.pdf', ...IMAGE_EXTENSIONS, ...OFFICE_EXTENSIONS]);
export const LIMEN_UPLOAD_ACCEPT = Array.from(SUPPORTED_EXTENSIONS).join(',');

export interface PendingFile {
    id: string;
    name: string;
    size: number;
    type: string;
    previewUrl: string | null;
    status: 'processing' | 'uploaded' | 'error';
    file: File;
    uploadInfo?: FileInMessage;
}
const MIME_TO_EXT: Record<string, string> = {
    'image/jpeg': '.jpg',
    'image/png': '.png',
    'image/gif': '.gif',
    'image/webp': '.webp',
    'image/heic': '.heic',
    'application/pdf': '.pdf',
    'text/plain': '.txt',
    'text/csv': '.csv',
    'application/json': '.json',
    'application/zip': '.zip',
    'application/msword': '.doc',
    'application/vnd.openxmlformats-officedocument.wordprocessingml.document': '.docx',
    'application/vnd.ms-excel': '.xls',
    'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': '.xlsx',
};

/** 确保文件有正确的文件名（Blob / 粘贴文件可能没有扩展名）。 */
function ensureFilename(file: File): File {
    if (file.name && file.name !== 'blob' && file.name.includes('.')) return file;
    const ext = MIME_TO_EXT[file.type] ?? '';
    const baseName = file.name && file.name !== 'blob' ? file.name : 'file';
    const newName = ext ? `${baseName}${ext}` : baseName;
    return new File([file], newName, { type: file.type, lastModified: file.lastModified });
}

function isImageFile(file: File): boolean {
    const ext = '.' + (file.name.split('.').pop()?.toLowerCase() ?? '');
    return IMAGE_EXTENSIONS.has(ext) || file.type.startsWith('image/');
}

function inferFileExtension(filename: string): string {
    const ext = filename.includes('.') ? '.' + (filename.split('.').pop()?.toLowerCase() ?? '') : '';
    return ext === '.' ? '' : ext;
}

let cachedConfig: UploadsConfig | null = null;

export function useLimenFileUpload() {
    const [pendingFiles, setPendingFilesState] = useState<PendingFile[]>([]);
    const pendingFilesRef = useRef<PendingFile[]>([]);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const idCounter = useRef(0);

    // 拖拽和选文件可连续触发，配额必须立即更新，不能等 React 提交下一次渲染。
    const setPendingFiles = useCallback((update: (files: PendingFile[]) => PendingFile[]) => {
        const next = update(pendingFilesRef.current);
        pendingFilesRef.current = next;
        setPendingFilesState(next);
    }, []);

    const getConfig = useCallback(async (): Promise<UploadsConfig> => {
        if (cachedConfig) return cachedConfig;
        cachedConfig = await fetchLimenUploadsConfig();
        return cachedConfig;
    }, []);

    const updateFile = useCallback((id: string, updates: Partial<PendingFile>) => {
        setPendingFiles((prev) => prev.map((f) => (f.id === id ? { ...f, ...updates } : f)));
    }, [setPendingFiles]);

    /** 单文件上传（不压缩，原图/原文件直传）。 */
    const uploadOne = useCallback(
        async (file: File, fileId: string, fileName: string) => {
            try {
                const response = await uploadLimenFiles([file]);
                const uploaded = response.file_ids[0];
                if (!uploaded?.file_id) throw new Error('upload response missing file_id');
                const displayName = uploaded.filename || fileName;
                const virtualPath = uploaded.virtual_path || uploaded.path || `/mnt/user-data/uploads/${displayName}`;
                const info: FileInMessage = {
                    file_id: uploaded.file_id,
                    filename: displayName,
                    size: uploaded.size ?? file.size,
                    path: uploaded.path || virtualPath,
                    virtual_path: virtualPath,
                    extension: uploaded.extension ?? inferFileExtension(displayName),
                    is_current_turn_upload: uploaded.is_current_turn_upload ?? true,
                    is_file_id_consumed: uploaded.is_file_id_consumed ?? false,
                };
                if (isImageFile(file)) {
                    // T16：图片额外传一份到平台物料库拿永久 URL，供建 Bug 时嵌入描述。
                    // 失败不阻断本条消息——limen 侧图片理解不受影响，只是建 Bug 嵌不了图，
                    // <attachments> 块会自动跳过没有 platform_url 的文件（降级，不弹错误打断发送）。
                    try {
                        const material = await uploadProjectMaterial(file, { category: 'abee-bug-evidence' });
                        info.platform_url = material.url;
                    } catch (err) {
                        console.warn('[useLimenFileUpload] platform material upload failed', err);
                    }
                }
                updateFile(fileId, { name: displayName, status: 'uploaded', uploadInfo: info });
            } catch {
                updateFile(fileId, { status: 'error' });
                staticMessage.error(`附件上传失败：${fileName}`);
            }
        },
        [updateFile],
    );

    /** 添加文件 — 每个文件立即进入校验+上传流水线。 */
    const addFiles = useCallback(
        async (rawFiles: File[]) => {
            const files = rawFiles.map(ensureFilename).filter((file) =>
                SUPPORTED_EXTENSIONS.has(inferFileExtension(file.name)),
            );
            if (files.length < rawFiles.length) {
                staticMessage.warning('暂不支持该文件格式，请上传图片、表格、HTML 或文档类文件。');
            }
            if (files.length === 0) return;

            let config: UploadsConfig;
            try {
                config = await getConfig();
            } catch {
                staticMessage.error('获取附件上传配置失败，请稍后重试');
                return;
            }
            const maxBytes = config.max_file_size_mb * 1024 * 1024;
            const maxTotalBytes = config.max_total_size_mb * 1024 * 1024;
            const maxTextChars = config.max_text_chars_per_file;

            if (pendingFilesRef.current.length + files.length > config.max_files_per_message) {
                staticMessage.error(`最多添加 ${config.max_files_per_message} 个附件`);
                return;
            }

            for (const namedFile of files) {
                const ext = inferFileExtension(namedFile.name);

                if (namedFile.size > maxBytes) {
                    staticMessage.error(`文件过大：${namedFile.name}（上限 ${config.max_file_size_mb}MB）`);
                    continue;
                }
                if (TEXT_LIKE_EXTENSIONS.has(ext)) {
                    try {
                        const text = await namedFile.text();
                        if (text.length > maxTextChars) {
                            staticMessage.error(`文本过长：${namedFile.name}（单文件不超过 ${maxTextChars.toLocaleString()} 字符）`);
                            continue;
                        }
                    } catch {
                        staticMessage.error(`无法读取文件内容：${namedFile.name}`);
                        continue;
                    }
                }
                const currentFiles = pendingFilesRef.current;
                if (currentFiles.length >= config.max_files_per_message) {
                    staticMessage.error(`最多添加 ${config.max_files_per_message} 个附件`);
                    break;
                }
                const existingTotalSize = currentFiles.reduce((sum, file) => sum + file.size, 0);
                if (existingTotalSize + namedFile.size > maxTotalBytes) {
                    staticMessage.error(`附件总大小超过 ${config.max_total_size_mb}MB`);
                    continue;
                }

                const id = `file-${++idCounter.current}`;
                const isImage = isImageFile(namedFile);
                const previewUrl = isImage ? URL.createObjectURL(namedFile) : null;

                setPendingFiles((prev) => [
                    ...prev,
                    { id, name: namedFile.name, size: namedFile.size, type: namedFile.type, previewUrl, status: 'processing', file: namedFile },
                ]);

                void uploadOne(namedFile, id, namedFile.name);
            }
        },
        [getConfig, setPendingFiles, uploadOne],
    );

    const removeFile = useCallback((id: string) => {
        setPendingFiles((prev) => {
            const file = prev.find((f) => f.id === id);
            if (file?.previewUrl) URL.revokeObjectURL(file.previewUrl);
            return prev.filter((f) => f.id !== id);
        });
    }, [setPendingFiles]);

    const clearFiles = useCallback(() => {
        setPendingFiles((prev) => {
            prev.forEach((f) => {
                if (f.previewUrl) URL.revokeObjectURL(f.previewUrl);
            });
            return [];
        });
    }, [setPendingFiles]);

    const getUploadedFiles = useCallback((): FileInMessage[] => {
        return pendingFiles.filter((f) => f.status === 'uploaded' && f.uploadInfo).map((f) => f.uploadInfo!);
    }, [pendingFiles]);

    const openFilePicker = useCallback(() => {
        fileInputRef.current?.click();
    }, []);

    const isProcessing = pendingFiles.some((f) => f.status === 'processing');

    return {
        pendingFiles,
        isProcessing,
        fileInputRef,
        addFiles,
        removeFile,
        clearFiles,
        getUploadedFiles,
        openFilePicker,
    };
}
