import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { BrowserDocument } from './runtimeApi';

const database = () => new Promise<IDBDatabase>((resolve, reject) => {
    const request = indexedDB.open('codrive-workflow-local-files', 1);
    request.onupgradeneeded = () => request.result.createObjectStore('files');
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(new Error('无法打开本地文件存储，请检查浏览器存储权限'));
});
const key = (id: string) => `${useCurrentUserStore.getState().user?.userId || ''}:${id}`;
export const browserDocumentStore = {
    async save(id: string, file: File): Promise<void> {
        const db = await database();
        return new Promise((resolve, reject) => {
            const tx = db.transaction('files', 'readwrite');
            tx.objectStore('files').put(file, key(id));
            tx.oncomplete = () => { db.close(); resolve(); };
            tx.onabort = tx.onerror = () => { db.close(); reject(new Error('本地文件保存失败，请检查浏览器剩余空间')); };
        });
    },
    async load(id: string): Promise<Blob | undefined> {
        const db = await database();
        return new Promise((resolve, reject) => {
            const tx = db.transaction('files', 'readonly');
            const request = tx.objectStore('files').get(key(id));
            tx.oncomplete = () => { db.close(); resolve(request.result); };
            tx.onabort = tx.onerror = () => { db.close(); reject(new Error('本地文件读取失败，请重新添加文件')); };
        });
    },
};
export async function fileChecksum(file: Blob) {
    const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
    return Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, '0')).join('');
}
export async function saveBrowserDocument(file: File): Promise<BrowserDocument> {
    const descriptor = { id: crypto.randomUUID(), name: file.name, size: file.size, sha256: await fileChecksum(file) };
    await browserDocumentStore.save(descriptor.id, file);
    return descriptor;
}
export async function readBrowserDocument(source: BrowserDocument): Promise<File> {
    const blob = await browserDocumentStore.load(source.id);
    if (!blob) throw new Error('当前浏览器没有这份本地文件，请重新添加文件；文件尚未上传');
    if (blob.size !== source.size || await fileChecksum(blob) !== source.sha256) throw new Error('本地文件校验失败，请重新添加文件');
    return new File([blob], source.name, { type: blob.type });
}
