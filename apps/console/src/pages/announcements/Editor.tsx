import { RequiredMark } from '@/components/ui/required-mark';
import { audienceOptions } from './api';
/** @description Announcement draft editor; explicit save, navigation protection and server-side publishing preview. @owner Codrive */
import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { useBlocker, useNavigate, useParams, useLocation } from 'react-router-dom';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';
import { Input, Textarea } from '@/components/ui/input';
import { ChoiceGroup } from '@/components/ui/choice-group';
import { Switch } from '@/components/ui/switch';
import { DateTimePicker } from '@/components/ui/date-time-picker';
import { Skeleton } from '@/components/ui/skeleton';
import { IconEye, IconCheck } from '@/components/ui/icons';
import { DiscardChangesDialog } from '@/components/forms/DiscardChangesDialog';
import { useUnsavedChanges } from '@/components/forms/useUnsavedChanges';
import { useResource } from '@/lib/useResource';
import { dateInputValue, dateInputToISO, formatDate } from '@/lib/utils';
import { ErrorState, PageSkeleton } from '@/components/states';
import { announcementsApi, announcementTypes, contentOf, emptyContent, useAnnouncementMutation, type Content, type Announcement, type PublishPreview } from './api';
import { ApiError } from '@/lib/api';
import { MarkdownBody } from './Article';
import { RecipientPicker } from './RecipientPicker';
import { DisplayPreview, PreviewDialog } from './PreviewDialog';
const MarkdownEditor = lazy(() => import('@/components/forms/MarkdownEditor').then(module => ({ default: module.MarkdownEditor })));

