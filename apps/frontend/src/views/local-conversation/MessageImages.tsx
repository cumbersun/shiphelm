import { useEffect, useRef, useState } from 'react';
import { conversationMemoryKey, readConversationMemory, writeConversationMemory } from './conversationMemory';
import { InlineLoading } from '@/ui';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';

export type ImageReference = { id: string; gateway_id: string; name: string; mime_type: string; size_bytes: number };
type DraftImage = { key: string; url: string; name: string; reference?: ImageReference; error?: string; restoring?: boolean; needsRestore?: boolean };
const imageEndpoint = 'http://127.0.0.1:18082/api/execution/v1/attachments/images';
export async function uploadPastedImage(file: File, gatewayID: string): Promise<ImageReference> {
    const response = await fetch(imageEndpoint, { method: 'POST', credentials: 'omit', signal: AbortSignal.timeout(30000), headers: { 'Content-Type': file.type, 'X-Gateway-ID': gatewayID }, body: file });
    if (!response.ok) throw new Error(response.status === 404 ? 'Gateway 尚不支持图片，请更新并重启' : '图片保存失败，请检查本机 Gateway 或临时空间');
    const result = await response.json();
    if (!result?.data?.id || result.data.gateway_id !== gatewayID) throw new Error('图片保存响应不兼容');
    return result.data;
}

export function useImageDrafts(scope: string, gatewayID?: string, memoryScope?: string) {
    const cache = useRef(new Map<string, DraftImage[]>());
    const alive = useRef(true);
    const [, refresh] = useState(0);
    const [error, setError] = useState('');
    useEffect(() => { alive.current = true; return () => { alive.current = false; for (const items of cache.current.values()) for (const item of items) URL.revokeObjectURL(item.url); }; }, []);
    useEffect(() => { setError(''); }, [scope]);
    const persist = (id: string) => {
        const items = (cache.current.get(id) ?? []).map(({ key, name, reference }) => ({ key, name, reference }));
        if (!writeConversationMemory(conversationMemoryKey(memoryScope, id === 'draft' ? '' : id, 'images'), items)) setError('浏览器无法保存图片草稿，刷新后需重新粘贴图片');
    };
    if (!cache.current.has(scope)) {
        const saved = readConversationMemory<DraftImage[]>(conversationMemoryKey(memoryScope, scope === 'draft' ? '' : scope, 'images'));
        cache.current.set(scope, Array.isArray(saved) ? saved.filter((item) => item && typeof item.key === 'string' && typeof item.name === 'string').slice(0, 6).map((item) => {
            const ref = item.reference;
            const valid = ref && typeof ref.id === 'string' && typeof ref.gateway_id === 'string' && typeof ref.name === 'string' && ['image/png', 'image/jpeg'].includes(ref.mime_type) && typeof ref.size_bytes === 'number';
            return { key: item.key, name: item.name, url: '', reference: valid ? ref : undefined, needsRestore: !!valid, error: valid ? undefined : '图片尚未保存到本机' };
        }) : []);
    }
    const images = cache.current.get(scope) ?? [];
    useEffect(() => {
        for (const item of images) {
            if (!item.needsRestore || item.restoring || !gatewayID || item.reference?.gateway_id !== gatewayID) continue;
            item.restoring = true;
            void fetch(`${imageEndpoint}/content`, { method: 'POST', credentials: 'omit', signal: AbortSignal.timeout(10000), headers: { 'Content-Type': 'application/json', 'X-Gateway-ID': gatewayID }, body: JSON.stringify(item.reference) }).then(async (response) => {
                if (!response.ok) throw new Error('图片已失效或本机未连接');
                const blob = await response.blob();
                if (alive.current && cache.current.get(scope)?.includes(item)) item.url = URL.createObjectURL(blob);
            }).catch(() => { item.error = '图片已失效或本机未连接'; }).finally(() => { item.restoring = false; item.needsRestore = false; update(); });
        }
    }, [scope, gatewayID]);
    const update = () => { if (alive.current) refresh((n) => n + 1); };
    const remove = (key: string) => {
        const items = cache.current.get(scope) ?? [];
        const item = items.find((row) => row.key === key); if (item) URL.revokeObjectURL(item.url);
        cache.current.set(scope, items.filter((row) => row.key !== key)); persist(scope); update();
    };
    const clear = (key: string, sent?: string[]) => {
        const items = cache.current.get(key) ?? [];
        for (const item of items) if (!sent || sent.includes(item.key)) URL.revokeObjectURL(item.url);
        cache.current.set(key, items.filter((item) => sent && !sent.includes(item.key))); persist(key); update();
    };
    const add = (files: File[]) => {
        if (!gatewayID) { setError('请先连接当前账号的本机 Gateway，再粘贴图片'); return; }
        if ((cache.current.get(scope)?.length ?? 0) + files.length > 6) { setError('每次请求最多 6 张图片'); return; }
        if (files.some((file) => !['image/png', 'image/jpeg'].includes(file.type) || file.size > 10 * 1024 * 1024)) { setError('支持 PNG、JPEG，每张不超过 10 MB'); return; }
        setError('');
        for (const file of files) {
            const item: DraftImage = { key: crypto.randomUUID(), url: URL.createObjectURL(file), name: file.name || '粘贴图片' };
            cache.current.set(scope, [...(cache.current.get(scope) ?? []), item]);
            persist(scope);
            void uploadPastedImage(file, gatewayID).then((reference) => { item.reference = reference; }).catch((e) => { item.error = e instanceof Error ? e.message : '图片保存失败'; }).finally(() => { if (alive.current) { persist(scope); update(); } });
        }
        update();
    };
    const bindingChanged = !!gatewayID && images.some((item) => item.reference && item.reference.gateway_id !== gatewayID);
    return { images, error: bindingChanged ? '本机绑定已改变，请移除图片后重新粘贴' : error, add, remove, clear, blocked: images.some((item) => !item.reference || !item.url || !!item.error || item.reference.gateway_id !== gatewayID), references: images.flatMap((item) => item.reference ? [item.reference] : []) };
}

