import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { request } from '@/lib/api';
import { useResource } from '@/lib/useResource';
import { formatDate } from '@/lib/utils';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { IconButton } from '@/components/ui/icon-button';
import { IconRefresh, IconUpload } from '@/components/ui/icons';
import { Select } from '@/components/ui/select';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog } from '@/components/ui/dialog';
import { DataTable } from '@/components/ui/data-table';
import { Badge } from '@/components/ui/badge';
import { PersonLabel } from '@/components/ui/user-avatar';
import { tableColumns } from '@/lib/table-layout';
import { EmptyState, ErrorState, PageSkeleton } from '@/components/states';

interface StoredFile { key: string; size: number; modified?: string; version?: string; operator?: { name: string; avatarUrl?: string } }
interface FilePage { items: StoredFile[]; nextToken?: string; bucket: string; prefix: string }
const MAX_SIZE = 512 * 1024 * 1024;
const sizeLabel = (bytes: number) => bytes < 1024 ? `${bytes} B` : bytes < 1024 * 1024 ? `${(bytes / 1024).toFixed(1)} KiB` : `${(bytes / 1024 / 1024).toFixed(1)} MiB`;

export default function StoragePage() {
    const [params, setParams] = useSearchParams();
    const environment = params.get('environment') === 'prod' ? 'prod' : 'test';
    return <StorageFiles key={environment} environment={environment} onEnvironmentChange={(value) => setParams({ environment: value })} />;
}
function StorageFiles({ environment, onEnvironmentChange }: { environment: string; onEnvironmentChange: (value: string) => void }) {
    const [tokens, setTokens] = useState(['']);
    const token = tokens[tokens.length - 1];
    const query = new URLSearchParams({ environment, token }).toString();
    const { data, loading, error, refresh } = useResource(() => request<FilePage>(`/storage/files?${query}`), query);
    const [file, setFile] = useState<File | null>(null);
    const [uploadOpen, setUploadOpen] = useState(false);
    const [version, setVersion] = useState('');
    const versionRef = useRef<HTMLInputElement>(null);
    const uploadButtonRef = useRef<HTMLButtonElement>(null);
    const [path, setPath] = useState('');
    const [overwrite, setOverwrite] = useState(false);
    const [busy, setBusy] = useState(false);
    const [feedback, setFeedback] = useState('');
    const [operationError, setOperationError] = useState('');
    const [invalidField, setInvalidField] = useState<'file' | 'path' | 'version' | null>(null);
    const [confirm, setConfirm] = useState<{ kind: 'upload' | 'delete'; path: string } | null>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    const fileButtonRef = useRef<HTMLButtonElement>(null);
    const pathRef = useRef<HTMLInputElement>(null);
    const cancelRef = useRef<HTMLButtonElement>(null);
    useEffect(() => {
        if (!busy) return;
        const guard = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ''; };
        window.addEventListener('beforeunload', guard);
        return () => window.removeEventListener('beforeunload', guard);
    }, [busy]);
    const fullPath = `${environment}/codriver-gateway/${path}`;
    const perform = async () => {
        if (!confirm || busy) return;
        setBusy(true); setOperationError(''); setFeedback('');
        const target = new URLSearchParams({ environment, path: confirm.path, overwrite: String(overwrite) });
        if (confirm.kind === 'upload') target.set('version', version.trim());
        try {
            await request(`/storage/files?${target}`, {
                method: confirm.kind === 'upload' ? 'PUT' : 'DELETE',
                body: confirm.kind === 'upload' ? file : undefined,
                headers: { 'Content-Type': 'application/octet-stream' },
                signal: AbortSignal.timeout(600000),
            });
            setFeedback(confirm.kind === 'upload' ? `上传成功：${fullPath}` : `已删除：${confirm.path}`);
            if (confirm.kind === 'upload') {
                setUploadOpen(false);
                if (inputRef.current) inputRef.current.value = '';
            }
            setConfirm(null);
            await refresh();
        } catch (cause) { setOperationError((cause as Error).message); }
        finally { setBusy(false); }
    };
    return <>
        <PageHeader title="代理工具" action={<Button ref={uploadButtonRef} onClick={() => {
            setFile(null); setPath(''); setVersion(''); setOverwrite(false); setInvalidField(null); setOperationError(''); setUploadOpen(true);
        }}><IconUpload aria-hidden="true" />上传</Button>} />
        <div className="page-toolbar">
            <IconButton label="刷新文件列表" disabled={loading || busy} onClick={refresh}><IconRefresh aria-hidden="true" /></IconButton>
            <label htmlFor="storage-environment">环境</label>
            <Select className="w-full sm:w-40" id="storage-environment" value={environment} onValueChange={onEnvironmentChange} disabled={busy || uploadOpen || !!confirm} options={[{ value: 'test', label: '测试环境' }, { value: 'prod', label: '生产环境' }]} />
        </div>
        {feedback && <p role="status" className="mb-4 break-all text-body">{feedback}</p>}
        {error && <ErrorState message={error.message} onRetry={refresh} />}
        {loading && !data ? <PageSkeleton variant="table" tableKind="storage" /> : data && <>
            {data.items.length ? <DataTable label="代理工具文件列表" columns={['文件路径', '版本号', '大小', '操作人', '更新时间（UTC+08）', '操作']} widths={tableColumns.storage} className="compact-list min-w-[1040px]">
                    {data.items.map((item) => {
                        const relative = item.key.slice(data.prefix.length);
                        const download = `/api/console/storage/download?${new URLSearchParams({ environment, path: relative })}`;
                        return <tr key={item.key}>
                            <td title={relative}>{relative}</td><td>{item.version ? <Badge><span className="truncate" title={item.version}>{item.version}</span></Badge> : '未记录'}</td><td className="whitespace-nowrap">{sizeLabel(item.size)}</td><td>{item.operator ? <PersonLabel {...item.operator} /> : '未记录'}</td><td className="whitespace-nowrap">{formatDate(item.modified ?? '')}</td>
                            <td><div className="flex justify-end gap-2">
                                <Button size="sm" variant="secondary" asChild><a href={download} download>下载</a></Button>
                                <Button size="sm" variant="dangerSubtle" disabled={busy} onClick={() => { setOperationError(''); setConfirm({ kind: 'delete', path: relative }); }}>删除</Button>
                            </div></td>
                        </tr>;
                    })}
            </DataTable> : <EmptyState />}
            <div className="mt-4 flex items-center justify-end gap-3 text-ui">
                <Button size="sm" variant="secondary" disabled={tokens.length === 1 || loading || busy} onClick={() => setTokens((current) => current.slice(0, -1))}>上一页</Button>
                <span>第 {tokens.length} 页</span>
                <Button size="sm" variant="secondary" disabled={!data.nextToken || loading || busy} onClick={() => setTokens((current) => [...current, data.nextToken!])}>下一页</Button>
            </div>
        </>}
        <Dialog open={uploadOpen || !!confirm} onOpenChange={(open) => { if (!open && !busy) { setUploadOpen(false); setConfirm(null); } }}
            title={confirm?.kind === 'delete' ? '删除文件' : confirm ? '确认上传' : '上传文件'} busy={busy} dismissOnOutside={false}
            initialFocusRef={uploadOpen ? fileButtonRef : cancelRef} returnFocusRef={uploadOpen ? uploadButtonRef : undefined}
            description={confirm?.kind === 'delete' ? '删除后可能影响网关安装。' : `上传到${environment === 'prod' ? '生产' : '测试'}环境${overwrite ? '，将覆盖同名文件。' : '，同名文件将被保留。'}`}>
            {!confirm ? (
                <form aria-label="上传文件" onSubmit={(event) => {
                    event.preventDefault(); setOperationError(''); setFeedback(''); setInvalidField(null);
                    if (!file) { setInvalidField('file'); setOperationError('请选择要上传的文件'); fileButtonRef.current?.focus(); return; }
                    if (!file.size || file.size > MAX_SIZE) { setInvalidField('file'); setOperationError('请选择非空且不超过 512 MiB 的文件'); fileButtonRef.current?.focus(); return; }
                    if (!path || path.startsWith('/') || path.includes('\\') || path.split('/').some((part) => !part || part === '.' || part === '..') || /[\x00-\x1f\x7f]/.test(path)) {
                        setInvalidField('path'); pathRef.current?.focus(); setOperationError('请输入有效的相对文件路径，例如 install/codriver-gateway-darwin-arm64.zip'); return;
                    }
                    if (!version.trim() || Array.from(version.trim()).length > 64 || /[\x00-\x1f\x7f]/.test(version)) {
                        setInvalidField('version'); setOperationError('请填写 1 至 64 个字符的版本号'); versionRef.current?.focus(); return;
                    }
                    setConfirm({ kind: 'upload', path });
                }}>
                    <div className="space-y-4">
                        <div className="flex min-w-0 flex-1 items-center gap-3">
                            <input
                                ref={inputRef}
                                type="file"
                                hidden
                                aria-label="本地文件"
                                disabled={busy}
                                onChange={(event) => {
                                    const selected = event.target.files?.[0] ?? null;
                                    setFile(selected);
                                    setPath(selected ? `install/${selected.name}` : '');
                                    setOperationError('');
                                    setInvalidField(null);
                                }}
                            />
                            <Button
                                ref={fileButtonRef}
                                type="button"
                                variant="secondary"
                                size="form"
                                disabled={busy}
                                aria-invalid={invalidField === 'file'}
                                aria-describedby={`storage-selected-file storage-upload-hint${invalidField === 'file' ? ' storage-error' : ''}`}
                                onClick={() => inputRef.current?.click()}
                            >
                                {file ? '更换文件' : '选择文件'}
                            </Button>
                            <span id="storage-selected-file" className="min-w-0 break-all text-ui" aria-live="polite">
                                {file ? <>{file.name}<span className="muted-text ml-2 whitespace-nowrap text-caption">{sizeLabel(file.size)}</span></> : <span className="muted-text">未选择文件</span>}
                            </span>
                        </div>
                        <label className="block space-y-1 text-ui font-medium">
                            <span className="shrink-0">目标路径</span>
                            <input
                                ref={pathRef}
                                aria-invalid={invalidField === 'path'}
                                className="field w-full font-normal"
                                value={path}
                                disabled={busy}
                                onChange={(event) => { setPath(event.target.value); setInvalidField(null); setOperationError(''); }}
                                placeholder="install/文件名.zip"
                                aria-describedby={invalidField === 'path' ? 'storage-error' : undefined}
                            />
                        </label>
                        <label className="block space-y-1 text-ui font-medium">
                            <span>版本号</span>
                            <input ref={versionRef} className="field w-full" aria-required="true" aria-invalid={invalidField === 'version'} aria-describedby={invalidField === 'version' ? 'storage-error' : undefined}
                                value={version} placeholder="例如 1.2.0" onChange={event => { setVersion(event.target.value); setInvalidField(null); setOperationError(''); }} />
                        </label>
                        <label className="flex shrink-0 cursor-pointer items-center gap-2 text-ui">
                            <Checkbox checked={overwrite} onChange={(event) => setOverwrite(event.target.checked)} disabled={busy} />
                            覆盖同名文件
                        </label>
                        {operationError && <p id="storage-error" role="alert" className="text-ui text-destructive">{operationError}</p>}
                        <div className="flex flex-wrap items-center justify-end gap-2">
                            <span id="storage-upload-hint" className="muted-text text-caption">最大 512 MiB · 不自动解压</span>
                            <Button variant="secondary" type="button" onClick={() => setUploadOpen(false)}>取消</Button>
                            <Button type="submit">下一步</Button>
                        </div>
                    </div>
                </form>
            ) : <>
                {confirm.kind === 'upload' && <p className="mb-2 text-ui">版本号　{version.trim()}</p>}
                <p className="mb-4 break-all text-body">{data?.bucket ? `s3://${data.bucket}/` : ''}{environment}/codriver-gateway/{confirm?.path}</p>
                {operationError && <p role="alert" className="mb-4 text-body text-destructive">{operationError}</p>}
                <div className="flex justify-end gap-2">
                    <Button ref={cancelRef} variant="secondary" disabled={busy} onClick={() => { setOperationError(''); setConfirm(null); }}>{confirm.kind === 'upload' ? '返回修改' : '取消'}</Button>
                    <Button variant={confirm?.kind === 'delete' || overwrite ? 'destructive' : 'default'} disabled={busy} aria-busy={busy} onClick={perform}>{busy ? '处理中…' : confirm?.kind === 'delete' ? '确认删除' : '确认上传'}</Button>
                </div>
            </>}
        </Dialog>
    </>;
}