export default function EditorPage() {
    const { id } = useParams(); const navigate=useNavigate(); const location=useLocation();
    // Keep the editing session mounted when the first save replaces /new with
    // its persisted URL, including publication validation errors and dialogs.
    const [created, setCreated] = useState<{ id: string; entryKey: string }>();
    const createdHere = created?.id === id ? created : undefined;
    const sessionKey = createdHere ? `new:${createdHere.entryKey}` : id ?? `new:${location.key}`;
    const header=<PageHeader title={id ? '编辑公告' : '新建公告'} back={{label:'返回公告列表',onClick:()=>navigate(`/announcements${location.state?.listSearch ? `?${location.state.listSearch}` : ''}`)}} />;
    const query = useResource(() => id ? announcementsApi.get(id) : Promise.resolve(null), sessionKey);
    if (query.loading) return <>{header}<PageSkeleton variant="publication" /></>;
    if (query.error) return <>{header}<ErrorState message={query.error.message} onRetry={query.refresh} /></>;
    if (query.data && query.data.status !== 'draft') return <>{header}<ErrorState message="公告已发布，内容不可修改。请返回详情复制为新草稿。" /><Button variant="secondary" onClick={()=>navigate(`/announcements/${id}`,{state:location.state})}>查看公告详情</Button></>;
    return <Editor key={sessionKey} initial={query.data ?? undefined} onCreated={(draft) => setCreated({ id: draft.id, entryKey: location.key })} />;
}
export function Editor({ initial, onCreated }: { initial?: Announcement; onCreated?: (draft: Announcement) => void }) {
    const navigate = useNavigate(); const location = useLocation(); const [saved, setSaved] = useState(initial);
    const [content, setContent] = useState<Content>(() => initial ? contentOf(initial) : emptyContent());
    const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
    const showError = (e: unknown) => {
        setError((e as Error).message); const fields = e instanceof ApiError ? e.fieldErrors ?? {} : {}; setFieldErrors(fields);
        if (fields.body) setView('edit');
        const first = Object.keys(fields)[0];
        requestAnimationFrame(() => document.getElementById(first === 'recipientIds' ? 'recipient-search' : `announcement-${first}`)?.focus());
    };
    const fieldError = (field: string) => fieldErrors[field] ? <p id={`error-${field}`} className="mt-1 text-caption text-destructive" role="alert">{fieldErrors[field]}</p> : null;
    const [error, setError] = useState(''); const [previewError, setPreviewError] = useState(''); const [feedback, setFeedback] = useState('');
    const [displayPreview, setDisplayPreview] = useState(false);
    const [preview, setPreview] = useState<PublishPreview>(); const [previewBusy, setPreviewBusy] = useState(false); const [view, setView] = useState('edit');
    const [uploadBlocking, setUploadBlocking] = useState(false);
    const mutation = useAnnouncementMutation(); const busy = mutation.busy || previewBusy;
    const baseline = useRef(JSON.stringify(initial ? contentOf(initial) : emptyContent())); const bypass = useRef(false);
    useEffect(() => { bypass.current = false; }, [location.key]);
    const dirty = uploadBlocking || JSON.stringify(content) !== baseline.current;
    useUnsavedChanges(dirty, busy);
    const blocker = useBlocker(() => !bypass.current && (dirty || busy));
    const update = <K extends keyof Content>(key: K, value: Content[K]) => { bypass.current = false; setContent((old) => ({ ...old, [key]: value })); setError(''); setFieldErrors({}); setFeedback(''); };
    const save = async () => {
        if (uploadBlocking) throw new Error('请等待图片上传完成，或重试、移除失败的图片');
        const result = await mutation.run(saved ? 'update' : 'create', saved?.id ?? '', { ...content, expectedVersion: saved?.version ?? 0 });
        setSaved(result); setContent(contentOf(result)); baseline.current = JSON.stringify(contentOf(result)); setFeedback(`已保存 · ${formatDate(result.updatedAt)}`);
        if (!saved) {
            onCreated?.(result);
            bypass.current = true;
            navigate(`/announcements/${result.id}/edit`, { replace: true, state: location.state });
        }
        return result;
    };
    const doSave = async () => { setError(''); try { await save(); } catch (e) { showError(e); } };
    const prepare = async () => {
        setError(''); setPreviewError(''); setPreviewBusy(true);
        try { const a = dirty || !saved ? await save() : saved; setPreview(await announcementsApi.preview(a)); }
        catch (e) { showError(e); } finally { setPreviewBusy(false); }
    };
    const publish = async () => {
        if (!preview || !saved) return;
        setPreviewError('');
        try { const result = await mutation.run('publish', saved.id, { expectedVersion: preview.version, previewToken: preview.token }); bypass.current = true; navigate(`/announcements/${result.id}`, { replace: true, state: location.state }); }
        catch (e) { setPreviewError((e as Error).message); }
    };
    const back = () => navigate(`/announcements${location.state?.listSearch ? `?${location.state.listSearch}` : ''}`);
    const fieldProps = (key: string) => ({ id: `announcement-${key}`, 'aria-required': ['title','body','bannerText'].includes(key), 'aria-invalid': !!fieldErrors[key], 'aria-describedby': fieldErrors[key] ? `error-${key}` : undefined });
    return <>
        <PageHeader wrapActions title={saved ? '编辑公告' : '新建公告'} back={{label:'返回公告列表',onClick:back,disabled:busy}}
            meta={<span role="status" className="inline-flex items-center gap-1">{!dirty && saved && <IconCheck aria-hidden="true" />}{dirty ? '有未保存修改' : saved ? '草稿已保存' : '尚未保存'}</span>}
            action={<><Button variant="secondary" disabled={busy || uploadBlocking} onClick={doSave}>{mutation.busy && !preview ? '保存中…' : '保存草稿'}</Button><Button variant="secondary" disabled={busy || uploadBlocking} onClick={() => setDisplayPreview(true)}><IconEye aria-hidden="true" />预览</Button><Button disabled={busy || uploadBlocking} onClick={prepare}>{previewBusy ? '核对中…' : '发布公告'}</Button></>} />
        {feedback && <p className="sr-only" role="status">{feedback}</p>}
        {error && <p className="mb-4 rounded-md bg-muted p-3 text-body text-destructive" role="alert">{error}</p>}
        <fieldset disabled={busy} className="announcement-editor announcement-layout">
            <div className="min-w-0 space-y-6">
                <div><label className="field-label" htmlFor="announcement-title">公告标题<RequiredMark /></label><Input autoFocus {...fieldProps('title')} value={content.title} onChange={(e) => update('title', e.target.value)} placeholder="用一句话说清楚这次公告" />{fieldError('title')}</div>
                <div><div className="flex items-center justify-between gap-2 mb-2"><label className="field-label mb-0" htmlFor="announcement-summary">列表摘要</label><Button size="sm" variant="subtle" disabled={!content.body.trim()} onClick={() => update('summary', Array.from(content.body.replace(/!\[([^\]]*)\]\([^)]*\)/g,'$1').replace(/\[([^\]]*)\]\([^)]*\)/g,'$1').replace(/<[^>]*>/g,'').replace(/[#*_`>|~-]/g,'').replace(/\s+/g,' ').trim()).slice(0,160).join(''))}>从正文提取</Button></div><Textarea {...fieldProps('summary')} rows={2} value={content.summary} onChange={(e) => update('summary', e.target.value)} placeholder="为空时自动提取正文摘要" />{fieldError('summary')}</div>
                <Suspense fallback={<div role="status" aria-label="正文编辑器加载中" className="space-y-3"><Skeleton className="h-8 w-full" /><Skeleton className="h-80 w-full" /></div>}><MarkdownEditor onUploadBlockingChange={setUploadBlocking} id="announcement-body" value={content.body} onChange={(body) => update('body', body)} mode={view} onModeChange={setView} disabled={busy} invalid={!!fieldErrors.body} describedBy={fieldErrors.body ? 'error-body' : undefined} renderPreview={(body) => <MarkdownBody body={body} />} /></Suspense>
                {fieldError('body')}
            </div>
            <aside className="announcement-settings">
                <section><label className="field-label" htmlFor="announcement-type">公告类型<RequiredMark /></label><Select {...fieldProps('type')} aria-required="true" disabled={busy} value={content.type} onValueChange={(v) => update('type', v)} options={announcementTypes} />{fieldError('type')}</section>
                <section id="announcement-audienceMode" tabIndex={-1}><h2 className="field-label">接收范围<RequiredMark /></h2><ChoiceGroup required invalid={!!fieldErrors.audienceMode} describedBy={fieldErrors.audienceMode ? 'error-audienceMode' : undefined} label="接收范围" disabled={busy} value={content.audienceMode} onValueChange={(v) => update('audienceMode', v as Content['audienceMode'])} options={audienceOptions} />
                    {content.audienceMode === 'selected' && <div className="mt-3"><RecipientPicker invalid={!!fieldErrors.recipientIds} describedBy={fieldErrors.recipientIds ? 'error-recipientIds' : undefined} ids={content.recipientIds} onChange={(v) => update('recipientIds', v)} draftId={saved?.id} disabled={busy} /></div>}
                    {fieldError('recipientIds')}{fieldError('audienceMode')}<p className="muted-text mt-3 text-caption">发布时固定名单，之后加入的用户不会补收。</p>
                </section>
                <section><div className="flex items-center justify-between gap-3"><label htmlFor="announcement-bannerEnabled"><span className="field-label mb-1">顶部横幅</span><span className="muted-text text-caption">在主站各页面提醒接收人</span></label><Switch id="announcement-bannerEnabled" aria-label="开启顶部横幅" disabled={busy} checked={content.bannerEnabled} onCheckedChange={(checked) => update('bannerEnabled', checked)} /></div>
                    {content.bannerEnabled && <div className="mt-5 space-y-4"><div><label className="field-label" htmlFor="announcement-bannerText">横幅文案<RequiredMark /></label><Textarea {...fieldProps('bannerText')} rows={3} value={content.bannerText} onChange={(e) => update('bannerText', e.target.value)} placeholder="用一句话提醒需要关注的事项" />{fieldError('bannerText')}</div><div><label className="field-label" htmlFor="announcement-bannerExpiresAt">结束时间 · UTC+08:00<RequiredMark /></label><DateTimePicker required id="announcement-bannerExpiresAt" label="结束时间 · UTC+08:00" disabled={busy} invalid={!!fieldErrors.bannerExpiresAt} describedBy={fieldErrors.bannerExpiresAt ? 'error-bannerExpiresAt' : undefined} value={dateInputValue(content.bannerExpiresAt)} onChange={(value) => update('bannerExpiresAt', value ? dateInputToISO(value) : null)} />{fieldError('bannerExpiresAt')}</div><p className="muted-text text-caption">到期只结束横幅，消息中心仍可阅读。</p></div>}
                </section>
                <p className="muted-text text-caption">发布后正文与接收范围固定。需要更正时，请复制为新草稿。</p>
            </aside>
        </fieldset>
        {displayPreview && <DisplayPreview content={content} onClose={() => setDisplayPreview(false)} />}
        {preview && <PreviewDialog preview={preview} busy={mutation.busy} error={previewError} onClose={() => setPreview(undefined)} onPublish={publish} />}
        <DiscardChangesDialog open={blocker.state === 'blocked' && !busy} onContinue={() => blocker.state === 'blocked' && blocker.reset()} onDiscard={() => blocker.state === 'blocked' && blocker.proceed()} />
    </>;
}
