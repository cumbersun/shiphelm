import { OptionIcon, OptionLabel } from '@/components/ui/option-label';
import { announcementStatuses } from './api';
/** @description Immutable article left, publication context right; lifecycle actions keep the tested server contract. @owner Codrive */
import { useState } from 'react';
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom';
import { useResource } from '@/lib/useResource';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { IconCopy, IconEye } from '@/components/ui/icons';
import { ErrorState, PageSkeleton } from '@/components/states';
import { announcementsApi, useAnnouncementMutation } from './api';
import { Article } from './Article';
import { AnnouncementAudits } from './Audit';
import { PublicationSidebar } from './PublicationSidebar';
import { bannerLabel } from './Presentation';
export default function AnnouncementDetail() {
    const { id = '' } = useParams(); const navigate = useNavigate(); const location = useLocation();
    const r = useResource(() => announcementsApi.get(id), id); const mutation = useAnnouncementMutation();
    const [logs, setLogs] = useState(false); const [action, setAction] = useState(''); const [error, setError] = useState(''); const [notice, setNotice] = useState('');
    const a = r.data; const listURL = `/announcements${location.state?.listSearch ? `?${location.state.listSearch}` : ''}`;
    const back = {label:'返回公告列表',onClick:()=>navigate(listURL),disabled:mutation.busy};
    if (r.loading && !a) return <><PageHeader title="公告详情" back={back} /><PageSkeleton variant="publication" /></>;
    if (r.error) return <><PageHeader title="公告详情" back={back} /><ErrorState message={r.error.message} onRetry={r.refresh} /></>;
    if (!a) return null;
    const apply = async (value: string) => {
        setError('');
        try {
            const result = await mutation.run(value, id, value === 'copy' ? {} : { expectedVersion: a.version });
            setAction('');
            if (value === 'copy') navigate(`/announcements/${result.id}/edit`,{state:location.state});
            else if (value === 'delete') navigate(listURL);
            else { setNotice(value === 'withdraw' ? '公告已撤回，接收人将看到撤回提示。' : '横幅已停止，公告仍可阅读。'); await r.refresh(); }
        } catch (e) { setError((e as Error).message); }
    };
    const statusOption = announcementStatuses.find(option => option.value === a.status);
    const labels: Record<string, string> = { withdraw: '撤回公告', 'stop-banner': '停止横幅', delete: '删除草稿' };
    return <>
        <PageHeader wrapActions title="公告详情" back={back} meta={<span className={`announcement-status is-${a.status}`}><OptionLabel options={announcementStatuses} value={a.status} /></span>} action={<>
            <Button variant="secondary" disabled={mutation.busy} onClick={() => apply('copy')}><IconCopy aria-hidden="true" />复制为草稿</Button>
            {a.status === 'draft' ? <><Button asChild><Link to={`/announcements/${id}/edit`} state={location.state}>继续编辑</Link></Button><Button variant="dangerSubtle" disabled={mutation.busy} onClick={() => setAction('delete')}>删除草稿</Button></> : a.status === 'published' && <>
                {bannerLabel(a) === '展示中' && <Button variant="secondary" disabled={mutation.busy} onClick={() => setAction('stop-banner')}>停止横幅</Button>}<Button variant="dangerSubtle" disabled={mutation.busy} onClick={() => setAction('withdraw')}>撤回公告</Button>
            </>}
        </>} />
        {notice && <p role="status" className="mb-4 text-body">{notice}</p>}{error && !action && <p role="alert" className="mb-4 text-body text-destructive">{error}</p>}
        <div className={`announcement-publication-result is-${a.status}`}>
            <OptionIcon option={statusOption} />
            <div className="min-w-0 flex-1"><p className="font-medium text-ui">{a.status === 'withdrawn' ? '公告已撤回，用户端仅保留提示' : a.status === 'draft' ? '草稿尚未发布' : `发布完成，${a.recipientCount} 位接收人可见`}</p><p className="muted-text text-caption mt-1">{a.status === 'withdrawn' ? '后台保留原始发布内容及操作记录。' : a.status === 'draft' ? '这里展示草稿内容，不产生消息或已读记录。' : '接收名单已固定。后台查看不记录阅读状态。'}</p></div>
            {a.status !== 'draft' && <Button variant="secondary" asChild><a href={`/notifications?notificationId=${encodeURIComponent(`announcement:${id}`)}`} target="_blank" rel="noopener noreferrer"><IconEye aria-hidden="true" />以当前账号查看用户端</a></Button>}
        </div>
        <div className="announcement-layout"><div className="announcement-published-article"><Article content={a} publishedAt={a.publishedAt} /></div><PublicationSidebar announcement={a} onShowAudits={() => setLogs(true)} /></div>
        <Dialog open={logs} onOpenChange={setLogs} title="公告操作记录" sheet resizable widthStorageKey="codrive-console-announcement-audit-width"><AnnouncementAudits id={id} /></Dialog>
        <Dialog open={!!action} onOpenChange={(value) => { if (!value && !mutation.busy) setAction(''); }} title={labels[action] ?? '确认操作'} busy={mutation.busy} dismissOnOutside={false} description={action === 'withdraw' ? '接收人将只看到标题和撤回提示，正文及横幅不再可见；后台保留原文和操作记录。' : action === 'delete' ? '删除后此草稿不再显示。' : '停止后所有接收人不再看到横幅，消息中心仍可阅读公告。'}>
            <p className="mb-4 text-body font-medium">{a.title}</p>{error && <p role="alert" className="mb-4 text-destructive">{error}</p>}
            <div className="flex justify-end gap-2"><Button variant="secondary" disabled={mutation.busy} onClick={() => setAction('')}>取消</Button><Button variant="destructive" disabled={mutation.busy} onClick={() => apply(action)}>{mutation.busy ? '处理中…' : `确认${labels[action] ?? ''}`}</Button></div>
        </Dialog>
    </>;
}
