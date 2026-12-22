import { recordColumns, RecordCells } from '@/components/ui/record-columns';
import { BannerStatus } from './Presentation';
import { IconBell, IconStack2 } from '@/components/ui/icons';
import { OptionLabel } from '@/components/ui/option-label';
import { announcementStatuses, audienceOptions, announcementTypes as typeOptions } from './api';
/** @description Single-line announcement columns, explicit filters and prototype-aligned row actions. @owner Codrive */
import { useEffect, useState } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { IconButton } from '@/components/ui/icon-button';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Pagination } from '@/components/ui/pagination';
import { DataTable } from '@/components/ui/data-table';
import { Dialog } from '@/components/ui/dialog';
import { DropdownMenu, DropdownMenuTrigger, DropdownMenuContent, DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { IconHistory, IconPlus, IconSearch, IconRefresh, IconCopy, IconTrash, IconDots } from '@/components/ui/icons';
import { PageSkeleton, ErrorState, EmptyState } from '@/components/states';
import { useResource } from '@/lib/useResource';
import { formatDate } from '@/lib/utils';
import { tableColumns } from '@/lib/table-layout';
import { AnnouncementAudits } from './Audit';
import { announcementsApi, announcementTypes, useAnnouncementMutation, type Announcement } from './api';
export default function AnnouncementList() {
    const navigate = useNavigate(); const mutation = useAnnouncementMutation();
    const [params, setParams] = useSearchParams(); const [draft, setDraft] = useState(() => Object.fromEntries(params));
    const [logs, setLogs] = useState(false); const [remove, setRemove] = useState<Announcement>(); const [error,setError] = useState(''); const [notice,setNotice] = useState('');
    const query = params.toString(); const page = Math.max(1, Number(params.get('page')) || 1);
    useEffect(() => setDraft(Object.fromEntries(new URLSearchParams(query))), [query]);
    const resource = useResource(() => announcementsApi.list(query), query);
    const pending = ['q','status','type'].some((key) => (draft[key] || '').trim() !== (params.get(key) || ''));
    const state = {listSearch:query};
    const path = (a: Announcement) => `/announcements/${a.id}${a.status === 'draft' ? '/edit' : ''}`;
    const updatePage = (p: number) => { const next = new URLSearchParams(params); next.set('page', String(p)); setParams(next); };
    const copy = async (a: Announcement) => {setError('');try {const result = await mutation.run('copy',a.id);navigate(`/announcements/${result.id}/edit`,{state});} catch(e) {setError((e as Error).message);}};
    const deleteDraft = async () => {if(!remove)return;setError('');try {await mutation.run('delete',remove.id,{expectedVersion:remove.version});setRemove(undefined);setNotice('草稿已删除');await resource.refresh();} catch(e){setError((e as Error).message);}};
    return <>
        <PageHeader wrapActions title="通知公告" action={<><Button variant="secondary" onClick={()=>setLogs(true)}><IconHistory aria-hidden="true" />操作记录</Button><Button asChild><Link to="/announcements/new" state={state}><IconPlus aria-hidden="true" />新建公告</Link></Button></>} />
        <form className="page-toolbar" onKeyDown={(e)=>{if(e.key==='Enter'&&(e.nativeEvent.isComposing||e.keyCode===229))e.preventDefault();}} onSubmit={(e) => { e.preventDefault(); setParams(Object.fromEntries(Object.entries(draft).map(([k,v])=>[k,v.trim()]).filter(([k, v]) => k !== 'page' && v))); }}>
            <div className="search-control flex w-full max-w-xs items-center rounded-md pl-2.5"><IconSearch aria-hidden="true" /><Input aria-label="搜索公告标题" placeholder="搜索公告标题" value={draft.q ?? ''} onChange={(e) => setDraft({ ...draft, q: e.target.value })} /></div>
            <Select className="w-auto shrink-0" aria-label="公告状态" value={draft.status ?? ''} onValueChange={(status) => setDraft({ ...draft, status })} options={[{ value: '', label: '全部状态', icon: IconStack2 }, ...announcementStatuses]} />
            <Select className="w-auto shrink-0" aria-label="公告类型" value={draft.type ?? ''} onValueChange={(type) => setDraft({ ...draft, type })} options={[{ value: '', label: '全部类型', icon: IconStack2 }, ...announcementTypes]} />
            <Button type="submit" variant={pending?'default':'secondary'} disabled={resource.loading || !pending}>{resource.loading && resource.data ? '筛选中…' : '筛选'}</Button><Button variant="subtle" disabled={!query && !Object.values(draft).some(Boolean)} onClick={() => { setDraft({}); setParams({}); }}>清除</Button><IconButton label="刷新公告" variant="subtle" disabled={resource.loading} onClick={resource.refresh}><IconRefresh aria-hidden="true" /></IconButton>
        </form>
        {notice && <p role="status" className="text-body mb-3">{notice}</p>}{error && !remove && <p role="alert" className="text-body text-destructive mb-3">{error}</p>}
        {resource.error && <ErrorState message={resource.error.message} onRetry={resource.refresh} />}
        {resource.loading && !resource.data ? <PageSkeleton variant="table" tableKind="announcements" /> : !resource.error && resource.data && <>
            {!resource.data.items.length ? <EmptyState /> : <DataTable label="公告列表" className="announcement-table compact-list" widths={tableColumns.announcements} columns={['公告标题','类型','状态','接收范围','横幅','发布时间（UTC+08）',...recordColumns,'操作']}>
                {resource.data.items.map((a) => <tr key={a.id}>
                    <td><Link className="announcement-table-title" to={path(a)} state={state}><IconBell aria-hidden="true" data-icon-tone="slate" /><span className="truncate">{a.title || '未命名草稿'}</span></Link></td><td><OptionLabel options={typeOptions} value={a.type} /></td><td><span className={`announcement-status is-${a.status}`}><OptionLabel options={announcementStatuses} value={a.status} /></span></td>
                    <td><OptionLabel options={audienceOptions} value={a.audienceMode} />{a.status !== 'draft' && <span className="muted-text text-caption"> · {a.recipientCount} 人</span>}</td><td><BannerStatus announcement={a} /></td><td>{a.publishedAt ? formatDate(a.publishedAt) : '—'}</td>
                    <RecordCells record={a} />
                    <td><div className="flex items-center gap-1"><Button variant="subtle" size="sm" asChild><Link to={path(a)} state={state}>{a.status === 'draft' ? '编辑' : '查看'}</Link></Button>
                        <DropdownMenu><DropdownMenuTrigger asChild><IconButton label={`更多操作：${a.title || '未命名草稿'}`} variant="subtle" disabled={mutation.busy}><IconDots aria-hidden="true" /></IconButton></DropdownMenuTrigger><DropdownMenuContent align="end"><DropdownMenuItem onSelect={()=>void copy(a)}><IconCopy aria-hidden="true" />复制为草稿</DropdownMenuItem>{a.status==='draft' && <DropdownMenuItem className="text-destructive" onSelect={()=>{setError('');setRemove(a);}}><IconTrash aria-hidden="true" />删除草稿</DropdownMenuItem>}</DropdownMenuContent></DropdownMenu>
                    </div></td>
                </tr>)}
            </DataTable>}
            <Pagination page={page} total={resource.data.total} onChange={updatePage} />
        </>}
        <Dialog open={logs} onOpenChange={setLogs} title="公告操作记录" sheet resizable widthStorageKey="codrive-console-announcement-audit-width"><AnnouncementAudits /></Dialog>
        <Dialog open={!!remove} onOpenChange={(open)=>{if(!open&&!mutation.busy)setRemove(undefined);}} title="删除草稿？" description="仅删除未发布草稿，不会影响用户消息。" busy={mutation.busy} dismissOnOutside={false}>
            <p className="text-body font-medium mb-4">{remove?.title||'未命名草稿'}</p>{error&&<p role="alert" className="text-destructive text-body mb-4">{error}</p>}<div className="flex justify-end gap-2"><Button variant="secondary" disabled={mutation.busy} onClick={()=>setRemove(undefined)}>取消</Button><Button variant="destructive" disabled={mutation.busy} onClick={deleteDraft}>{mutation.busy?'删除中…':'删除草稿'}</Button></div>
        </Dialog>
    </>;
}
