import { ExecutionResourceLoading } from './ExecutionResourceLoading';
import { useEffect, useRef, useState } from 'react';
import { Button, Tooltip } from '@gate/gate-ui';
import { FolderOpen } from 'lucide-react';
import { Dialog } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { localGet, type Workspace } from './api';
import type { Snapshot } from './session';
import { terminal } from './session';
import type { ArtifactCandidate } from './artifactCandidates';
import { filterArtifacts, loadRegisteredArtifacts, type ArtifactFilter } from './artifactRegistry';
import { ArtifactTree } from './ArtifactTree';
import { ArtifactDetail } from './ArtifactDetail';
import './artifacts.css';
import { ArtifactUpload, type UploadContext } from './ArtifactUpload';

const directoryError = (error: unknown) => {
    const code = error instanceof Error ? error.message : '';
    return ({ not_found: '当前 Gateway 尚不支持产物目录，请更新程序并重启，无需重新绑定', method_not_allowed: '当前 Gateway 尚不支持产物目录，请更新程序并重启，无需重新绑定', artifact_directory_unavailable: '产物目录不存在或不可访问，请更换目录', directory_create_failed: '无法创建 docs 目录，请检查本机目录权限', workspace_unavailable: '工作目录不可用，请检查 Gateway 连接' } as Record<string, string>)[code] || code || '产物加载失败';
};

