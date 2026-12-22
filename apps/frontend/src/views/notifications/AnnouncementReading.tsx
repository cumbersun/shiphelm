/** @description Read-only announcement article; no discussion, mention, report or attachment requests. @owner Codrive */
import { useEffect, useRef, useState, type ReactNode, type ReactElement } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Button, Tooltip, Checkbox } from '@gate/gate-ui';
import { MantineProvider, ScrollArea } from '@mantine/core';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { IconBell, IconCopy, IconArrowLeft, IconArchive, IconArchiveOff, IconMail, IconMailOpened } from '@/ui/icons';
import { fetchNotificationDetail, type AnnouncementNotificationGroup, type NotificationAction, type NotificationGroup, type NotificationPage, type NotificationDetail } from '@/api/notificationsApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { NotificationDetailSkeleton } from './NotificationSkeleton';
import { announcementTypeIcon, announcementTypeLabel, safeAnnouncementURL } from './announcementPresentation';
import { useAnnouncementVisibility } from './useAnnouncementVisibility';
import { formatAnnouncementTime } from './announcementTime';
import codriveLogoUrl from '@/assets/logo.png';
import './announcements.css';
function AnnouncementScroll({children,label}: {children:ReactNode;label:string}) { return <MantineProvider withCssVariables={false} withGlobalClasses={false} getRootElement={()=>undefined}><ScrollArea type="scroll" scrollbars="x" offsetScrollbars={false} className="announcement-inline-scroll" viewportProps={{tabIndex:0,'aria-label':label,role:'region'}}>{children}</ScrollArea></MantineProvider>; }
function SafeImage({ src, alt }: { src?: string; alt?: string }) {
    const [failed, setFailed] = useState(false);
    return !src || failed ? <span className="announcement-image-error">图片无法显示{alt ? `：${alt}` : ''}</span> : <span className="announcement-image"><Button type="text" size="xs" className="announcement-image-button" aria-label={`放大图片：${alt || '公告图片'}`} onClick={()=>openPreviewModal({url:src,fileName:alt||undefined,kind:'image'})}><img src={src} alt={alt ?? ''} loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} /></Button>{alt&&<span className="announcement-image-caption">{alt}</span>}</span>;
}
function AnnouncementCode({children}:{children?:ReactNode}) {
    const [feedback,setFeedback]=useState('复制代码'); const code=children as ReactElement<{children?:ReactNode;className?:string}>; const text=typeof code?.props?.children==='string'?code.props.children:'';
    return <div className="announcement-code"><div className="announcement-code-heading"><span>{code?.props?.className?.replace('language-','')||'代码'}</span><Button type="text" size="xs" onClick={async()=>{try{await navigator.clipboard.writeText(text);setFeedback('已复制');}catch{setFeedback('复制失败，请选取代码复制');}}}><IconCopy size={14}/>{feedback}</Button></div><AnnouncementScroll label="公告代码"><pre>{children}</pre></AnnouncementScroll></div>;
}
export function AnnouncementBody({ body }: { body: string }) { return <div className="announcement-markdown"><Markdown skipHtml remarkPlugins={[remarkGfm]} urlTransform={safeAnnouncementURL} components={{ a: ({ href, children }) => href ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a> : <span>{children}</span>, img: ({ src, alt }) => <SafeImage key={src} src={src} alt={alt} />,h1:({children})=><h2>{children}</h2>,table:({children})=><AnnouncementScroll label="公告表格"><table>{children}</table></AnnouncementScroll>,pre:AnnouncementCode,input:({checked})=><Checkbox checked={!!checked} disabled aria-label={checked?'已完成事项':'未完成事项'} /> }}>{body}</Markdown></div>; }
function ReadingAction({label,children,onClick,disabled}:{label:string;children:ReactNode;onClick:()=>void;disabled?:boolean}) {return <Tooltip label={label}><Button type="text" size="xs" className="notification-icon-button" aria-label={label} disabled={disabled} onClick={onClick}>{children}</Button></Tooltip>;}
export function AnnouncementReading({ group, active, windowActions, onBack, onRead, onAction, busy }: { group: AnnouncementNotificationGroup; active: boolean; windowActions?: ReactNode; onBack: () => void; onRead: (g: NotificationGroup) => Promise<unknown>; onAction: (action: NotificationAction, group: NotificationGroup) => void; busy: boolean }) {
    const userId = useCurrentUserStore((s) => s.user?.userId); const client = useQueryClient();
    const visibility = useAnnouncementVisibility(active); const acknowledged = useRef(false);
    const detail = useQuery({ queryKey: ['notifications', 'detail', userId, group.id, group.kind], queryFn: ({ signal }) => fetchNotificationDetail(group.id, undefined, signal, undefined, group.kind), enabled: visibility.visible, refetchInterval: visibility.visible ? 30_000 : false, refetchOnWindowFocus: false, staleTime: 0, retry: false });
    const refetch = detail.refetch;
    useEffect(() => { if (visibility.visible) void refetch({ cancelRefetch: false }); }, [visibility.visible, visibility.freshAfter, group.contentRevision, refetch]);
    const data = detail.data?.kind === 'announcement' ? detail.data : undefined;
    // A background poll must not unmount the article or reset its scroll position.
    // Returning from a hidden view still requires revalidation before showing it.
    const fresh = visibility.visible && !detail.isError && detail.dataUpdatedAt >= visibility.freshAfter;
    const current = data && data.group.revision > group.revision ? data.group : group;
    const TypeIcon = announcementTypeIcon(data?.announcement.type ?? group.announcementType);
    const withdrawn = data?.group.announcementStatus === 'withdrawn' || group.announcementStatus === 'withdrawn';
    useEffect(() => {
        if (!data || !fresh || detail.isFetching) return;
        // Replace stale previews across every cached filter/page without adding rows or changing membership.
        client.setQueriesData<NotificationPage>({ queryKey: ['notifications', 'list', userId] }, (old) => old ? { ...old, items: old.items.map((g) => {
            if (g.id !== data.group.id || g.kind !== 'announcement') return g;
            const source = g.contentRevision > data.group.contentRevision ? g : data.group;
            const state = g.revision > data.group.revision ? g : data.group;
            return { ...source, revision: state.revision, archived: state.archived, unread: source.announcementStatus === 'withdrawn' ? false : state.unread };
        }) } : old);
        if (withdrawn) {
            client.setQueriesData<NotificationDetail>({ queryKey: ['notifications', 'resolve', userId, group.id] }, (old) => old?.kind === 'announcement' ? { ...old, announcement: data.announcement, group: { ...old.group, announcementStatus: 'withdrawn', contentRevision: data.group.contentRevision, preview: '公告已撤回', unread: false } } : old);
            return;
        }
        if (acknowledged.current) return;
        acknowledged.current = true;
        void onRead(data.group);
    }, [data, fresh, detail.isFetching, withdrawn, client, userId, group.id, onRead]);
    return <>
        <header className="notification-detail-header announcement-reading-toolbar"><ReadingAction label="返回消息列表" onClick={onBack}><IconArrowLeft size={17} /></ReadingAction><span className="notification-breadcrumb"><IconBell size={15} aria-hidden="true" />系统公告</span><div className="notification-detail-actions">
            {!withdrawn && <ReadingAction label={current.unread ? '标为已读' : '标为未读'} disabled={busy || !fresh || !data} onClick={() => onAction(current.unread ? 'read' : 'unread', current)}>{current.unread ? <IconMailOpened size={16} /> : <IconMail size={16} />}</ReadingAction>}
            <ReadingAction label={group.archived ? '移回收件箱' : '归档消息'} disabled={busy || !fresh || !data} onClick={() => onAction(group.archived ? 'restore' : 'archive', current)}>{group.archived ? <IconArchiveOff size={16} /> : <IconArchive size={16} />}</ReadingAction>
        </div><div className="notification-reading-window-actions">{windowActions}</div></header>
        {detail.isError ? <div className="notification-failure" role="alert">公告暂不可用，请重试。<Button type="text" size="xs" onClick={() => void refetch()}>重试</Button></div> : !fresh || !data ? <NotificationDetailSkeleton /> : <div className="notification-reading-scroll"><article className="notification-reading-content announcement-reading"><p className="announcement-type"><TypeIcon size={16} aria-hidden="true" />{announcementTypeLabel(data.announcement.type)}</p><h2>{data.announcement.title}</h2><div className="announcement-reading-meta"><img className="announcement-team-avatar" src={codriveLogoUrl} alt="Gate Codrive" /><span>Codrive 团队</span><span aria-hidden="true">·</span><time>{formatAnnouncementTime(data.announcement.publishedAt)}</time>{group.archived && <><i /><span>已归档</span></>}</div>
            {withdrawn ? <div className="announcement-withdrawn" role="status">公告已撤回</div> : <>{data.announcement.summary && <p className="announcement-reading-summary">{data.announcement.summary}</p>}<AnnouncementBody body={data.announcement.body} /></>}
        </article></div>}
    </>;
}
