import { DocumentTypeIcon, type DocumentType } from './DocumentTypeIcon';
import { ExecutionResourceLoading } from './ExecutionResourceLoading';
import { useEffect, useRef, useState } from 'react';
import { Check } from 'lucide-react';
import { Button } from '@gate/gate-ui';
import { Dialog, InlineLoading } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { get } from './api';
export type TaskMaterial = DocumentType & { id: string; name: string; workflowInherited?: boolean; source?: string; version?: string; digest?: string; unavailable?: string };
type Preview = TaskMaterial & { content?: string };
export function TaskMaterialPicker({ workItemID, workflowStepID, open, onClose, value, onChange, disabled, inline = false }: { inline?: boolean; workflowStepID?: string; workItemID: string; open: boolean; onClose: () => void; value: TaskMaterial[]; onChange: (items: TaskMaterial[]) => void; disabled: boolean }) {
    const [items, setItems] = useState<TaskMaterial[]>([]);
    const [search, setSearch] = useState('');
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [previewID, setPreviewID] = useState('');
    const [preview, setPreview] = useState<Preview>();
    const [retry, setRetry] = useState(0);
    const panel = useRef<HTMLElement>(null);
    useEffect(() => {
        if (!inline || !open || previewID) return;
        const close = (event: PointerEvent) => {
            const target = event.target;
            if (target instanceof Element && !panel.current?.contains(target) && !target.closest('.cli-context-trigger')) onClose();
        };
        document.addEventListener('pointerdown', close);
        return () => document.removeEventListener('pointerdown', close);
    }, [inline, open, onClose, previewID]);
    const previewTrigger = useRef<HTMLButtonElement | null>(null);
    function closePreview() { setPreviewID(''); setPreview(undefined); requestAnimationFrame(() => previewTrigger.current?.focus()); }
    useEffect(() => {
        if (!open) return;
        let disposed = false;
        setLoading(true); setError(''); setSearch(''); setPreviewID('');
        void get<{ items: TaskMaterial[] }>(`/work-items/${encodeURIComponent(workItemID)}/materials${workflowStepID ? `?workflow_step_id=${encodeURIComponent(workflowStepID)}` : ''}`).then((data) => { if (!disposed) setItems(data.items); }).catch(() => { if (!disposed) setError('任务资料读取失败或无权访问，请重试'); }).finally(() => { if (!disposed) setLoading(false); });
        return () => { disposed = true; };
    }, [open, workItemID, workflowStepID, retry]);
    useEffect(() => {
        setPreview(undefined);
        if (!previewID || !open) return;
        let disposed = false;
        void get<Preview>(`/work-items/${encodeURIComponent(workItemID)}/materials?id=${encodeURIComponent(previewID)}${workflowStepID ? `&workflow_step_id=${encodeURIComponent(workflowStepID)}` : ''}`).then((data) => { if (!disposed) setPreview(data); }).catch(() => { if (!disposed) setPreview({ id: previewID, name: '', unavailable: '读取正文失败，请重新选择或检查权限' }); });
        return () => { disposed = true; };
    }, [previewID, workItemID, workflowStepID, open]);
    const available = [...new Map([...items, ...value.filter(item => item.workflowInherited)].map(item => [item.id, item])).values()];
    const filtered = available.filter((item) => `${item.name} ${item.source ?? ''}`.toLowerCase().includes(search.toLowerCase()));
    const contents = <>

        <div hidden={!inline && !!previewID}>{!inline && <input className="cli-path-input" aria-label="搜索任务资料" placeholder={workflowStepID ? '搜索前序产物或需求文档' : '搜索需求文档或附件'} value={search} onChange={(e) => { setSearch(e.target.value); setPreviewID(''); setPreview(undefined); }} />}
        {loading ? <ExecutionResourceLoading kind="materials" label="正在加载任务资料" /> : error ? <p role="alert">{error}<button type="button" onClick={() => setRetry((n) => n + 1)}>重试</button></p> : <div className="cli-material-list">{!filtered.length ? <EmptyState label="暂无可用资料" /> : filtered.map((item) => {
            const selected = value.find((row) => row.id === item.id);
            const checked = !!selected;
            if (inline) return <button className="cli-material-row cli-material-inline-row" key={item.id} type="button" aria-label={`选择 ${item.name}`} aria-pressed={checked} title={selected?.workflowInherited ? '前序节点生成的产物，自动引用且不可取消' : undefined} disabled={disabled || !!selected?.workflowInherited || (!checked && (!!item.unavailable || value.filter(row => !row.workflowInherited).length >= 8))} onClick={() => onChange(checked ? value.filter((row) => row.id !== item.id) : [...value, item])}>
                <DocumentTypeIcon {...item} /><span className="cli-material-inline-name">{item.name}</span>{item.kind === 'LINK' && <small>{item.linkLabel || 'Lark 链接'}</small>}{item.source && <small>{item.source}</small>}{item.unavailable && <small>{item.unavailable}</small>}
                <span className="cli-material-check">{checked && <Check size={18} aria-hidden />}</span>
            </button>;
            return <div className="cli-material-row" key={item.id}><label><input type="checkbox" aria-label={`选择 ${item.name}`} checked={checked} title={selected?.workflowInherited ? '前序节点生成的产物，自动引用且不可取消' : undefined} disabled={disabled || !!selected?.workflowInherited || (!checked && (!!item.unavailable || value.filter(row => !row.workflowInherited).length >= 8))} onChange={() => onChange(checked ? value.filter((row) => row.id !== item.id) : [...value, item])} /><DocumentTypeIcon {...item} /><span>{item.name}{item.kind === 'LINK' && <small>{item.linkLabel || 'Lark 链接'}</small>}{item.source && <small>{item.source}</small>}{item.unavailable && <small>{item.unavailable}</small>}</span></label><button type="button" disabled={!!item.unavailable} aria-label={`预览 ${item.name}`} onClick={(event) => { previewTrigger.current = event.currentTarget; setPreviewID(item.id); }}>预览</button></div>;
        })}</div>}</div>
        {!inline && previewID && <section className="cli-material-detail" role="region" aria-label="资料预览">
            <div className="cli-material-detail-actions"><button type="button" onClick={closePreview}>← 返回列表</button><button type="button" aria-label="关闭预览" onClick={closePreview}>关闭预览</button></div>
            <h3>{preview?.name || items.find((item) => item.id === previewID)?.name}</h3>
            {(preview?.source || items.find((item) => item.id === previewID)?.source) && <p className="cli-request-hint">{preview?.source || items.find((item) => item.id === previewID)?.source}</p>}
            {!preview ? <InlineLoading /> : preview.unavailable ? <p role="alert">{preview.unavailable}</p> : <pre>{preview.content}</pre>}
        </section>}
        {!inline && <Dialog.Footer><div className="cli-resource-footer"><span className="cli-resource-count" aria-live="polite">已选 {value.filter(row => !row.workflowInherited).length}/8{value.some(row => row.workflowInherited) && <> · 自动带入 {value.filter(row => row.workflowInherited).length} 份</>}</span><Button type="primary" onClick={onClose}>完成</Button></div></Dialog.Footer>}
    </>;
    if (inline) return open ? <section ref={panel} className="cli-context-suggestions cli-material-suggestions" aria-label="选择任务资料" onKeyDown={(event) => { if (event.key === 'Escape') { event.stopPropagation(); onClose(); } }}>{contents}</section> : null;
    return <Dialog open={open} onOpenChange={(next) => { if (!next) onClose(); }}><Dialog.Content title="添加任务资料" type="md" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>{contents}</Dialog.Content></Dialog>;
}
