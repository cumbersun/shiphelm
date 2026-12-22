import { DetailFields } from './MaterialDetails';
import { resolveOutputUsage } from '../workflow/outputUsage';
import { useState } from 'react';
import { useWorkflowLinkPreview } from './useWorkflowLinkPreview';
import { parseJSONPresentation } from './jsonPresentation';
import { MaterialCard } from './WorkflowMaterialCard';
import { MaterialMenuBoundary } from './MaterialMenuBoundary';
import { EmptyState } from '@/ui/EmptyState';
import type { DocumentMaterial, StepDetail } from './runtimeApi';

function isObject(value: unknown): value is Record<string, unknown> {
    return value !== null && typeof value === 'object' && !Array.isArray(value);
}
function safeLink(value: unknown): string | undefined {
    if (typeof value !== 'string') return undefined;
    try {
        const url = new URL(value);
        if ((url.protocol === 'https:' || url.protocol === 'http:') && !url.username && !url.password) return url.href;
    } catch { /* Invalid links never become navigation targets. */ }
    return undefined;
}
function displayText(value: unknown): string {
    return typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean' ? String(value) : '';
}

// Shared with the enclosing list so filtered/empty JSON does not suppress its empty state.
export function hasVisibleJSONOutput(data?: Record<string, unknown>): boolean {
    if (!data) return false;
    const config = parseJSONPresentation(data.display);
    if (!config) return true; // Existing generic raw-object presentation.
    const list = data[config.listField];
    return Array.isArray(list) && list.some(item => isObject(item) && (!config.onlyLinked || !!(config.linkField && safeLink(item[config.linkField]))));
}

export function WorkflowJSONOutputs({ detail, category = '', classified = false, showEmpty = Boolean(category), hideEmptyLists = false, onToggleEntry }: { hideEmptyLists?: boolean; showEmpty?: boolean; onToggleEntry?: (material: DocumentMaterial) => Promise<void>; detail: StepDetail; category?: string; classified?: boolean }) {
    const linkPreview = useWorkflowLinkPreview();
    const [changing, setChanging] = useState(false);
    return <>{linkPreview.dialog}{(detail.config.outputs || []).filter(decl => decl.type === 'JSON' && (!category || decl.name === category)).map(decl => {
        const output = detail.outputs.find(output => output.outputId === decl.id);
        const data = output?.structuredData;
        if (hideEmptyLists && !hasVisibleJSONOutput(data)) return null;
        if (!data && !showEmpty) return null;
        const config = parseJSONPresentation(data?.display);
        const list = config && data?.[config.listField];
        const entries = Array.isArray(list) ? list.map((item, index) => ({ item, index })).filter((entry): entry is { item: Record<string, unknown>; index: number } => isObject(entry.item)).map(({ item, index }) => ({ item, index, href: config?.linkField ? safeLink(item[config.linkField]) : undefined })) : [];
        const visible = config?.onlyLinked ? entries.filter(entry => entry.href) : entries;
        const notes = config?.notesField && data?.[config.notesField];
        return <section className="wf-json-output" aria-label={decl.name} key={decl.id}>
            {!data ? <EmptyState variant="compact" label={`暂无${decl.name}`} /> : config?.mode === 'LIST' ? <>
                {!Array.isArray(list) ? <EmptyState variant="compact" label="产物数据与列表展示描述不匹配" /> : visible.length === 0 ? <EmptyState variant="compact" label={(list.length > 0 ? config.filteredEmptyText : config.emptyText) || '暂无数据'} /> : <MaterialMenuBoundary><ul className="wf-json-list">{visible.map(({ item, href, index }) => {
                    const title = displayText(item[config.titleField]) || href || '未命名产物';
                    const entry = output?.structuredMaterials?.find(material => material.entryIndex === index);
                    const open = () => { if (href) linkPreview.open(href); };
                    return <li key={entry?.materialId || index}><MaterialCard listStyle={classified ? "classified" : "documents"} document={{ kind: 'LINK' }}
                        material={{ id: entry?.materialId || `${decl.id}:${index}`, name: title, version: output?.draftVersion || 1, format: 'link', body: '', url: href, category: classified ? decl.name : undefined, excluded: resolveOutputUsage(decl) === 'DELIVERABLE' ? false : entry?.excludedFromNext ?? output?.excludedFromNext, group: 'output', origin: 'generated', read: 'ready' }}
                        previewHref={href} onPreview={open} onPreviewLink={event => linkPreview.onClick(event, href)}
                        disabled={changing} onExclude={resolveOutputUsage(decl) === 'REFERENCE' && entry && onToggleEntry ? async () => { setChanging(true); try { await onToggleEntry(entry); } finally { setChanging(false); } } : undefined}
                        details={<DetailFields data={item} fields={config.detailFields} />}
                    /></li>;
                })}</ul></MaterialMenuBoundary>}
                {Array.isArray(notes) && notes.filter((item): item is string => typeof item === 'string').map((item, index) => <p key={index} className="text-text-text-secondary">{item}</p>)}
                {config.showRaw !== false && <details><summary>查看完整 JSON</summary><pre className="whitespace-pre-wrap break-words">{JSON.stringify(data, null, 2)}</pre></details>}
            </> : <pre className="whitespace-pre-wrap break-words">{JSON.stringify(data, null, 2)}</pre>}
        </section>;
    })}</>;
}
