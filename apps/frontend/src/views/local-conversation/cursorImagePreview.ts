import { localDocument } from './api';

// Read through the existing workspace-scoped download API; never load a CLI path
// as a browser URL. Return a data URL so closing/replacing previews leaks no blob URL.
export async function cursorImagePreview(workspaceRef: string, path: string): Promise<string> {
    const extension = path.split('.').pop()?.toLowerCase() || '';
    const mime = ({ png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp' } as Record<string, string>)[extension];
    if (!mime) throw new Error('此图片格式暂不支持预览');
    const blob = await localDocument(workspaceRef, path);
    if (blob.size > 10 * 1024 * 1024) throw new Error('图片超过 10 MB，暂不支持预览');
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onerror = () => reject(new Error('图片读取失败'));
        reader.onload = () => resolve(String(reader.result));
        reader.readAsDataURL(new Blob([blob], { type: mime }));
    });
}
