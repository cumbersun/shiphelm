import { bannerEnabledOptions } from './Presentation';
import { OptionIcon, OptionLabel } from '@/components/ui/option-label';
import { typeOption, audienceOptions, announcementTypes as typeOptions } from './api';
/** @description Separate non-mutating display preview and server-validated publication confirmation. @owner Codrive */
import { useState } from 'react';
import { Dialog } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Disclosure } from '@/components/ui/disclosure';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { IconBell, IconArrowUpRight, IconX } from '@/components/ui/icons';
import { IconButton } from '@/components/ui/icon-button';
import codriveLogoUrl from '@/assets/codrive-logo.png';
import { Skeleton } from '@/components/ui/skeleton';
import { useResource } from '@/lib/useResource';
import { formatDate } from '@/lib/utils';
import { Pagination } from '@/components/ui/pagination';
import { Article } from './Article';
import { announcementsApi, typeLabel, type PublishPreview, type Content } from './api';
export function DisplayPreview({ content, onClose }: {content: Content; onClose: () => void}) {
    const [tab, setTab] = useState('article');
    const [bannerDismissed, setBannerDismissed] = useState(false);
    return <Dialog open onOpenChange={(open) => {if (!open) onClose();}} title="发布预览" size="wide" description="查看用户收到的内容，不保存草稿、不产生消息或已读记录。">
        <Tabs value={tab} onValueChange={setTab}>
            <TabsList aria-label="预览内容"><TabsTrigger value="list">列表摘要</TabsTrigger><TabsTrigger value="article">公告正文</TabsTrigger><TabsTrigger value="banner">顶部横幅</TabsTrigger></TabsList>
            <div className="announcement-preview mt-4">
                <TabsContent value="article"><Article content={content} /></TabsContent>
                <TabsContent value="list"><div className="announcement-preview-row"><img className="announcement-preview-avatar" src={codriveLogoUrl} alt="Gate Codrive" /><div className="min-w-0 flex-1"><p className="font-medium flex items-center gap-1.5"><OptionIcon option={typeOption(content.type)} className="icon-small shrink-0" /><span className="truncate">{content.title || '公告标题'}</span></p><p className="muted-text my-2 text-body">{content.summary || '未填写摘要；发布核对时由服务端从正文生成。'}</p><p className="muted-text text-caption">公告 · {typeLabel(content.type)} · 发布后显示时间</p></div><span className="announcement-unread" aria-label="未读" /></div></TabsContent>
                <TabsContent value="banner">{content.bannerEnabled ? <>{!bannerDismissed ? <aside className="announcement-banner-preview"><IconBell aria-hidden="true" /><span>{content.bannerText || '横幅文案将在这里显示'}</span><Button size="sm" className="announcement-preview-link" variant="subtle" onClick={() => setTab('article')}>查看公告<IconArrowUpRight aria-hidden="true" /></Button><IconButton variant="subtle" className="announcement-preview-close" label="关闭横幅预览" onClick={() => setBannerDismissed(true)}><IconX aria-hidden="true" /></IconButton></aside> : <div className="flex items-center gap-2 text-caption muted-text"><span role="status">已关闭横幅预览</span><Button size="sm" variant="subtle" onClick={() => setBannerDismissed(false)}>重新显示横幅</Button></div>}<div className="p-8 muted-text text-body">工作台页面内容</div></> : <p className="muted-text py-8 text-center text-body">未开启顶部横幅，此公告只在消息中心展示。</p>}</TabsContent>
            </div>
        </Tabs>
    </Dialog>;
}
export function PreviewDialog({ preview, busy, error, onClose, onPublish }: { preview: PublishPreview; busy: boolean; error: string; onClose: () => void; onPublish: () => void }) {
    const [open, setOpen] = useState(true); const [page, setPage] = useState(1); const [expanded, setExpanded] = useState(false);
    const people = useResource(() => expanded ? announcementsApi.recipients(preview.announcementId, page, preview.token) : Promise.resolve(null), `${preview.token}:${page}:${expanded}`);
    const c = preview.content;
    return <Dialog open={open} onOpenChange={(value) => { if (!busy) setOpen(value); }} onAfterClose={onClose} title="确认发布公告" busy={busy} dismissOnOutside={false}
        description={`将发送给 ${preview.recipientCount} 位用户；发布后正文和接收范围不可修改。`}>
        <h2 className="text-section font-semibold mb-4">{c.title}</h2>
        <dl className="announcement-properties"><dt>公告类型</dt><dd><OptionLabel options={typeOptions} value={c.type} /></dd><dt>接收范围</dt><dd><OptionLabel options={audienceOptions} value={c.audienceMode} /> · {preview.recipientCount} 人</dd><dt>列表摘要</dt><dd>{c.summary}</dd><dt>顶部横幅</dt><dd><OptionLabel options={bannerEnabledOptions} value={String(c.bannerEnabled)} />{c.bannerEnabled && ` · 至 ${formatDate(c.bannerExpiresAt!)}（UTC+08:00）`}</dd></dl>
        <Disclosure className="my-5" title={`核对接收人（${preview.recipientCount} 人）`} open={expanded} onOpenChange={setExpanded}>
            {people.loading ? <div role="status" aria-label="加载接收名单" className="space-y-3 py-3"><Skeleton className="h-5 w-2/3" /><Skeleton className="h-5 w-1/2" /></div> : people.error ? <p role="alert">{people.error.message}<Button variant="subtle" onClick={people.refresh}>重试</Button></p> : <><ul className="my-3 space-y-2">{people.data?.items.map((u) => <li key={u.id} className="text-body">{u.name} <span className="muted-text">{u.accountLabel}</span></li>)}</ul><Pagination page={page} total={preview.recipientCount} onChange={setPage} /></>}
        </Disclosure>
        <p className="muted-text text-caption">核对结果有效至 {formatDate(preview.expiresAt)}（UTC+08:00）。接收范围变化时需要重新核对。</p>
        {error && <p role="alert" className="my-3 text-body text-destructive">{error}</p>}
        <div className="mt-5 flex justify-end gap-2"><Button variant="secondary" disabled={busy} onClick={() => setOpen(false)}>继续编辑</Button><Button disabled={busy} aria-busy={busy} onClick={onPublish}>{busy ? '发布中…' : '确认发布'}</Button></div>
    </Dialog>;
}
