import { useEffect, useState } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { InlineLoading } from '@/ui';
import { localGet, localDocument, type Workspace } from './api';
import { SourceCode } from './SourceFilePanel';
import { ArtifactUpload, type UploadContext } from './ArtifactUpload';
import { sensitiveArtifact, type ArtifactCandidate } from './artifactCandidates';
import { isAllowedArtifactUploadFileName } from '../requirement-lifecycle/artifactUpload';
import { isHtmlFileLink } from './htmlPreview';
import { FileTypeIcon } from './FileTypeIcon';

export function ArtifactDetail({ directory, path, context, association, onPublished, onBack, onPreview }: { directory: Workspace; path: string; context: UploadContext; association?: ArtifactCandidate; onPublished?: () => void; onBack: () => void; onPreview: () => void }) {
    const [content, setContent] = useState<string>();
    const [error, setError] = useState('');
    const [retry, setRetry] = useState(0);
    const binary = /\.xmind$/i.test(path);
    const allowed = !sensitiveArtifact(`${directory.path}/${path}`) && isAllowedArtifactUploadFileName(path);
    useEffect(() => {
        let disposed = false; setContent(undefined); setError('');
        if (!binary) void localGet<{ content: string }>(`/files/content?${new URLSearchParams({ workspace_ref: directory.workspace_ref, path })}`)
            .then((data) => { if (!disposed) setContent(data.content); })
            .catch(() => { if (!disposed) setError('文件不存在、无法读取或不是可展示的 UTF-8 文本。'); });
        return () => { disposed = true; };
    }, [directory.workspace_ref, path, binary, retry]);
    return <section className="cli-artifact-detail" aria-label="产物详情">
        <header><button onClick={onBack}>← 返回目录</button>{isHtmlFileLink(path) && <button onClick={onPreview}>新标签页预览 HTML</button>}</header>
        <h3><FileTypeIcon path={path} />{path.split('/').pop()}</h3>
        <p className="cli-artifact-path" title={`${directory.path}/${path}`}>{directory.display_name}/{path}</p>
        {association?.status && <p className="cli-artifact-browse">{association.status === 'published' ? '已发布过；本地文件后续修改不会自动同步到任务文档。' : '尚未发布到任务文档'}{association.publishedAt && ` 最近发布：${new Date(association.publishedAt).toLocaleString()}`}</p>}
        <ArtifactUpload mode="publish" context={{ ...context, canUpload: context.canUpload && allowed, disabledReason: !allowed ? '此文件不支持发布到任务文档' : context.disabledReason }} onUploaded={(paths) => { if (paths.length) onPublished?.(); }} prepare={async () => {
            // Read a fresh snapshot on every explicit publish, not the cached viewer text.
            const blob = await localDocument(directory.workspace_ref, path);
            return [{ path, sourcePath: `${directory.path}/${path}`, localArtifactID: association?.id, file: new File([blob], path.split('/').pop() || path, { type: blob.type }) }];
        }} />
        <div className="cli-artifact-document">{binary ? <p>XMind 暂不支持页内查看，可发布后在任务文档中打开。</p> : error ? <p role="alert">{error}<button onClick={() => setRetry(retry + 1)}>重试</button></p> : content === undefined ? <InlineLoading /> : /\.(md|markdown)$/i.test(path) ? <ReactMarkdown remarkPlugins={[remarkGfm]} components={{ img: () => <span>［图片］</span>, a: ({ href, children }) => /^https?:\/\//i.test(href || '') ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a> : <span>{children}</span> }}>{content}</ReactMarkdown> : <SourceCode path={path} content={content} />}</div>
    </section>;
}
