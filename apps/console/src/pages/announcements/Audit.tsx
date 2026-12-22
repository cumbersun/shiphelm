import { recordColumns, RecordCells } from '@/components/ui/record-columns';
import { OptionLabel } from '@/components/ui/option-label';
import { IconStack2 } from '@/components/ui/icons';
/** @description Module-limited audit browser, reusing the Console audit detail shell. @owner Codrive */
import { useId, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { DateTimePicker } from '@/components/ui/date-time-picker';
import { tableColumns } from '@/lib/table-layout';
import { useResource } from '@/lib/useResource';
import { dateInputToISO } from '@/lib/utils';
import { Select } from '@/components/ui/select';
import { Button } from '@/components/ui/button';
import { DataTable } from '@/components/ui/data-table';
import { PageHeader } from '@/components/layout/PageHeader';
import { Pagination } from '@/components/ui/pagination';
import { EmptyState, ErrorState, PageSkeleton } from '@/components/states';
import { AuditDetail } from '@/pages/audit/components/AuditDetail';
import { actionLabels, actionOptions } from '@/pages/audit/constant';
import { announcementsApi } from './api';
export function AnnouncementAudits({ id = '' }: { id?: string }) {
    const [draft, setDraft] = useState({action:'',from:'',to:''}); const [query, setQuery] = useState('');
    const fieldId = useId();
    const [error, setError] = useState('');
    const filters = new URLSearchParams();
    if (draft.action) filters.set('action', draft.action);
    if (draft.from) filters.set('from', dateInputToISO(draft.from));
    if (draft.to) filters.set('to', dateInputToISO(draft.to));
    const pending = filters.toString() !== query;
    const change = (next: typeof draft) => { setDraft(next); setError(''); };
    const [page, setPage] = useState(1); const [selected, setSelected] = useState('');
    const r = useResource(() => announcementsApi.audits(id, page, query), `${id}:${page}:${query}`);
    return <div className="announcement-audits">
        <form className="page-toolbar announcement-audit-filters" aria-label="公告操作记录筛选" onSubmit={(e) => {
            e.preventDefault();
            if (!pending || r.loading) return;
            if (draft.from && draft.to && draft.from >= draft.to) { setError('结束时间必须晚于开始时间'); return; }
            setError(''); setPage(1); setQuery(filters.toString());
        }}>
            <div className="announcement-audit-fields">
                <div className="announcement-audit-action"><label className="field-label text-caption" htmlFor={`${fieldId}-action`}>操作类型</label><Select id={`${fieldId}-action`} aria-label="公告操作类型" value={draft.action} onValueChange={(action) => change({...draft,action})} options={[{value:'',label:'全部操作',icon:IconStack2},...actionOptions.filter(option=>option.value.startsWith('announcement.'))]} /></div>
                <div><label className="field-label text-caption" htmlFor={`${fieldId}-from`}>开始（UTC+08）</label><DateTimePicker id={`${fieldId}-from`} label="操作开始时间" value={draft.from} onChange={(from)=>change({...draft,from})} /></div>
                <div><label className="field-label text-caption" htmlFor={`${fieldId}-to`}>结束（不含，UTC+08）</label><DateTimePicker id={`${fieldId}-to`} label="操作结束时间" value={draft.to} onChange={(to)=>change({...draft,to})} invalid={!!error} describedBy={error ? `${fieldId}-error` : undefined} /></div>
            </div>
            <div className="announcement-audit-filter-actions">
                <span className="sr-only" role="status">{pending ? '条件已修改，点击筛选应用' : ''}</span>
                <div className="flex items-center gap-2"><Button type="submit" variant={pending ? 'default' : 'secondary'} disabled={!pending || r.loading}>{r.loading && query ? '筛选中…' : '筛选'}</Button><Button variant="subtle" disabled={!query && !Object.values(draft).some(Boolean)} onClick={()=>{setDraft({action:'',from:'',to:''});setQuery('');setPage(1);setError('');}}>清除</Button></div>
            </div>
            {error && <p id={`${fieldId}-error`} role="alert" className="text-caption text-destructive">{error}</p>}
        </form>
        {r.loading ? <PageSkeleton variant="table" tableKind="announcementAudit" /> : r.error ? <ErrorState message={r.error.message} onRetry={r.refresh} /> : !r.data?.items.length ? <EmptyState /> : <>
            <DataTable label="公告操作记录" className="announcement-audit-table" widths={tableColumns.announcementAudit} columns={["操作","公告标题",...recordColumns,"详情"]}>{r.data.items.map((a) => <tr key={a.id}><td><OptionLabel options={actionOptions} value={a.action} fallback={a.summary} /></td><td>{a.targetLabel}</td><RecordCells record={{ createdAt: a.createdAt, createdUser: { name: a.actorLabel, avatarUrl: a.actorAvatarUrl } }} /><td><Button size="sm" variant="subtle" onClick={() => setSelected(a.id)}>查看记录</Button></td></tr>)}</DataTable>
            <Pagination page={page} total={r.data.total} onChange={setPage} />
        </>}
        {selected && <AuditDetail id={selected} load={announcementsApi.audit} onClose={() => setSelected('')} />}
    </div>;
}
export default function AnnouncementAuditPage() { const navigate=useNavigate(); return <><PageHeader title="公告操作记录" back={{label:"返回公告列表",onClick:()=>navigate("/announcements")}} /><AnnouncementAudits /></>; }
