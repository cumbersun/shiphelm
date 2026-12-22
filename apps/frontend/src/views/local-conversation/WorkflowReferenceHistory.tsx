import { DocumentTypeIcon, workflowDocumentType } from './DocumentTypeIcon';
import { useState } from 'react';
import { Input, Tooltip } from '@gate/gate-ui';
import { IconFileSymlink, IconSearch } from '@/ui/icons';
import { useQuery } from '@tanstack/react-query';
import { Eye } from 'lucide-react';
import { Dialog, InlineLoading, PopupMenu } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { DocumentPreview } from '../requirement-workflow/WorkflowDocumentPreview';
import type { DocumentMaterial } from '../requirement-workflow/runtimeApi';
import { ConversationMarkdown } from './ConversationMarkdown';
import { get } from './api';
import type { TaskMaterial } from './TaskMaterialPicker';
import type { Message } from './session';

function ReferencePreview({ file, workItemID, stepID }: { file: TaskMaterial; workItemID: string; stepID: string }) {
    const query = useQuery({ queryKey: ['workflow-reference-preview', workItemID, stepID, file.id], queryFn: () => get<TaskMaterial & { content?: string }>(`/work-items/${encodeURIComponent(workItemID)}/materials?id=${encodeURIComponent(file.id)}&workflow_step_id=${encodeURIComponent(stepID)}`), retry: false });
    if (query.isLoading) return <InlineLoading />;
    if (query.isError || query.data?.unavailable) return <div role="alert">{query.data?.unavailable || '文档暂时无法读取，请重试'}<button type="button" onClick={() => void query.refetch()}>重试</button></div>;
    return <ConversationMarkdown>{query.data?.content || ''}</ConversationMarkdown>;
}

export function WorkflowReferenceHistory({ messages, workItemID, stepID, documentURL, documents = [] }: { messages: Message[]; workItemID: string; stepID: string; documentURL?: string; documents?: DocumentMaterial[] }) {
    const [open, setOpen] = useState(false);
    const [search, setSearch] = useState('');
    const [preview, setPreview] = useState<TaskMaterial>();
    const files = [...new Map(messages.flatMap(message => message.content_meta?.materials || []).map(file => [file.id, file])).values()].map(file => {
        const document = documents.find(item => item.materialId === file.id);
        return document ? { ...workflowDocumentType(document), ...file } : file;
    }).filter(file => file.name.toLowerCase().includes(search.toLowerCase()));
    const material = documents.find(item => item.materialId === preview?.id);
    return <>
        <Tooltip label="本对话引用文档" opened={open ? false : undefined} position="top" withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} events={{ hover: true, focus: true }}><div className="wf-reference-tooltip">
        <PopupMenu open={open} onOpenChange={setOpen}>
            <PopupMenu.Trigger asChild><button className="cli-tool-trigger wf-reference-trigger" type="button" aria-label="本对话引用过的文件" ><IconFileSymlink size={16} stroke={1.5} aria-hidden /></button></PopupMenu.Trigger>
            <PopupMenu.Content side="top" align="start" sideOffset={10} size="sm" styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.requirementDetailModal + 10, width: 320, maxWidth: 'calc(100vw - 32px)', boxShadow: '0 8px 24px var(--app-shadow-pop)' } }} popupRender={() => <div className="wf-reference-history">
                <Input type="search" size="sm" leftSection={<IconSearch size={14} stroke={1.8} aria-hidden />} placeholder="搜索文件" aria-label="搜索引用记录" value={search} onChange={event => setSearch(event.target.value)} />
                <div className="wf-reference-list">{files.length ? files.map(file => <button className="wf-reference-file" type="button" key={file.id} aria-label={`预览引用文档 ${file.name}`} title={file.name} onClick={() => { setPreview(file); setOpen(false); }}>
                    <DocumentTypeIcon {...file} /><span><strong>{file.name}</strong><small>{file.kind === 'LINK' && <>{file.linkLabel || 'Lark 链接'} · </>}{file.source === 'Workflow' ? 'Workflow 文档' : file.source || '引用文档'}</small></span><Eye size={16} aria-hidden />
                </button>) : <EmptyState variant="compact" label="暂无引用记录" />}</div>
            </div>} />
        </PopupMenu>
        </div></Tooltip>
        {preview && <Dialog open onOpenChange={next => { if (!next) setPreview(undefined); }}><Dialog.Content title={preview.name} type="lg" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body>
            {material && documentURL ? <DocumentPreview url={documentURL} material={material} /> : <ReferencePreview file={preview} workItemID={workItemID} stepID={stepID} />}
        </Dialog.Body></Dialog.Content></Dialog>}
    </>;
}
