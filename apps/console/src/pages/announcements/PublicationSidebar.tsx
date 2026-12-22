import { UserAvatar } from '@/components/ui/user-avatar';
import { AuditActor } from '@/pages/audit/components/AuditPerson';
import { OptionLabel } from '@/components/ui/option-label';
import { actionOptions } from '@/pages/audit/constant';
/** @description Publication facts, paged audience and latest audit events alongside the immutable article. @owner Codrive */
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Pagination } from '@/components/ui/pagination';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Skeleton } from '@/components/ui/skeleton';
import { ErrorState, EmptyState } from '@/components/states';
import { AuditDetail } from '@/pages/audit/components/AuditDetail';
import { useResource } from '@/lib/useResource';
import { formatDate } from '@/lib/utils';
import { announcementsApi, audienceOptions, type Announcement } from './api';
import { BannerStatus } from './Presentation';
function LoadingRows() { return <div role="status" aria-label="正在加载" className="space-y-3"><Skeleton className="h-4 w-2/3" /><Skeleton className="h-4 w-1/2" /></div>; }
export function PublicationSidebar({ announcement: a, onShowAudits }: {announcement: Announcement; onShowAudits: () => void}) {
    const [page,setPage] = useState(1); const [selected,setSelected] = useState('');
    const people = useResource(() => announcementsApi.recipients(a.id,page),`${a.id}:${page}:${a.version}`);
    const audits = useResource(() => announcementsApi.audits(a.id),`${a.id}:${a.version}`);
    const publisher = useResource(() => a.status === 'draft' ? Promise.resolve(null) : announcementsApi.audits(a.id,1,'action=announcement.publish'),`${a.id}:${a.status}`);
    return <aside className="announcement-settings" aria-label="公告发布信息与记录">
        <section><h2 className="field-label">发布信息</h2><dl className="announcement-properties">
            {a.status !== 'draft' && <><dt>发布人</dt><dd>{publisher.loading ? '读取中…' : publisher.error ? <Button variant="subtle" size="sm" onClick={publisher.refresh}>重试</Button> : publisher.data?.items[0] ? <AuditActor audit={publisher.data.items[0]} /> : '未知'}</dd></>}
            <dt>发布身份</dt><dd>Codrive 团队</dd><dt>{a.status === 'draft' ? '更新时间' : '发布时间'}</dt><dd>{formatDate(a.publishedAt || a.updatedAt)}<span className="block muted-text text-caption">UTC+08:00</span></dd>
            <dt>接收范围</dt><dd><OptionLabel options={audienceOptions} value={a.audienceMode} /></dd><dt>横幅状态</dt><dd><BannerStatus announcement={a} /></dd>{a.bannerEnabled && <><dt>结束时间</dt><dd>{formatDate(a.bannerExpiresAt || '')}<span className="block muted-text text-caption">UTC+08:00</span></dd></>}
        </dl></section>
        <section><h2 className="field-label">接收名单 <span className="muted-text font-normal">{a.status === 'draft' ? '发布前核对' : `${a.recipientCount} 人`}</span></h2>
            {people.loading ? <LoadingRows /> : people.error ? <ErrorState message={people.error.message} onRetry={people.refresh} /> : !people.data?.items.length ? <p className="muted-text text-caption">{a.status === 'draft' && a.audienceMode === 'all' ? '发布前核对全体有效用户' : '暂无接收人'}</p> : <>
                <ScrollArea label="公告接收名单" className="max-h-64"><ul className="space-y-3">{people.data.items.map((u) => <li key={u.id} className="flex items-center gap-2 text-ui"><UserAvatar small user={u} /><div className="min-w-0"><p>{u.name}</p><p className="muted-text text-caption break-all">{u.accountLabel}{u.accountAvailable === false ? ' · 账号已失效' : ''}</p></div></li>)}</ul></ScrollArea>
                <Pagination page={page} total={people.data.total} onChange={setPage} />
            </>}
        </section>
        <section><div className="flex items-center justify-between mb-3"><h2 className="field-label mb-0">操作记录</h2><Button size="sm" variant="subtle" onClick={onShowAudits}>全部记录</Button></div>
            {audits.loading ? <LoadingRows /> : audits.error ? <ErrorState message={audits.error.message} onRetry={audits.refresh} /> : !audits.data?.items.length ? <EmptyState /> : <ol className="announcement-events">{audits.data.items.slice(0,4).map((event) => <li key={event.id}><Button size="sm" variant="subtle" className="announcement-event-link" onClick={()=>setSelected(event.id)}><OptionLabel options={actionOptions} value={event.action} fallback={event.summary} /></Button><p className="muted-text text-caption">{formatDate(event.createdAt)}（UTC+08）</p><p className="muted-text text-caption"><AuditActor audit={event} /></p></li>)}</ol>}
        </section>
        {selected && <AuditDetail id={selected} load={announcementsApi.audit} onClose={()=>setSelected('')} />}
    </aside>;
}
