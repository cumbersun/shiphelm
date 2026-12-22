import { useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Upload } from 'lucide-react';
import { Button, showNotification, Tooltip } from '@gate/gate-ui';
import { Dialog } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { useUploadRequirementArtifactMutation } from '@/api/requirementApi';
import { ARTIFACT_UPLOAD_ACCEPT, getArtifactUploadFormat, isAllowedArtifactUploadFile, MAX_ARTIFACT_UPLOAD_SIZE_BYTES } from '../requirement-lifecycle/artifactUpload';
import { sensitiveArtifact } from './artifactCandidates';

export type UploadContext = { requirementID: string; workItemID: string; nodeID?: string; taskTitle: string; canUpload?: boolean; disabledReason?: string };
export type UploadSnapshot = { file: File; path: string; sourcePath?: string; localArtifactID?: string; publishedArtifactID?: string; awaitingAssociation?: boolean; onPublished?: (artifactID: string) => Promise<void> };
export function ArtifactUpload({ context, prepare, onUploaded, allowAnyFile = false, mode = 'legacy', destination = 'task', toolbarTarget, renderTrigger }: { destination?: 'task' | 'requirement'; allowAnyFile?: boolean; context: UploadContext; prepare: () => Promise<UploadSnapshot[]>; onUploaded: (paths: string[]) => void; mode?: 'legacy' | 'publish' | 'computer'; toolbarTarget?: HTMLElement | null; renderTrigger?: (start: () => void, busy: boolean, enabled: boolean) => ReactNode }) {
    const documentLabel = destination === 'requirement' ? '需求文档' : '任务文档';
    const mutation = useUploadRequirementArtifactMutation(context.requirementID);
    const [pending, setPending] = useState<UploadSnapshot[]>([]);
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const [uploadedCount, setUploadedCount] = useState(0);
    const lock = useRef(false);
    const input = useRef<HTMLInputElement>(null);
    const enabled = context.canUpload && !!context.nodeID;
    const stage = async (source: () => Promise<UploadSnapshot[]>) => {
        if (lock.current || !enabled) return; lock.current = true; setBusy(true); setError(''); setUploadedCount(0);
        try {
            const files = await source();
            if (!files.length) throw new Error('请先勾选需要上传的产物');
            for (const item of files) {
                if (sensitiveArtifact(item.sourcePath || item.path)) throw new Error(`不允许上传敏感文件：${item.path}`);
                if (!allowAnyFile && !isAllowedArtifactUploadFile(item.file)) throw new Error('任务文档仅支持 Markdown、HTML 和 XMind');
                if (item.file.size > MAX_ARTIFACT_UPLOAD_SIZE_BYTES) throw new Error('上传文件不能超过 100 MiB');
            }
            setPending(files);
        } catch (e) {
            const message = e instanceof Error ? e.message : '读取上传文件失败';
            setError(message);
            if (renderTrigger) showNotification({ type: 'error', message });
        }
        finally { lock.current = false; setBusy(false); }
    };
    const actions = renderTrigger ? renderTrigger(() => void stage(prepare), busy, !!enabled) : toolbarTarget !== undefined ? <Tooltip label={!enabled ? context.disabledReason || '当前任务暂不允许上传文档' : '从电脑上传到任务'} position="bottom"><span className="cli-artifact-icon-wrap"><button type="button" className="cli-artifact-icon" aria-label="从电脑上传到任务" disabled={!enabled || busy} onClick={() => input.current?.click()}><Upload size={14} aria-hidden /></button></span></Tooltip> : <div className="cli-action-group">{mode !== 'computer' && <button disabled={!enabled || busy} title={context.disabledReason} onClick={() => void stage(prepare)}>{mode === 'publish' ? '发布到任务文档' : '上传所选产物到任务'}</button>}{mode !== 'publish' && <button disabled={!enabled || busy} title={context.disabledReason} onClick={() => input.current?.click()}>从电脑上传到任务</button>}</div>;
    return <div className={`cli-upload-actions cli-upload-${mode}${toolbarTarget !== undefined ? ' cli-upload-toolbar' : ''}${renderTrigger ? ' cli-upload-menu' : ''}`}>{toolbarTarget !== undefined ? toolbarTarget && createPortal(actions, toolbarTarget) : actions}<input ref={input} hidden type="file" multiple accept={allowAnyFile ? undefined : ARTIFACT_UPLOAD_ACCEPT} onChange={(e) => { const files = Array.from(e.target.files ?? []); e.target.value = ''; if (files.length) void stage(async () => files.map((file) => ({ file, path: file.name }))); }} />
        {!enabled && !renderTrigger && <p>{context.disabledReason || '当前任务暂不允许上传文档'}</p>}{uploadedCount > 0 && !renderTrigger && <p role="status">已上传 {uploadedCount} 个文档，可在当前任务详情中查看。</p>}{error && !renderTrigger && <p role="alert">{error}</p>}
        <Dialog open={pending.length > 0} onOpenChange={(open) => { if (!open && !busy) setPending([]); }}><Dialog.Content zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} title={destination === 'requirement' ? '确认上传到需求文档' : '确认上传到任务'} type="md"><p>{destination === 'requirement' ? '保存位置：需求详情 → 文档' : `目标任务：${context.taskTitle}`}</p><p>将上传以下 {pending.length} 个文件的当前内容副本。{pending.some(item => item.publishedArtifactID) ? '已上传文件将更新原需求文档，其他文件新增文档；不会自动同步后续修改。' : `创建新${documentLabel}，不覆盖同名文档；不会自动同步后续修改。`}请确认文件中没有敏感信息。</p><ul>{pending.map((item, i) => <li key={i}>{item.sourcePath || item.path} · {item.file.size.toLocaleString()} 字节</li>)}</ul>{error && <p role="alert">{error}</p>}<Dialog.Footer><div className="cli-action-group cli-dialog-actions"><Button type="secondary" disabled={busy} onClick={() => setPending([])}>取消</Button><Button type="primary" disabled={busy || !enabled} onClick={async () => {
            if (lock.current || !context.nodeID || !enabled) return; lock.current = true; setBusy(true); setError('');
            const completed: string[] = []; let done = 0;
            try {
                for (const item of pending) {
                    const result = item.awaitingAssociation ? { artifact_id: item.publishedArtifactID } : await mutation.mutateAsync({ file: item.file, localArtifactId: item.localArtifactID, artifactId: item.publishedArtifactID, nodeId: context.nodeID, workItemId: context.workItemID, artifactType: 'FINAL', title: item.file.name, format: allowAnyFile ? 'binary' : getArtifactUploadFormat(item.file.name) });
                    if (item.onPublished) {
                        if (!result.artifact_id) throw new Error('上传成功但未返回文档标识，请刷新核对需求文档');
                        item.publishedArtifactID = result.artifact_id;
                        item.awaitingAssociation = true;
                        await item.onPublished(result.artifact_id);
                        item.awaitingAssociation = false;
                    }
                    completed.push(item.path); done++;
                }
            } catch (e) { setError(pending.some(item => item.awaitingAssociation) ? `文件已上传到${documentLabel}，但节点关联失败：${e instanceof Error ? e.message : '关联失败'}。再次确认只重试关联，不会重复上传。` : `已上传 ${done} 个，剩余文件未完成：${e instanceof Error ? e.message : '上传失败'}。重试可能产生新文档，请先核对${documentLabel}。`); }
            finally { onUploaded(completed); setUploadedCount((count) => count + done); setPending((items) => items.slice(done)); lock.current = false; setBusy(false); }
        }}>{busy ? '正在上传…' : '确认上传'}</Button></div></Dialog.Footer></Dialog.Content></Dialog>
    </div>;
}
