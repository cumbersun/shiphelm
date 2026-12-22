import { EmptyState } from '@/ui/EmptyState';
import { createPortal } from 'react-dom';
import { IconPlus, IconFile, IconLink } from '@tabler/icons-react';
import { PopupMenu } from '@/ui/PopupMenu';
import { documentAddMenuStyles } from '../requirement-lifecycle/documentAddMenuStyles';
import { useRef, useState } from 'react';
import { Button, Input, Select } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { useCreateRequirementArtifactLinkMutation } from '@/api/requirementApi';
import { request } from '@/utils/request';
import type { WorkItem } from '@/types/requirementWorkflow';
import { MAX_ARTIFACT_UPLOAD_SIZE_BYTES } from '../requirement-lifecycle/artifactUpload';
import { useWorkflowLarkLink } from './useWorkflowLarkLink';
import { pickWorkflowFile } from './gatewayDocuments';
import type { GatewayDocument, StepDetail } from './runtimeApi';

export function WorkflowManualDocuments({ workItem, detail, url, refetch, headerTarget, emptyLabel, empty = false }: { headerTarget?: HTMLElement | null; empty?: boolean; emptyLabel?: string; workItem: WorkItem; detail: StepDetail; url: string; refetch: () => Promise<void> }) {
    const [mode, setMode] = useState<'file' | 'link'>();
    const [outputId, setOutputId] = useState('');
    const [file, setFile] = useState<GatewayDocument>();
    const { link, setLink, title, setTitle, hint, reset } = useWorkflowLarkLink(mode === 'link');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    // A successful storage write is reused if Workflow registration needs retry.
    const stored = useRef<string>();
    const locked = useRef(false);
    const local = useRef<GatewayDocument>();
    const createLink = useCreateRequirementArtifactLinkMutation(workItem.requirementId);
    const declarations = (detail.config.outputs || []).filter(o => ['FILE', 'MARKDOWN', 'HTML', 'TEXT'].includes(o.type));
    const options = declarations;
    const open = (next: 'file' | 'link') => {
        setMode(next); setOutputId(declarations[0]?.id || '');
        setFile(undefined); reset(); setError(''); stored.current = undefined; local.current = undefined;
    };
    const pick = async () => {
        if (locked.current) return;
        locked.current = true; setBusy(true); setError('');
        try { const selected = await pickWorkflowFile(); if (selected) setFile(selected); }
        catch (e) { setError(e instanceof Error ? e.message : '文件选择失败，请重试'); }
        finally { locked.current = false; setBusy(false); }
    };
    const save = async () => {
        if (locked.current) return;
        locked.current = true; setBusy(true); setError('');
        try {
            if (!outputId) throw new Error('请选择产物分类');
            if (!stored.current && !local.current) {
                if (mode === 'file') {
                    if (!file) throw new Error('请选择本地文件');
                    if (file.size > MAX_ARTIFACT_UPLOAD_SIZE_BYTES) throw new Error('文件不能超过 100 MiB');
                    const type = declarations.find(o => o.id === outputId)?.type;
                    const ext = file.name.split('.').pop()?.toLowerCase();
                    if (type === 'MARKDOWN' && !['md', 'markdown'].includes(ext || '') || type === 'HTML' && !['html', 'htm'].includes(ext || '') || type === 'TEXT' && ext !== 'txt') throw new Error('文件格式与产物配置不一致');
                    local.current = file;
                } else {
                    const parsed = new URL(link.trim());
                    if (parsed.protocol !== 'https:' || parsed.username || parsed.password || parsed.port || !/(^|\.)(feishu\.cn|larksuite\.com)$/.test(parsed.hostname) || !/^\/(docx|docs|wiki|sheets|base|slides)\/[^/]+/.test(parsed.pathname)) throw new Error('请输入有效的 Lark 或飞书文档 HTTPS 链接');
                    const result = await createLink.mutateAsync({ workItemId: workItem.id, nodeId: workItem.requirementNodeId, artifactType: 'WORK_ITEM_INPUT', title: title.trim() || undefined, url: link.trim() });
                    stored.current = result.artifactId || result.id;
                }
                if (!stored.current && !local.current) throw new Error('文件已保存但未返回文档标识，请刷新核对需求文档');
            }
            const current = (await request.get<StepDetail>(url)).data;
            if (current.step.inputRevision !== detail.step.inputRevision) throw new Error('节点已重新处理，请刷新页面后添加');
            const output = current.outputs.find(o => o.outputId === outputId);
            await request.post(url + '/documents/add', { ...(local.current ? { gatewayFile: local.current } : { artifactId: stored.current }), outputId, expectedInputRevision: detail.step.inputRevision, expectedMaterialVersion: output?.materialVersion });
            await refetch(); setMode(undefined); stored.current = undefined; local.current = undefined;
        } catch (e) { setError(`${e instanceof Error ? e.message : '添加失败'}${local.current ? '。文件仅保存在本机，重试只登记文件信息。' : stored.current ? '。链接已保存，重试只登记到当前节点。' : ''}`); }
        finally { setBusy(false); locked.current = false; }
    };
    if (!declarations.length) return null;
    const menu = <PopupMenu>
        <PopupMenu.Trigger><button type="button" className="wf-document-add-trigger" aria-label="添加文档" title="添加文档"><IconPlus size={16} aria-hidden /></button></PopupMenu.Trigger>
        <PopupMenu.Content size="sm" align="end" classNames={documentAddMenuStyles} menu={[
            { key: 'file', label: '添加本地文件', icon: <IconFile size={20} aria-hidden />, onClick: () => open('file') },
            { key: 'link', label: '添加 Lark 文档链接', icon: <IconLink size={20} aria-hidden />, onClick: () => open('link') },
        ]} />
    </PopupMenu>;
    return <>
        {headerTarget ? createPortal(menu, headerTarget) : headerTarget === undefined ? menu : null}
        {empty && <div className="wf-document-add-empty"><div><EmptyState variant="compact" label={emptyLabel || "暂无产物"} /></div></div>}
        <Dialog open={Boolean(mode)} onOpenChange={v => { if (!v && !busy) setMode(undefined); }}><Dialog.Content type="sm" title={mode === 'file' ? '添加本地文件' : '添加 Lark 文档链接'} zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
            <Dialog.Body><div className="flex flex-col gap-4">
                <label>产物分类<Select aria-label="产物分类" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal + 1} allowDeselect={false} data={options.map(o => ({ value: o.id, label: o.name }))} value={outputId} onChange={(v: string | null) => setOutputId(v || '')} disabled={busy || Boolean(stored.current || local.current)} /></label>
                {mode === 'file' ? <>
                    <label>文档名称<Input aria-label="文档名称" readOnly value={file?.name || ''} placeholder="点击选择本地文件" className="cursor-pointer" disabled={busy || Boolean(stored.current || local.current)} onClick={() => void pick()} onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); void pick(); } }} /></label>
                    {file && <p className="wf-note break-all">{file.path}</p>}
                    <p className="wf-note">关联电脑上的原文件，编辑将直接保存到原文件；添加不会上传，需要时可在文档菜单中上传到需求文档。</p>
                </> : <>
                    <label>文档名称<Input aria-label="文档名称" value={title} onChange={e => setTitle(e.currentTarget.value)} disabled={busy || Boolean(stored.current)} /></label>
                    <label>Lark 文档链接<Input aria-label="Lark 文档链接" value={link} onChange={e => setLink(e.currentTarget.value)} disabled={busy || Boolean(stored.current)} /></label>
                    {hint && <p className="wf-note" role="status">{hint}</p>}
                    <p className="wf-note">保存在线文档链接，访问权限由 Lark 管理，不会下载或读取正文。</p>
                </>}
                {error && <p role="alert">{error}</p>}
            </div></Dialog.Body><Dialog.Footer><div className="flex justify-end gap-2"><Button type="secondary" disabled={busy} onClick={() => setMode(undefined)}>取消</Button><Button type="primary" disabled={busy} onClick={() => void save()}>{busy ? '正在添加…' : stored.current || local.current ? '重试登记' : '添加到当前节点'}</Button></div></Dialog.Footer>
        </Dialog.Content></Dialog>
    </>;
}
