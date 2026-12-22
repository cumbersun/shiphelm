export function resolveAttachmentFileName(fileUrl: string, originalName?: string): string {
    if (originalName?.trim()) return originalName;
    const cleanUrl = fileUrl.split('?')[0] ?? fileUrl;
    const name = cleanUrl.split('/').pop();
    if (!name) return '附件';
    try {
        return decodeURIComponent(name);
    } catch {
        return name;
    }
}