export function DraftImages({ images, disabled, onRemove }: { images: DraftImage[]; disabled: boolean; onRemove: (key: string) => void }) {
    if (!images.length) return null;
    return <div className="cli-message-images">{images.map((item) => <div key={item.key} className="cli-message-image"><button type="button" aria-label={`预览 ${item.name}`} disabled={!item.url} onClick={() => openPreviewModal({ url: item.url, fileName: item.name, kind: 'image' })}>{item.url ? <img src={item.url} alt={item.name} /> : <span>{item.name}</span>}</button><button type="button" aria-label={`移除图片 ${item.name}`} disabled={disabled} onClick={() => onRemove(item.key)}>×</button>{item.error ? <small role="alert">{item.error}；请移除后重新粘贴。</small> : !item.reference || item.needsRestore || item.restoring ? <InlineLoading /> : null}</div>)}</div>;
}

function SavedImage({ reference }: { reference: ImageReference }) {
    const [url, setURL] = useState('');
    const [failed, setFailed] = useState(false);
    const [retry, setRetry] = useState(0);
    useEffect(() => {
        let disposed = false; let blobURL = '';
        setFailed(false); setURL('');
        void fetch(`${imageEndpoint}/content`, { method: 'POST', credentials: 'omit', signal: AbortSignal.timeout(10000), headers: { 'Content-Type': 'application/json', 'X-Gateway-ID': reference.gateway_id }, body: JSON.stringify(reference) }).then(async (response) => {
            if (!response.ok) throw new Error('unavailable');
            const blob = await response.blob();
            if (disposed) return;
            blobURL = URL.createObjectURL(blob); setURL(blobURL);
        }).catch(() => { if (!disposed) setFailed(true); });
        return () => { disposed = true; if (blobURL) URL.revokeObjectURL(blobURL); };
    }, [reference.id, reference.gateway_id, retry]);
    return failed ? <button type="button" onClick={() => setRetry((n) => n + 1)}>图片已失效或本机未连接，点击重试</button> : url ? <button type="button" aria-label={`预览 ${reference.name}`} onClick={() => openPreviewModal({ url, fileName: reference.name, kind: 'image' })}><img src={url} alt={reference.name} /></button> : <InlineLoading />;
}
export function MessageImages({ images }: { images?: ImageReference[] }) {
    return images?.length ? <div className="cli-message-images">{images.map((image) => <SavedImage key={image.id} reference={image} />)}</div> : null;
}
