import { useEffect, useState } from 'react';
import { ExternalLink, GitBranch, RefreshCw } from 'lucide-react';
import { showNotification } from '@gate/gate-ui';
import { InlineLoading } from '@/ui';
import { copyText } from '@/utils/clipboard';
import { localGet } from './api';
import './gitInfo.css';

export interface GitInfo {
    repository_name: string;
    web_url: string;
    branch: string;
    detached: boolean;
    commit: { hash: string; short_hash: string; subject: string } | null;
}

export function GitInfoFooter({ workspaceRef, visible, revision, refresh, onRefresh }: { workspaceRef: string; visible: boolean; revision: string; refresh: number; onRefresh: () => void }) {
    const [info, setInfo] = useState<GitInfo>();
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    useEffect(() => {
        if (!visible) return;
        let disposed = false;
        setLoading(true); setError('');
        void localGet<GitInfo>(`/git/info?${new URLSearchParams({ workspace_ref: workspaceRef })}`).then((data) => {
            if (!disposed) setInfo(data);
        }).catch((cause: unknown) => {
            if (disposed) return;
            setInfo(undefined);
            const code = cause instanceof Error ? cause.message : '';
            if (code !== 'not_git_repository') setError(code === 'not_found' ? '当前 Gateway 尚不支持 Git 信息，请更新并重启' : 'Git 信息读取失败');
        }).finally(() => { if (!disposed) setLoading(false); });
        return () => { disposed = true; };
    }, [workspaceRef, visible, revision, refresh]);
    const copy = async (text: string) => {
        const success = await copyText(text);
        showNotification({ type: success ? 'success' : 'error', message: success ? '已复制' : '复制失败' });
    };
    if (error) return <footer className="cli-git-info" aria-label="Git 信息"><div className="cli-git-info-row" role="status"><span className="cli-git-info-text" title={error}>{error}</span><button type="button" onClick={onRefresh}>重试 Git 信息</button></div></footer>;
    if (!info?.repository_name) return null;
    const branch = info.detached ? `游离 HEAD · ${info.commit?.short_hash ?? ''}` : info.branch;
    // Defense at the rendering boundary: never navigate to a clone protocol.
    const webURL = /^https?:\/\//i.test(info.web_url) ? info.web_url : undefined;
    return <footer className="cli-git-info" aria-label="Git 信息" aria-busy={loading}>
        <div className="cli-git-info-row">
            <button type="button" className="cli-git-branch" aria-label={info.detached ? '复制提交哈希' : '复制分支名'} title={branch} onClick={() => void copy(info.detached ? info.commit?.hash ?? '' : info.branch)}><GitBranch size={14} aria-hidden /><span>{branch}</span></button>
            {webURL ? <a className="cli-git-repository" href={webURL} target="_blank" rel="noopener noreferrer" title={info.repository_name} aria-label={`打开仓库 ${info.repository_name}`}><span>{info.repository_name}</span><ExternalLink size={12} aria-hidden /></a> : <span className="cli-git-repository" title={info.repository_name}>{info.repository_name}</span>}
        </div>
        <div className="cli-git-info-row cli-git-commit">
            {info.commit ? <><span>提交</span><button type="button" className="cli-git-hash" aria-label="复制最近提交哈希" title={info.commit.hash} onClick={() => void copy(info.commit!.hash)}>{info.commit.short_hash}</button><span className="cli-git-info-text" title={info.commit.subject}>· {info.commit.subject}</span></> : <span className="cli-git-info-text">暂无提交</span>}
            <button type="button" className="cli-git-refresh" aria-label="刷新 Git 信息与代码改动" title="刷新 Git 信息与代码改动" disabled={loading} onClick={onRefresh}>{loading ? <InlineLoading size={14} label="刷新 Git 信息中" /> : <RefreshCw size={14} aria-hidden />}</button>
        </div>
    </footer>;
}
