import { useEffect, useRef, useState } from 'react';
import { Button, showNotification } from '@gate/gate-ui';
import { MoreVertical, Upload, Trash2, FolderOpen, Copy, Download, ExternalLink, FileText, AppWindow, X } from 'lucide-react';
import { Dialog, PopupMenu } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { copyText } from '@/utils/clipboard';
import { request } from '@/utils/request';
import { localDocument, localGet, type Workspace } from './api';
import { ArtifactUpload, type UploadContext } from './ArtifactUpload';
import { sensitiveArtifact, type ArtifactCandidate } from './artifactCandidates';
import { isAllowedArtifactUploadFileName } from '../requirement-lifecycle/artifactUpload';
import { FileTypeIcon } from './FileTypeIcon';
import '@/components/execution-workspace/ArtifactSurface.css';

type Location = { directory: Workspace; path: string };
export type ArtifactActions = { context: UploadContext; resolve: (file: ArtifactCandidate) => Promise<Location>; onChanged: () => void };
export function ArtifactRow({ file, name, onOpen, actions }: { file: ArtifactCandidate; name: string; onOpen: () => void; actions?: ArtifactActions }) {
    const [menu, setMenu] = useState(false);
    const [busy, setBusy] = useState(false);
    const [confirm, setConfirm] = useState<'remove' | 'trash'>();
    const [error, setError] = useState('');
    const controller = useRef<AbortController>();
    const lock = useRef(false);
    useEffect(() => () => controller.current?.abort(), []);
    const absolutePath = file.absolutePath || `${file.directoryGroup || ''}/${file.path}`;
    const textFile = /\.(md|markdown|txt|html?|json|csv)$/i.test(file.path);
    const canPublish = !file.unavailable && !sensitiveArtifact(absolutePath) && isAllowedArtifactUploadFileName(file.path);
    const notify = (message: string) => showNotification({ type: 'success', message });
    const nativeAction = async (action: string, location: Location) => {
        controller.current?.abort(); controller.current = new AbortController();
        const response = await fetch('http://127.0.0.1:18082/api/execution/v1/files/action', { method: 'POST', credentials: 'omit', signal: controller.current.signal, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action, workspace_ref: location.directory.workspace_ref, path: location.path }) });
        const result = await response.json().catch(() => null);
        if (!response.ok) {
            const code = result?.data?.error_code;
            throw new Error(response.status === 404 || response.status === 405 ? '文件不存在或 Gateway 版本过旧，请检查文件并更新 Gateway 后重试' : code === 'destination_exists' ? '目标文件已存在，请另存为其他名称' : code === 'file_action_busy' ? '请先完成或取消已打开的系统窗口' : '本机文件操作失败，请检查文件、Gateway 和 macOS 权限后重试');
        }
        return result.data as { cancelled: boolean };
    };
    const perform = async (operation: () => Promise<void>) => {
        if (lock.current) return; lock.current = true; setBusy(true); setError(''); setMenu(false);
        try { await operation(); } catch (e) { if (!(e instanceof DOMException && e.name === 'AbortError')) setError(e instanceof Error ? e.message : '操作失败，请重试'); }
        finally { lock.current = false; setBusy(false); }
    };
    const copy = async (text: string) => { if (!await copyText(text)) throw new Error('复制失败，请重试'); notify('已复制'); };
    const local = (action: string) => void perform(async () => {
        const location = await actions!.resolve(file);
        if (action === 'content') { const data = await localGet<{ content: string }>(`/files/content?${new URLSearchParams({ workspace_ref: location.directory.workspace_ref, path: location.path })}`); await copy(data.content); }
        else { const result = await nativeAction(action, location); if (action === 'save-as' && !result.cancelled) notify('已另存为'); }
    });
    return <div className="cli-artifact-row workspace-artifact-card" data-menu-open={menu || undefined} aria-busy={busy}>
        <button className="cli-artifact-leaf" aria-label={name} disabled={file.unavailable} title={file.unavailable ? `${file.path} · 来自其他设备或旧绑定，不能在当前绑定直接读取` : file.path} onClick={onOpen}><FileTypeIcon path={file.path} /><span>{name}</span></button>
        <div className="cli-artifact-row-end"><small className="cli-artifact-status">{file.status === 'published' ? '已发布' : '未发布'}{file.unavailable ? ' · 其他绑定' : ''}</small>
            {actions && <ArtifactUpload mode="publish" context={{ ...actions.context, canUpload: actions.context.canUpload && canPublish }} onUploaded={(paths) => { if (paths.length) actions.onChanged(); }} prepare={async () => {
                const location = await actions.resolve(file); const blob = await localDocument(location.directory.workspace_ref, location.path);
                return [{ path: file.path, sourcePath: absolutePath, localArtifactID: file.id, file: new File([blob], name, { type: blob.type }) }];
            }} renderTrigger={(publish, publishing, enabled) => <PopupMenu open={menu} onOpenChange={setMenu} disabled={busy || publishing}>
                <PopupMenu.Trigger><button type="button" className="cli-artifact-more workspace-artifact-action" aria-label={`${name}的更多操作`}><MoreVertical size={14} aria-hidden /></button></PopupMenu.Trigger>
                <PopupMenu.Content aria-label="文档操作" styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.globalNavigation, minWidth: 200 } }} popupRender={({ menu: items }) => <div className="cli-artifact-menu">{items.map((item) => <button type="button" key={item.key} className={item.key === 'remove' || item.key === 'trash' ? 'cli-artifact-danger' : ''} disabled={item.disabled} onClick={() => { setMenu(false); item.onClick?.(); }}>{item.icon}{item.label}</button>)}</div>} menu={[
                    { key: 'publish', label: file.status === 'published' ? '再次发布到任务文档' : '发布到任务文档', icon: <Upload size={14} />, disabled: !enabled, onClick: publish },
                    { key: 'open', label: '使用默认应用打开', icon: <ExternalLink size={14} />, disabled: file.unavailable, onClick: () => local('open') },
                    { key: 'open-with', label: '打开方式…', icon: <AppWindow size={14} />, disabled: file.unavailable, onClick: () => local('open-with') },
                    { key: 'save-as', label: '另存为…', icon: <Download size={14} />, disabled: file.unavailable, onClick: () => local('save-as') },
                    { key: 'path', label: '复制路径', icon: <Copy size={14} />, onClick: () => void perform(() => copy(absolutePath)) },
                    { key: 'content', label: '复制文件内容', icon: <FileText size={14} />, disabled: file.unavailable || !textFile, onClick: () => local('content') },
                    { key: 'reveal', label: '在 Finder 中显示', icon: <FolderOpen size={14} />, disabled: file.unavailable, onClick: () => local('reveal') },
                    { key: 'remove', label: '删除产物记录', icon: <X size={14} />, disabled: !file.id, onClick: () => { setError(''); setConfirm('remove'); } },
                    { key: 'trash', label: '移到废纸篓', icon: <Trash2 size={14} />, disabled: file.unavailable || !file.id, onClick: () => { setError(''); setConfirm('trash'); } },
                ]} />
            </PopupMenu>} />}
        </div>
        {error && !confirm && <p role="alert" className="cli-artifact-action-error">{error}</p>}
        <Dialog open={!!confirm} onOpenChange={(open) => { if (!open && !busy) setConfirm(undefined); }}><Dialog.Content title={confirm === 'trash' ? '移到废纸篓' : '删除产物记录'} type="sm" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}>
            <p>{name}</p><p>{confirm === 'trash' ? '将本地文件移到废纸篓，并移除产物记录；已发布的任务文档保留。可在 Finder 废纸篓中恢复文件。' : '仅从会话产物列表移除此记录，本地文件和已发布的任务文档均保留。'}</p>{error && <p role="alert">{error}</p>}
            <Dialog.Footer><div className="cli-action-group cli-dialog-actions"><Button type="secondary" disabled={busy} onClick={() => setConfirm(undefined)}>取消</Button><Button type="primary" disabled={busy} onClick={() => void perform(async () => {
                let trashed = false;
                if (confirm === 'trash') { const result = await nativeAction('trash', await actions!.resolve(file)); if (result.cancelled) return; trashed = true; }
                try { await request.delete(`/api/execution/work-items/${actions!.context.workItemID}/artifacts/${file.id}`); }
                catch (e) { if (trashed) { setConfirm('remove'); throw new Error('文件已移到废纸篓，但记录移除失败，请重试删除产物记录'); } throw e; }
                setConfirm(undefined); actions!.onChanged(); notify(trashed ? '已移到废纸篓' : '已删除产物记录');
            })}>{busy ? '处理中…' : '确认'}</Button></div></Dialog.Footer>
        </Dialog.Content></Dialog>
    </div>;
}