export function ConversationArtifacts({ conversationID, workspace, state, context, gatewayID, onDirectory, onOpen }: { conversationID: string; workspace: Workspace; state: Snapshot; context: UploadContext; gatewayID?: string; onDirectory: (directory: Workspace) => void; onOpen: (directory: Workspace, path: string, preview?: boolean) => void }) {
    const [directory, setDirectory] = useState<Workspace>();
    const [uploadToolbar, setUploadToolbar] = useState<HTMLDivElement | null>(null);
    const [files, setFiles] = useState<ArtifactCandidate[]>([]);
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(true);
    const [editing, setEditing] = useState(false);
    const [path, setPath] = useState('');
    const [saving, setSaving] = useState(false);
    const [active, setActive] = useState<ArtifactCandidate>();
    const [activeLocation,setActiveLocation] = useState<{directory:Workspace;path:string}>();
    const openVersion=useRef(0);
    const [filter, setFilter] = useState<ArtifactFilter>('all');
    const synced = useRef(new Map<string,string>());
    const [retry, setRetry] = useState(0);
    const [directoryVersion, setDirectoryVersion] = useState(0);
    const [loadedScope, setLoadedScope] = useState('');
    const scope = JSON.stringify([context.workItemID, conversationID, workspace.workspace_ref, directoryVersion, gatewayID]);
    const previousScope = useRef(scope);
    const hasLoaded = loadedScope === scope;
    const latest = useRef(state); latest.current = state;
    const directoryCallback = useRef(onDirectory); directoryCallback.current = onDirectory;
    // Streaming text and active Run sequence changes must not reload artifacts.
    // Terminal history/final messages may arrive separately; both trigger a quiet refresh.
    const revision = JSON.stringify((state.runs ?? []).filter((r) => terminal(r.status)).map((r) => [r.id, r.status, r.persisted_through_seq, r.final_text, state.messages.find((m) => m.role === 'assistant' && m.run_id === r.id)?.content]));
    useEffect(() => {
        let disposed = false; setLoading(true); setError('');
        if (previousScope.current !== scope) {
            previousScope.current = scope;
            setActive(undefined); setFiles([]); setDirectory(undefined);
            setActiveLocation(undefined);openVersion.current++;
            synced.current.clear();
        }
        const snapshot = latest.current;
        void (async () => {
            const bound = await localGet<Workspace>('/artifacts/directory', { conversation_id: conversationID, workspace_ref: workspace.workspace_ref });
            if (disposed) return; setDirectory(bound); directoryCallback.current(bound);
            const result = await loadRegisteredArtifacts({ workItemID: context.workItemID, conversationID, directory: bound, snapshot, gatewayID, synced: synced.current, disposed: () => disposed });
            if (!disposed) { setFiles(result.files); setError(result.warning); setLoadedScope(scope); }
        })().catch((e) => { if (!disposed) setError(directoryError(e)); }).finally(() => { if (!disposed) setLoading(false); });
        return () => { disposed = true; };
    }, [conversationID, context.workItemID, workspace.workspace_ref, gatewayID, scope, revision, retry]);
    const failure = error ? <div role="alert">{error}。请检查目录权限或更新 Gateway 后重试。<button disabled={loading} onClick={() => setRetry((value) => value + 1)}>重试</button></div> : null;
    const visible = filterArtifacts(files,filter,conversationID);
    const selected = active && (files.find((file) => file.id === active.id) || active);
    const resolveLocation = async (file: ArtifactCandidate) => {
        if (!directory || file.unavailable) throw new Error('文件来自其他设备或目录不可用');
        return file.directoryGroup===directory.path || !file.absolutePath ? {directory,path:file.path} : localGet<{directory:Workspace;path:string}>('/workspaces/resolve-bound-file',{path:file.absolutePath});
    };
    const openRegisteredFile=async(id:string)=>{
        const file=files.find((item)=>(item.id||item.path)===id);if(!file||!directory||file.unavailable)return;
        const version=++openVersion.current;
        try{
            const location=await resolveLocation(file);
            if(version!==openVersion.current)return;
            setActive(file);setActiveLocation(location);
        }catch{if(version===openVersion.current)setError('文件所在目录尚未授权、不可用或 Gateway 版本过旧，请显式选择该目录后重试');}
    };
    const groups=new Map<string,ArtifactCandidate[]>();
    for(const file of visible){const root=file.directoryGroup||directory?.path||'docs';groups.set(root,[...(groups.get(root)||[]),file]);}
    if (hasLoaded && selected && activeLocation) return <div className="cli-resource-content">{failure}<ArtifactDetail key={`${activeLocation.directory.workspace_ref}:${selected.id}`} directory={activeLocation.directory} path={activeLocation.path} association={selected} context={context} onPublished={() => setRetry((value) => value + 1)} onBack={() => {setActive(undefined);openVersion.current++;}} onPreview={() => onOpen(activeLocation.directory, activeLocation.path, true)} /></div>;
    return <div className="cli-resource-content"><header className="cli-artifact-header"><strong>工作文档</strong><div className="cli-artifact-header-actions"><Tooltip label="更换产物目录" position="bottom"><button type="button" className="cli-artifact-icon" aria-label="更换产物目录" disabled={saving} onClick={() => { setPath(directory?.path ?? `${workspace.path}/docs`); setEditing(true); }}><FolderOpen size={14} aria-hidden /></button></Tooltip><div className="cli-artifact-upload-slot" ref={setUploadToolbar} /></div></header><div className="cli-artifact-filters workspace-content-tabs" role="tablist" aria-label="产物范围">{([['all','全部'],['conversation','本会话'],['unpublished','未发布'],['published','已发布']] as const).map(([value,label]) => <button key={value} role="tab" aria-selected={filter === value} onClick={() => setFilter(value)}>{label}</button>)}</div><p className="cli-artifact-path" title="采集目录：仅限制新产物采集，不限制已登记产物展示">{directory?.path ?? `${workspace.path}/docs`}</p><p className="cli-artifact-browse" title="当前工作项下自己的已登记产物，跨目录展示。已发布表示曾成功发布，不代表当前内容已同步。">按目录浏览 · {hasLoaded ? visible.length : 0} 份文档</p>
        {failure}
        {!hasLoaded ? (loading ? <ExecutionResourceLoading label="正在加载会话产物" /> : null) : !visible.length ? <><EmptyState variant="compact" className="cli-resource-empty" label={filter === 'conversation' ? '暂无本会话产物' : '当前筛选下暂无产物'} /></> : [...groups].map(([root,items])=><ArtifactTree key={root} root={groups.size===1 && root===directory?.path ? directory.display_name : root} files={items} actions={{context, resolve: resolveLocation, onChanged: () => {setActive(undefined); setRetry((value) => value + 1);}}} onOpen={(id)=>void openRegisteredFile(id)} />)}
        <ArtifactUpload mode="computer" toolbarTarget={uploadToolbar} context={context} onUploaded={() => {}} prepare={async () => []} />
        <Dialog open={editing} onOpenChange={(open) => { if (!saving) setEditing(open); }}><Dialog.Content zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} title="选择产物目录" type="md"><p>输入本机已有目录的绝对路径，可位于工作目录之外。确认后授权 Gateway 读取所选目录；不会移动文件或改变执行目录。</p><input className="cli-path-input" aria-label="产物目录绝对路径" value={path} onChange={(e) => setPath(e.target.value)} /><Dialog.Footer><div className="cli-action-group cli-dialog-actions"><Button type="secondary" disabled={saving} onClick={() => setEditing(false)}>取消</Button><Button type="primary" disabled={saving || !path.startsWith('/')} onClick={async () => { if (saving) return; setSaving(true); setError(''); try { const bound = await localGet<Workspace>('/artifacts/directory', { conversation_id: conversationID, workspace_ref: workspace.workspace_ref, path }); setDirectory(bound); directoryCallback.current(bound); setActive(undefined); setEditing(false); setDirectoryVersion((value) => value + 1); } catch (e) { setError(e instanceof Error ? e.message : '目录不可用'); } finally { setSaving(false); } }}>使用此目录</Button></div></Dialog.Footer>{error && <p role="alert">{error}</p>}</Dialog.Content></Dialog>
    </div>;
}
