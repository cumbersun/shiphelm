export const MAX_ARTIFACT_UPLOAD_SIZE_BYTES = 100 * 1024 * 1024;

export const ARTIFACT_UPLOAD_ACCEPT = '.md,.markdown,.html,.htm,.xmind';

export const ARTIFACT_UPLOAD_SUPPORTED_DESCRIPTION = '.md、.html、.xmind';

const ARTIFACT_UPLOAD_EXTENSIONS = new Set(['md', 'markdown', 'html', 'htm', 'xmind']);

function artifactUploadExtension(fileName: string): string {
    return fileName.trim().split(/[/\\]/).pop()?.match(/\.([A-Za-z0-9]+)$/)?.[1]?.toLowerCase() ?? '';
}

export function isAllowedArtifactUploadFileName(fileName: string): boolean {
    return ARTIFACT_UPLOAD_EXTENSIONS.has(artifactUploadExtension(fileName));
}

export function isAllowedArtifactUploadFile(file: Pick<File, 'name'>): boolean {
    return isAllowedArtifactUploadFileName(file.name);
}

export function getArtifactUploadFormat(fileName: string): string | undefined {
    const extension = artifactUploadExtension(fileName);
    if (extension === 'md' || extension === 'markdown') return 'markdown';
    if (extension === 'html' || extension === 'htm') return 'html';
    return undefined;
}
