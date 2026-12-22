import { ExecutionResourceLoading } from './ExecutionResourceLoading';
import { useEffect, useRef, useState } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { InlineLoading } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { localGet, type Workspace } from './api';
import { FileTypeIcon } from './FileTypeIcon';
import { SplitDiff } from './SplitDiff';
import { GitInfoFooter } from './GitInfoFooter';

type GitFile = { path: string; status: 'tracked' | 'untracked'; added: number | null; removed: number | null };
const describe = (error: unknown) => {
    const text = error instanceof Error ? error.message : '';
    const fileErrors: Record<string, string> = { not_utf8_text: '二进制或非 UTF-8 文件，无法展示文本差异', not_regular_file: '不是普通文件，无法展示文本差异', file_too_large: '文件超过 2 MiB 限制，无法展示文本差异', file_unavailable: '文件已移动、删除或无法读取' };
    if (fileErrors[text]) return fileErrors[text];
    return ({ not_found: '当前 Gateway 尚不支持 Git 查看，请更新程序并重启，无需重新绑定', not_git_repository: '当前工作目录不是 Git 仓库', git_head_unavailable: '仓库尚无 HEAD 提交，暂不能与 HEAD 比较', git_read_failed_or_too_large: 'Git 读取超时、失败或输出超过 2 MiB 限制' } as Record<string, string>)[text] || text || '无法读取 Git 改动';
};
export function addedFilePatch(content: string) {
    if (!content) return '';
    const lines = content.split('\n');
    if (lines[lines.length - 1] === '') lines.pop();
    return lines.map((line) => `+${line}`).join('\n');
}

function GitFileRow({ file, workspaceRef, revision }: { file: GitFile; workspaceRef: string; revision: number }) {
    const [open, setOpen] = useState(false);
    const [patch, setPatch] = useState<string>();
    const [error, setError] = useState('');
    const [retry, setRetry] = useState(0);
    const untracked = file.status === 'untracked';
    const loadedRevision = useRef('');
    useEffect(() => {
        if (!open) return;
        const requestRevision = JSON.stringify([workspaceRef, file.path, untracked, retry, revision]);
        if (loadedRevision.current === requestRevision) return;
        let disposed = false;
        setError('');
        const query = new URLSearchParams({ workspace_ref: workspaceRef, path: file.path });
        const request = untracked
            ? localGet<{ content: string }>(`/files/content?${query}`).then((data) => addedFilePatch(data.content))
            : localGet<{ patch: string }>(`/git/diff?${query}`).then((data) => data.patch);
        void request.then((value) => { if (!disposed) { setPatch(value); loadedRevision.current = requestRevision; } }).catch((e) => { if (!disposed) setError(describe(e)); });
        return () => { disposed = true; };
    }, [open, file.path, workspaceRef, untracked, retry, revision]);
    const split = file.path.lastIndexOf('/') + 1;
    return <section className="cli-git-file" aria-label={file.path}>
        <button className="cli-git-file-heading" aria-expanded={open} onClick={() => setOpen(!open)} title={file.path}>
            <FileTypeIcon path={file.path} /><span className="cli-git-path"><span>{file.path.slice(0, split)}</span><strong>{file.path.slice(split)}</strong></span>
            <span className="cli-git-counts">{untracked ? <small>未跟踪</small> : file.added === null ? <small>二进制</small> : <><span className="cli-git-added">+{file.added}</span><span className="cli-git-removed">−{file.removed}</span></>}</span>
            {open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
        </button>
        {open && <div className="cli-git-file-detail">
            {error && <p role="alert">{patch !== undefined && '刷新失败，显示上次差异。'}{error}<button onClick={() => setRetry((value) => value + 1)}>重试</button></p>}
            {patch === undefined ? !error && <InlineLoading /> : patch ? <SplitDiff patch={patch} path={file.path} added={untracked} /> : <p>{untracked ? '空文件' : '当前文件已无文本差异。'}</p>}
        </div>}
    </section>;
}

export function GitChanges({ workspace, visible = true, revision = '' }: { workspace: Workspace; visible?: boolean; revision?: string }) {
    return <GitChangesContent key={workspace.workspace_ref} workspace={workspace} visible={visible} revision={revision} />;
}

function GitChangesContent({ workspace, visible, revision }: { workspace: Workspace; visible: boolean; revision: string }) {
    const [files, setFiles] = useState<GitFile[]>();
    const [truncated, setTruncated] = useState(false);
    const [error, setError] = useState('');
    const [retry, setRetry] = useState(0);
    const [loading, setLoading] = useState(true);
    const [dataRevision, setDataRevision] = useState(0);
    useEffect(() => {
        if (!visible) return;
        let disposed = false; setError(''); setLoading(true);
        void localGet<{ files: GitFile[]; truncated: boolean }>(`/git/changes?${new URLSearchParams({ workspace_ref: workspace.workspace_ref })}`)
            .then((data) => { if (!disposed) { setFiles(data.files); setTruncated(data.truncated); setDataRevision((value) => value + 1); } })
            .catch((e) => { if (!disposed) setError(describe(e)); })
            .finally(() => { if (!disposed) setLoading(false); });
        return () => { disposed = true; };
    }, [workspace.workspace_ref, retry, visible, revision]);
    return <div className="cli-git-panel"><div className="cli-resource-content cli-git-content">
        {error && <p role="alert">{files !== undefined && '刷新失败，显示上次结果。'}{error}<button onClick={() => setRetry((value) => value + 1)}>重试</button></p>}
        {files === undefined ? loading && <ExecutionResourceLoading kind="changes" label="正在加载代码改动" /> : <>
            {loading && <span className="cli-git-refresh"><InlineLoading label="正在刷新代码改动" /></span>}
            {!files.length ? <EmptyState variant="compact" className="cli-resource-empty" label="暂无未提交改动" /> : files.map((file) => <GitFileRow key={file.path} file={file} workspaceRef={workspace.workspace_ref} revision={dataRevision} />)}
        </>}
        {truncated && <p>仅显示前 500 个文件。</p>}
    </div><GitInfoFooter workspaceRef={workspace.workspace_ref} visible={visible} revision={revision} refresh={retry} onRefresh={() => setRetry((value) => value + 1)} /></div>;
}
