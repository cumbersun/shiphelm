// CoSignal stores files by content hash. Keep the storage extension on user-facing names.
export function researchFileName(title: string, relativePath: string): string {
    const original = relativePath.split('/').pop() || '';
    const extension = original.match(/\.[^.]+$/)?.[0] || '';
    const name = title.trim().replace(/[\\/:*?"<>|]/g, '_');
    if (!name) return original;
    return name.toLowerCase().endsWith(extension.toLowerCase()) ? name : name + extension;
}
