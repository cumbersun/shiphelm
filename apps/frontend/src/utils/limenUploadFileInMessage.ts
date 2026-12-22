import { uploadLimenFiles } from '@/api/limen/uploads';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import type { FileInMessage } from '@/hooks/useLimenThreadStream';

const IMAGE_EXTENSIONS = new Set(['.jpg', '.jpeg', '.png', '.gif', '.webp', '.heic']);

const MIME_TO_EXT: Record<string, string> = {
    'image/jpeg': '.jpg',
    'image/png': '.png',
    'image/gif': '.gif',
    'image/webp': '.webp',
    'image/heic': '.heic',
    'application/pdf': '.pdf',
    'text/plain': '.txt',
    'text/csv': '.csv',
    'application/msword': '.doc',
    'application/vnd.openxmlformats-officedocument.wordprocessingml.document': '.docx',
    'application/vnd.ms-excel': '.xls',
    'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet': '.xlsx',
};

export function ensureLimenUploadFilename(file: File): File {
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

/** 单文件上传 limen 并映射为 FileInMessage（图片额外传平台物料拿 platform_url）。 */
export async function uploadSingleFileToLimen(file: File): Promise<FileInMessage> {
    const namedFile = ensureLimenUploadFilename(file);
    const response = await uploadLimenFiles([namedFile]);
    const uploaded = response.file_ids[0];
    if (!uploaded?.file_id) throw new Error('upload response missing file_id');
    const displayName = uploaded.filename || namedFile.name;
    const virtualPath = uploaded.virtual_path || uploaded.path || `/mnt/user-data/uploads/${displayName}`;
    const info: FileInMessage = {
        file_id: uploaded.file_id,
        filename: displayName,
        size: uploaded.size ?? namedFile.size,
        path: uploaded.path || virtualPath,
        virtual_path: virtualPath,
        extension: uploaded.extension ?? inferFileExtension(displayName),
        is_current_turn_upload: uploaded.is_current_turn_upload ?? true,
        is_file_id_consumed: uploaded.is_file_id_consumed ?? false,
    };
    if (isImageFile(namedFile)) {
        try {
            const material = await uploadProjectMaterial(namedFile, { category: 'abee-bug-evidence' });
            info.platform_url = material.url;
        } catch (err) {
            console.warn('[uploadSingleFileToLimen] platform material upload failed', err);
        }
    }
    return info;
}
