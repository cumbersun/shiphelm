import { useDetailArrival, sourcedUrl } from '@/lib/analytics/navigationUsage';
import { useDetailDocumentView } from '@/views/requirement-lifecycle/DetailDocumentView';
import { DetailHeaderTitle } from '@/ui/DetailHeaderTitle';
import { RequirementPropertiesToggle } from '@/views/requirement-lifecycle/RequirementDetailV5Layout';
import { acceptanceDate } from './missionTaskGateway';
import { MissionAcceptancePanel } from './MissionAcceptancePanel';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
import { ARTIFACT_UPLOAD_ACCEPT } from '@/views/requirement-lifecycle/artifactUpload';
import { MissionLinkDialog } from './MissionLinkDialog';
import { MulticaHeaderButton } from '@/views/requirement-lifecycle/work-item-execution-v5/MulticaHeaderButton';
import { MulticaBindingPanel } from '@/views/requirement-lifecycle/work-item-execution-v5/WorkItemRequirementStagePanel';
import { MissionLocalToolsButton } from './MissionLocalToolsButton';
import { MissionDocuments } from './MissionDocuments';
import { PopupMenu } from '@/ui/PopupMenu';
import requirementActionDeleteIconUrl from '@/assets/requirement-action-delete.svg';
import { TaskDescriptionPanel } from './TaskDescriptionPanel';
import { IconAlertCircle, IconFileText, IconLink, IconPlus } from '@/ui/icons';
import { InlineLoading } from '@/ui/InlineLoading';
import { uploadMissionArtifact } from '@/api/taskMissionArtifactApi';
import { useTaskPeople } from './useTaskPeople';
import { Form } from 'antd';
import { MANAGEMENT_FORM_CLASS_NAME } from '@/components/advanced-entity/managementFormStyles';
import { CountedInput, REQUIREMENT_CREATE_HEADER_CLASS_NAME, REQUIREMENT_CREATE_TITLE_CLASS_NAME, REQUIREMENT_CREATE_FOOTER_CLASS_NAME, REQUIREMENT_CREATE_BODY_CLASS_NAME, REQUIREMENT_CREATE_LEFT_CLASS_NAME, REQUIREMENT_CREATE_LEFT_SCROLL_CLASS_NAME } from '@/views/requirement-create/createRequirementFormLayout';
import { RichTextEditor } from '@/components/rich-text-editor';
import { TaskCreateAttributes } from './TaskCreateAttributes';
import { TaskCreateLayout } from './TaskCreateLayout';
import { FileUpload } from '@/ui/FileUpload';
import { openPreviewModal } from '@/components/GlobalPreviewModal/store';
import { ActivityRichTextEditor } from '@/components/activity/ActivityRichTextEditor';
import { ActivityContent } from '@/components/activity/activityTimelineShared';
import { EmptyState } from '@/ui/EmptyState';
import { useEffect, useRef, useState, type CSSProperties } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { copyText } from '@/utils/clipboard';
import { getErrorMessage, wasErrorToastShown } from '@/utils/errorToast';
import { Avatar, Button, showNotification } from '@gate/gate-ui';
import { RightDrawer, DangerConfirmDialog } from '@/ui';
import { DetailLoadState } from '@/ui/DetailLoadState';
import { DetailPreviewNavigation } from '@/ui/DetailPreviewNavigation';
import { drawerNavigationRight } from '@/ui/useDrawerResize';
import { usePreviewModalBlocking } from '@/components/GlobalPreviewModal/store';
import { WINDOW_TOP_BAR_HEIGHT, isDesktopClient } from '@/components/WindowTopBar';
import { DetailNumberCopy, copyDetailNumber } from '@/views/requirement-lifecycle/DetailNumberCopy';
import { REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH } from '@/views/requirement-lifecycle/requirementDetailPreview';
import { mergeTaskFullscreenParams, readTaskFullscreen } from './taskDetailPreview';
import { TaskAttributeFields } from './TaskAttributeFields';
import { useTaskMetadata } from './useTaskMetadata';
import { taskMockEnabled } from './taskManagementRuntime';
import { ActivityTimelinePanel } from '@/components/activity/ActivityTimelinePanel';
import { TaskDetailLayout, TaskDetailSection } from './TaskDetailLayout';
import { newTaskDraft, missionExecutionDisabledReason, taskPermissions, validateTask, type IndependentTask, type TaskContext, type TaskDraft, type TaskOptions } from './taskManagementModel';
import { getTaskGateway, useRefreshTasks } from './taskManagementRuntime';
import './taskManagement.css';
const TASK_DETAIL_DRAWER_NODE_ID = 'task-detail-drawer';
// 真实新建所需选项由表单内的人员、业务线与迭代查询独立加载。
const CREATE_TASK_OPTIONS: TaskOptions = { users: [], businessLines: [], iterations: [], canCreate: true };
const taskErrorStatus = (error: unknown) => (error as { status?: number } | null)?.status;
const isTaskUnavailable = (error: unknown) => taskErrorStatus(error) === 403 || taskErrorStatus(error) === 404;

function TaskDetailNavigation({ taskId, taskIds, onTaskChange, style }: { taskId: string; taskIds: string[]; onTaskChange: (taskId: string) => void; style?: CSSProperties }) {
    const index = taskIds.indexOf(taskId);
    return <DetailPreviewNavigation
        previousLabel="上一条任务" nextLabel="下一条任务"
        previousDisabled={index <= 0}
        nextDisabled={index < 0 || index >= taskIds.length - 1}
        onPrevious={() => onTaskChange(taskIds[index - 1])}
        onNext={() => onTaskChange(taskIds[index + 1])}
        style={style}
    />;
}

export function TaskDrawer({ context, taskId, taskIds = [], creating = false, onTaskChange, onClose, initialCommentId, initialParentCommentId }: { initialCommentId?: string; initialParentCommentId?: string; context: TaskContext; taskId?: string; taskIds?: string[]; creating?: boolean; onTaskChange?: (taskId: string) => void; onClose: () => void }) {
    const [busy, setBusy] = useState(false);
    const [searchParams, setSearchParams] = useSearchParams();
    const expanded = !creating && readTaskFullscreen(searchParams);
    const toggleExpanded = () => setSearchParams(current => mergeTaskFullscreenParams(current, !expanded), { replace: true });
    const previewModalBlocking = usePreviewModalBlocking();
    const topOffset = isDesktopClient() ? WINDOW_TOP_BAR_HEIGHT : 0;
    // 403/404 重试也拿不到结果，直接展示原因。
    const query = useQuery({ queryKey: ['independent-tasks', context.spaceId, context.userId, taskId], queryFn: async () => (await getTaskGateway()).get(context, taskId!), enabled: Boolean(taskId), retry: (count, error) => !isTaskUnavailable(error) && count < 3 });
    const options = useQuery({ queryKey: ['independent-tasks', context.spaceId, context.userId, 'options'], queryFn: async () => (await getTaskGateway()).options(context), enabled: !creating || taskMockEnabled });
    useEffect(() => {
        const commentId = new URLSearchParams(window.location.search).get('comment');
        if (query.data && commentId) document.getElementById(`task-comment-${commentId}`)?.scrollIntoView?.({ block: 'center' });
    }, [query.data?.id, options.data]);
    const acceptanceTask = query.data?.taskType === 'acceptance';
    const loadError = (acceptanceTask ? undefined : options.error) ?? query.error;
    const loadStatus = taskErrorStatus(loadError);
    const ready = !isTaskUnavailable(loadError) && Boolean((options.data || acceptanceTask) && (creating || query.data));
    // 全屏后上下条按钮的定位基准（抽屉左沿）已不存在，直接隐藏。
    useDetailArrival('mission', taskId, ready && Boolean(query.data), loadError);
    const canNavigate = !creating && !expanded && Boolean(taskId && onTaskChange) && taskIds.length > 1 && taskIds.includes(taskId!);
    return <RightDrawer
        dataNodeId={creating ? 'task-create-drawer' : TASK_DETAIL_DRAWER_NODE_ID}
        open
        onOpenChange={open => !open && !busy && onClose()}
        // 详情宽度与需求详情一致；新建沿用需求新建的 1248px。
        width={expanded ? 'calc(100vw - 20px)' : creating ? 'min(1248px, calc(100vw - 48px))' : REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH}
        minWidth={creating || expanded ? undefined : `min(${REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH}px, calc(100vw - 20px))`}
        animateResize={!creating}
        resize={creating ? undefined : { storageKey: 'mission-detail', minWidth: REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, disabled: expanded }}
        navigation={canNavigate ? drawerWidth => <TaskDetailNavigation taskId={taskId!} taskIds={taskIds} onTaskChange={onTaskChange!} style={{ top: topOffset + 76, zIndex: 1003, right: drawerNavigationRight(drawerWidth) }} /> : undefined}
        // 详情与需求、BUG 一致：无遮罩，列表保持可操作，点列表空白处由页面负责关闭；新建保留遮罩。
        withOverlay={creating}
        removeScrollLock={!creating}
        closeOnClickOutside={false}
        closeOnEscape={!busy && !previewModalBlocking}
        zIndex={1002}
    >
        <div className={`task-drawer ${creating ? 'task-create-drawer' : 'mission-detail-drawer'}`}>
            {creating ? <>
                <header className={REQUIREMENT_CREATE_HEADER_CLASS_NAME}>
                    <h2 className={REQUIREMENT_CREATE_TITLE_CLASS_NAME}>新建任务</h2>
                    <DetailHeaderActions close={{ onClick: onClose, disabled: busy, label: '关闭新建任务' }} />
                </header>
                {taskMockEnabled && options.isError ? <div role="alert" className="task-message">
                    {options.error instanceof Error ? options.error.message : '加载失败'}
                    <Button type="text" onClick={() => void options.refetch()}>重试</Button>
                </div> : <TaskForm key={`${context.spaceId}:create`} context={context} options={taskMockEnabled ? options.data ?? { ...CREATE_TASK_OPTIONS, canCreate: false } : CREATE_TASK_OPTIONS} onClose={onClose} onBusyChange={setBusy} />}
            </> : ready ? <TaskForm initialCommentId={initialCommentId ?? searchParams.get('comment') ?? undefined} initialParentCommentId={initialParentCommentId ?? searchParams.get('parentComment') ?? undefined} key={`${context.spaceId}:${taskId}`} context={context} task={query.data} options={options.data ?? { ...CREATE_TASK_OPTIONS, canCreate: false }} onClose={onClose} onBusyChange={setBusy} expanded={expanded} onToggleExpanded={toggleExpanded} /> : <DetailLoadState
                entity="任务"
                headerHeight={40}
                loading={!loadError}
                // 请求层把 HTTP 状态放在 error.status，DetailLoadState 读取 response.status。
                error={loadStatus === 403 || loadStatus === 404 ? { response: { status: loadStatus } } : loadError}
                retrying={options.isFetching || query.isFetching}
                fullscreen={expanded}
                onToggleFullscreen={toggleExpanded}
                onClose={onClose}
                onRetry={() => { void options.refetch(); if (taskId) void query.refetch(); }}
            />}
        </div>
    </RightDrawer>;
}
export function TaskForm({ context, task, options: initialOptions, onClose, onBusyChange, expanded, onToggleExpanded, initialCommentId, initialParentCommentId }: { initialCommentId?: string; initialParentCommentId?: string; context: TaskContext; task?: IndependentTask; options: TaskOptions; onClose: () => void; onBusyChange?: (busy: boolean) => void; expanded?: boolean; onToggleExpanded?: () => void }) {
    const [draft, setDraft] = useState<TaskDraft>(() => task ?? newTaskDraft(context));
    const systemCreator = task?.taskType === 'acceptance' && !task.creatorId;
    const people = useTaskPeople(context, [draft.assigneeId, ...draft.followerIds, ...(task ? [task.creatorId] : [])], task?.people);
    const metadata = useTaskMetadata(taskMockEnabled ? '' : context.spaceId, draft.businessLineId);
    const taskMetadata = taskMockEnabled ? {
        businessLines: initialOptions.businessLines,
        iterations: initialOptions.iterations,
        iterationEnabled: true,
        businessLineLabel: initialOptions.businessLines.find(item => item.value === draft.businessLineId)?.label ?? '',
        businessLoading: false,
        iterationLoading: false,
        businessError: '',
        iterationError: '',
        retryBusiness: () => {},
        retryIterations: () => {},
    } : metadata;
    const options = { ...initialOptions, users: people.options, businessLines: taskMetadata.businessLines, iterations: taskMetadata.iterations };
    const [baseVersion, setBaseVersion] = useState(task?.version);
    const [editorKey, setEditorKey] = useState(0);
    const [dirty, setDirty] = useState(false);
    const [autoSaveFailed, setAutoSaveFailed] = useState(false);
    const [autoSaveReady, setAutoSaveReady] = useState(false);
    const [confirmDelete, setConfirmDelete] = useState(false);
    const [error, setError] = useState('');
    const detailRef = useRef<HTMLDivElement>(null);
    const [comment, setComment] = useState('');
    const [mentionIds, setMentionIds] = useState<string[]>([]);
    const [replyId, setReplyId] = useState<string>();
    const [draftFiles, setDraftFiles] = useState<File[]>([]);
    const [createdId, setCreatedId] = useState<string>();
    const [titleEditing, setTitleEditing] = useState(false);
    const [descriptionEditing, setDescriptionEditing] = useState(false);
    const [acceptanceBusy, setAcceptanceBusy] = useState(false);
    const { listView, viewToggle } = useDetailDocumentView();
    const [documentsCollapsed, setDocumentsCollapsed] = useState(false);
    const [addingDocument, setAddingDocument] = useState(false);
    const documentInputRef = useRef<HTMLInputElement>(null);
    const queryClient = useQueryClient();
    const [composerContainer, setComposerContainer] = useState<HTMLDivElement | null>(null);
    const lock = useRef(false);
    const deletedTaskId = useRef<string>();
    const deleteDenied = useRef(false);
    const refresh = useRefreshTasks();
    const acceptanceTask = task?.taskType === 'acceptance';
    const validation = validateTask(draft);
    const permission = task ? taskPermissions(task, context) : { edit: options.canCreate, delete: false };
    const createDependenciesBlocked = !task && (
        people.loading || Boolean(people.error)
        || taskMetadata.businessLoading || Boolean(taskMetadata.businessError)
        || (taskMetadata.iterationEnabled && (taskMetadata.iterationLoading || Boolean(taskMetadata.iterationError)))
    );
    const canAddDocuments = permission.edit && task?.status !== 'completed' && task?.status !== 'canceled';
    useEffect(() => { if (task && !dirty) { if (task.description !== draft.description) setEditorKey(key => key + 1); setDraft(task); setBaseVersion(task.version); } }, [task]);
    const missingAcceptanceResult = acceptanceTask && error.includes('请先选择验收结果');
    useEffect(() => {
        if (task?.acceptance?.result) setError(current => current.includes('请先选择验收结果') ? '' : current);
    }, [task?.acceptance?.result]);
    const update = (next: TaskDraft) => {
        if (acceptanceTask && next.status === 'completed' && next.status !== draft.status && !(task.acceptance ? task.acceptance.result : task.acceptanceResult)) {
            setError('请先选择验收结果，再将任务标记为已完成');
            return;
        }
        if (next.status !== draft.status && missingAcceptanceResult) setError('');
        setAutoSaveReady(next.title === draft.title && next.description === draft.description); setAutoSaveFailed(false); setDirty(true); setDraft(next);
    };
    const action = useMutation({
        mutationFn: async (perform: () => Promise<void>) => { if (lock.current) return; lock.current = true; try { await perform(); } finally { lock.current = false; } },
        onError: error => {
            if (deleteDenied.current) {
                setError('');
                if (!wasErrorToastShown(error)) showNotification({ type: 'error', message: getErrorMessage(error, '删除任务失败') });
                return;
            }
            setAutoSaveFailed(true);
            setError(error instanceof Error ? error.message : '操作失败，请重试');
        },
        onSuccess: () => { setError(''); },
        // 列表刷新不占用本次操作的 loading，否则删除被拒绝后确认按钮会一直转圈。
        onSettled: () => { void refresh(deletedTaskId.current); },
    });
    const autoSaveWaiting = Boolean(task && dirty && autoSaveReady && !autoSaveFailed && !Object.keys(validation).length);
    useEffect(() => { onBusyChange?.(action.isPending || autoSaveWaiting || acceptanceBusy); }, [action.isPending, autoSaveWaiting, acceptanceBusy, onBusyChange]);
    const run = (perform: () => Promise<void>) => { if (!lock.current && !action.isPending) action.mutate(perform); };
    const upload = async (file: File, kind: 'input' | 'document', id = task?.id) => {
        if (!id) return;
        const gateway = await getTaskGateway();
        const latest = await gateway.get(context, id);
        const { url } = await gateway.upload(context, file);
        try { await gateway.addFile(context, id, latest.version, { name: file.name, url, kind }); }
        catch (error) { URL.revokeObjectURL(url); throw error; }
    };
    const save = () => {
        if (createDependenciesBlocked) return;
        run(async () => {
            const errors = validateTask(draft); if (Object.keys(errors).length) throw new Error(Object.values(errors)[0]);
            const gateway = await getTaskGateway();
            if (task) {
                const updated = await gateway.update(context, task.id, baseVersion!, draft);
                setDraft(updated); setBaseVersion(updated.version); setDirty(false);
                try {
                    await refresh();
                    if (acceptanceTask) await Promise.all([
                        queryClient.invalidateQueries({queryKey:['activity-timeline','mission',task.id]}),
                        queryClient.invalidateQueries({queryKey:['query-platform']}),
                        queryClient.invalidateQueries({queryKey:['activity-timeline','requirement',task.acceptance?.requirementId]}),
                    ]);
                } catch { throw new Error('属性已保存，但刷新失败，请重新加载任务。'); }
            } else {
                const id = createdId ?? (await gateway.create(context, draft)).id;
                setCreatedId(id);
                for (const file of draftFiles) { await upload(file, 'input', id); setDraftFiles(current => current.filter(item => item !== file)); }
                onClose();
            }
        });
    };
    // Text fields commit on blur; selected attributes commit immediately.
    useEffect(() => {
        if (!task || !dirty || !autoSaveReady || !permission.edit || action.isPending || autoSaveFailed || Object.keys(validation).length) return;
        const timer = window.setTimeout(save, 0);
        return () => window.clearTimeout(timer);
    }, [draft, dirty, task, action.isPending, autoSaveFailed, autoSaveReady]);
    const files = (kind: 'input' | 'document') => <div className={`task-files task-files-${kind}`}>
        {task?.files.filter(file => file.kind === kind).map(file => <div className="task-file" key={file.id}><Button type="text" onClick={() => openPreviewModal({ url: file.url, fileName: file.name })}>{file.name}</Button>{(kind === 'document' ? canAddDocuments : permission.edit) && <Button type="text" disabled={action.isPending || acceptanceBusy} onClick={() => run(async () => { await (await getTaskGateway()).removeFile(context, task.id, task.version, file.id); })}>移除</Button>}</div>)}
        {permission.edit && kind === 'input' && <FileUpload compact multiple title={kind === 'input' ? '添加附件' : '上传文档'} value={task ? [] : draftFiles.map((file, index) => ({ id: String(index), file }))} disabled={action.isPending} onChange={items => { if (!task) setDraftFiles(items.map(item => item.file)); else run(async () => { for (const item of items) await upload(item.file, kind); }); }} />}
        {kind === 'document' && addingDocument && task && canAddDocuments && <MissionLinkDialog onClose={() => setAddingDocument(false)} onSubmit={async (name, url) => {
            await (await getTaskGateway()).addFile(context, task.id, task.version, { name, url, kind });
            await refresh();
        }} />}
    </div>;

    if (task) {
        const copyLink = async () => {
            const url = new URL('/project-space/tasks', window.location.origin);
            url.searchParams.set('spaceId', context.spaceId);
            url.searchParams.set('independentTask', task.id);
            const success = await copyText(sourcedUrl(url.href, 'share'));
            showNotification({ type: success ? 'success' : 'error', message: success ? '链接已复制' : '复制失败，请重试' });
        };
        const header = (
            <>
                <div className="mission-detail-title-wrap">
                    <DetailHeaderTitle onEditingChange={setTitleEditing} title={draft.title} label="任务名称" maxLength={100} readOnly={!permission.edit || action.isPending}
                        onSave={async title => {
                            if (lock.current || action.isPending) throw new Error('请等待当前保存完成');
                            await action.mutateAsync(async () => {
                                const next = { ...draft, title };
                                const errors = validateTask(next);
                                if (Object.keys(errors).length) throw new Error(Object.values(errors)[0]);
                                const updated = await (await getTaskGateway()).update(context, task.id, baseVersion!, next);
                                setDraft(updated); setBaseVersion(updated.version); setDirty(false);
                            });
                        }} />
                    {task.missionNo && <DetailNumberCopy value={task.missionNo} label="任务编号" className="mission-detail-number" />}
                    {dirty && validation.title ? <span className="mission-detail-title-error">{validation.title}</span> : null}
                </div>
                <div className="mission-detail-header-actions detail-header-toolbar">
                    <MissionLocalToolsButton task={task} context={context} busy={dirty || titleEditing || descriptionEditing || action.isPending} />
                    {!acceptanceTask && <MulticaHeaderButton key={`multica:${task.id}`} target={{ type: 'mission', id: task.id }} disabledReason={missionExecutionDisabledReason(task, context, dirty || titleEditing || descriptionEditing || action.isPending)} />}
                    {action.isPending && dirty ? <span role="status" className="mission-detail-muted">正在保存…</span> : null}
                    <DetailHeaderActions
                        propertiesToggle={<RequirementPropertiesToggle />}
                numberCopy={task.missionNo ? { label: '复制任务编号', onClick: () => copyDetailNumber(task.missionNo!) } : undefined}
                        copy={{ onClick: copyLink, disabled: action.isPending }}
                        fullscreen={onToggleExpanded ? { expanded: Boolean(expanded), onToggle: onToggleExpanded } : undefined}
                        more={permission.delete ? {
                            label: '更多操作',
                            disabled: action.isPending,
                            items: [{ key: 'delete', label: '删除任务', icon: <img src={requirementActionDeleteIconUrl} alt="" className="size-5" aria-hidden />, disabled: action.isPending, onClick: () => setConfirmDelete(true) }],
                            contentProps: { classNames: {
                                content: 'z-[1600] w-52 min-w-52 rounded-[8px] border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-2 shadow-[0_8px_24px_var(--app-shadow-pop)]',
                                item: 'flex h-10 w-full items-center gap-2 rounded-[6px] px-2 py-0 text-left text-[14px] font-medium leading-5 text-[var(--color-text-text-primary,var(--app-text))] transition-colors hover:bg-[var(--color-cmpt-input)]',
                                icon: 'flex size-5 shrink-0 items-center justify-center',
                                label: 'min-w-0 flex-1',
                            } },
                        } : undefined}
                        close={{ label: '关闭任务', onClick: onClose, disabled: action.isPending || autoSaveWaiting || acceptanceBusy }}
                    />
                </div>
            </>
        );
        return <div className="mission-detail-form" ref={detailRef}>
            <TaskDetailLayout
                header={header}
                composerRef={setComposerContainer}
                composer={taskMockEnabled ? <>{replyId && <div>回复 {task.activity.find(item => item.id === replyId)?.authorName}<Button type="text" onClick={() => setReplyId(undefined)}>取消回复</Button></div>}<ActivityRichTextEditor value={comment} placeholder="输入评论，@ 提及人员" maxCharacters={1000} showCounter={false} disabled={action.isPending} fetchMentions={async keyword => options.users.filter(user => user.label.toLocaleLowerCase().includes(keyword.toLocaleLowerCase())).map(user => ({ id: user.value, username: user.label }))} onChange={payload => { setComment(payload.content); setMentionIds(payload.mentionedUserIds); }} /><div className="task-comment-footer"><span>{comment.length}/1000</span><Button disabled={action.isPending || !comment.trim()} onClick={() => run(async () => { await (await getTaskGateway()).comment(context, task.id, comment, mentionIds, replyId); setComment(''); setMentionIds([]); setReplyId(undefined); })}>发送</Button></div></> : null}
                sidebar={<TaskAttributeFields creatorAvatarUrl={systemCreator ? '/logo-favicon.png' : options.users.find(user => user.value === task.creatorId)?.avatarUrl ?? task.creatorAvatarUrl} createdAt={task.taskType === 'acceptance' ? acceptanceDate(task.createdAt) ?? undefined : task.createdAt} iterationEnabled={taskMetadata.iterationEnabled} onPeopleSearch={people.onSearch} peopleLoading={people.loading} peopleError={people.error} onPeopleRetry={people.retry} errors={dirty ? validation : {}} value={draft} onChange={update} options={options} disabled={!permission.edit || action.isPending || acceptanceBusy} creating={false} terminal={(task.status === 'completed' && !acceptanceTask) || task.status === 'canceled'} creatorName={systemCreator ? 'Codrive' : options.users.find(user => user.value === task.creatorId)?.label ?? task.creatorName ?? task.creatorId} />}
                error={error ? <div role="alert" className={`mission-detail-feedback${missingAcceptanceResult ? ' mission-detail-feedback-warning' : ''}`}>
                    <IconAlertCircle size={18} stroke={1.5} aria-hidden="true" />
                    <div className="mission-detail-feedback-copy">
                        <strong>{missingAcceptanceResult ? '请先选择验收结果' : '操作未完成'}</strong>
                        <span>{missingAcceptanceResult ? (task.acceptance?.canSubmitAcceptance ? '选择并保存验收结果后，才能将任务标记为已完成。' : '请由经办人选择并保存验收结果后，再将任务标记为已完成。') : error}</span>
                    </div>
                    <div className="mission-detail-feedback-actions">
                        {missingAcceptanceResult ? <Button size="xs" type="secondary" onClick={() => {
                            const results = detailRef.current?.querySelector<HTMLElement>('[role="radiogroup"][aria-label="验收结果"]');
                            results?.scrollIntoView?.({ block: 'center' });
                            (results?.querySelector<HTMLInputElement>('input:not(:disabled)') ?? results)?.focus({ preventScroll: true });
                        }}>{task.acceptance?.canSubmitAcceptance ? '去选择' : '查看验收结果'}</Button> : <>
                            {dirty && autoSaveFailed && <Button size="xs" type="secondary" disabled={action.isPending} onClick={() => { setAutoSaveReady(true); setAutoSaveFailed(false); setError(''); }}>重试保存</Button>}
                            <Button size="xs" type="text" disabled={action.isPending} onClick={() => { setDraft(task); setDirty(false); setError(''); void refresh(); }}>重新加载最新任务</Button>
                        </>}
                    </div>
                </div> : null}
            >
                <TaskDescriptionPanel id={task.id} sourceRequirement={acceptanceTask && task.acceptance?.requirementId ? {id:task.acceptance.requirementId, taskTitle:task.title} : undefined} value={draft.description} disabled={!permission.edit || action.isPending} onEditingChange={setDescriptionEditing}
                    imageUpload={taskMockEnabled ? async file => (await getTaskGateway()).upload(context, file) : undefined}
                    onSave={async description => {
                        await action.mutateAsync(async () => {
                            const next = { ...draft, description };
                            const errors = validateTask(next);
                            if (Object.keys(errors).length) throw new Error(Object.values(errors)[0]);
                            const updated = await (await getTaskGateway()).update(context, task.id, baseVersion!, next);
                            setDraft(updated); setBaseVersion(updated.version); setDirty(false);
                        });
                    }}>
                    {taskMockEnabled ? files('input') : null}
                </TaskDescriptionPanel>

                {!acceptanceTask && <MulticaBindingPanel target={{ type: 'mission', id: task.id }} issueTitle={`[Codrive] ${task.missionNo || ''} ${task.title}`.trim()} />}
                <TaskDetailSection title="文档" collapsed={documentsCollapsed} onToggleCollapse={() => setDocumentsCollapsed(value => !value)} actions={<>{!taskMockEnabled && viewToggle}{canAddDocuments ? <>
                    <input ref={documentInputRef} type="file" accept={ARTIFACT_UPLOAD_ACCEPT} multiple hidden style={{ display: 'none' }} aria-label="选择任务文档" onChange={event => {
                        const selected = Array.from(event.target.files ?? []);
                        event.target.value = '';
                        if (!selected.length) return;
                        run(async () => {
                            try {
                                for (const file of selected) {
                                    if (taskMockEnabled) await upload(file, 'document');
                                    else await uploadMissionArtifact(task.id, file);
                                }
                            } finally {
                                if (!taskMockEnabled) await queryClient.invalidateQueries({ queryKey: ['mission-artifacts', task.id] });
                            }
                        });
                    }} />
                    <PopupMenu>
                        <PopupMenu.Trigger><button type="button" className="detail-section-action-button" aria-label="添加文档" title={action.isPending ? '正在上传...' : '添加文档'} disabled={action.isPending}>{action.isPending ? <InlineLoading /> : <IconPlus size={14} stroke={1.5} />}</button></PopupMenu.Trigger>
                        <PopupMenu.Content size="sm" align="end" classNames={{
                            content: "z-[1600] w-[220px] rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)] after:mt-2 after:block after:border-0 after:border-t after:border-solid after:border-[var(--color-line-divider-strong,#f2f3f4)] after:pt-4 after:pb-1 after:text-[12px] after:text-[var(--color-text-text-tertiary,#a0a3a7)] after:content-['资源挂在本任务上，由人手动添加']",
                            item: 'flex h-10 w-full items-center gap-3 rounded-[6px] px-2 text-left text-[14px] font-medium hover:bg-[var(--color-cmpt-input,#f5f6f7)]',
                        }} menu={[
                            { key: 'upload', label: '上传文档', icon: <IconFileText size={16} stroke={1.5} />, onClick: () => { setDocumentsCollapsed(false); setAddingDocument(false); documentInputRef.current?.click(); } },
                            { key: 'link', label: '添加链接', icon: <IconLink size={16} stroke={1.5} />, onClick: () => { setDocumentsCollapsed(false); setAddingDocument(true); } },
                        ]} />
                    </PopupMenu>
                </> : null}</>}>{documentsCollapsed ? null : taskMockEnabled ? files('document') : <MissionDocuments listView={listView} missionId={task.id} acceptance={acceptanceTask} editable={canAddDocuments && !acceptanceBusy} adding={addingDocument} onCloseLink={() => setAddingDocument(false)} />}</TaskDetailSection>
                {task.taskType === 'acceptance' && <MissionAcceptancePanel task={task} context={context} disabled={action.isPending || dirty} onBusyChange={setAcceptanceBusy} />}
                {taskMockEnabled ? <TaskDetailSection title="动态">
                    {!task.activity.length && <EmptyState label="暂无动态" />}
                    {task.activity.map(item => <article className={`task-activity task-activity-${item.kind}`} key={item.id} id={`task-comment-${item.id}`}><div className="task-activity-author"><Avatar size={16} src={options.users.find(user => user.value === item.authorId)?.avatarUrl || null} name={item.authorName}>{item.authorName.slice(0, 1)}</Avatar><strong>{item.authorName}</strong> <time>{new Date(item.createdAt).toLocaleString('zh-CN')}</time>{item.parentId && <span> 回复评论</span>}</div><ActivityContent content={{ raw: item.content }} mentionedUsers={options.users.map(user => ({ id: user.value, username: user.label }))} />{item.mentionIds.length > 0 && <p>{item.mentionIds.map(id => `@${options.users.find(user => user.value === id)?.label ?? id}`).join(' ')}</p>}{item.kind === 'comment' && <Button type="text" onClick={() => setReplyId(item.id)}>回复</Button>}</article>)}
                </TaskDetailSection> : <ActivityTimelinePanel initialCommentId={initialCommentId} initialParentCommentId={initialParentCommentId} dockComposer composerContainer={composerContainer} embedded objectType="mission" objectId={task.id} wrapperPadding={false} />}
            </TaskDetailLayout>
            <DangerConfirmDialog open={confirmDelete} onOpenChange={open => { setConfirmDelete(open); if (open || !deleteDenied.current) return; deleteDenied.current = false; setError(''); setAutoSaveFailed(false); }} title="删除任务" description="删除后无法恢复，确定删除该任务？" loading={action.isPending} zIndex={1100} onConfirm={() => run(async () => { try { await (await getTaskGateway()).remove(context, task.id, task.version); deletedTaskId.current = task.id; onClose(); } catch (error) { deleteDenied.current = true; throw error; } })} />
        </div>;
    }

    return <Form layout="vertical" className={MANAGEMENT_FORM_CLASS_NAME}>
        <div className={REQUIREMENT_CREATE_BODY_CLASS_NAME}>
        <TaskCreateLayout sidebar={<TaskCreateAttributes value={draft} onChange={update} options={options} disabled={!permission.edit || action.isPending || Boolean(createdId)} creatorName={context.userName} creatorAvatarUrl={options.users.find(user => user.value === context.userId)?.avatarUrl} errors={dirty ? validation : {}} peopleLoading={people.loading} peopleError={people.error} onPeopleSearch={people.onSearch} onPeopleRetry={people.retry} businessLineLabel={taskMetadata.businessLineLabel} businessLoading={taskMetadata.businessLoading} businessError={taskMetadata.businessError} onBusinessRetry={taskMetadata.retryBusiness} iterationLoading={taskMetadata.iterationLoading} iterationEnabled={taskMetadata.iterationEnabled} iterationError={taskMetadata.iterationError} onIterationRetry={taskMetadata.retryIterations} />}>
            <section className={REQUIREMENT_CREATE_LEFT_CLASS_NAME}><main className={`${REQUIREMENT_CREATE_LEFT_SCROLL_CLASS_NAME} flex flex-col gap-6 pr-6`}>
                <Form.Item label="任务名称" required className="!mb-0" validateStatus={dirty && validation.title ? 'error' : undefined} help={dirty ? validation.title : undefined}>
                    <CountedInput maxLength={100} aria-label="任务名称" placeholder="请输入任务名称" value={draft.title} disabled={!permission.edit || action.isPending || Boolean(createdId)} onChange={event => update({ ...draft, title: event.target.value })} />
                </Form.Item>
                <Form.Item label="任务描述" className="!mb-0">
                    <RichTextEditor key={editorKey} value={draft.description} onChange={description => update({ ...draft, description })} disabled={!permission.edit || action.isPending || Boolean(createdId)} minHeight={320} placeholder="请输入任务描述" imageUpload={taskMockEnabled ? async file => (await getTaskGateway()).upload(context, file) : undefined} />
                </Form.Item>
                {taskMockEnabled && files('input')}
            </main>
        {error && <div role="alert" className="task-error">{error}</div>}
        <footer className={REQUIREMENT_CREATE_FOOTER_CLASS_NAME}>
            <span className="task-footer-spacer" />
            <Button type="secondary" onClick={onClose} disabled={action.isPending}>取消</Button>
            {permission.edit && <Button disabled={action.isPending || createDependenciesBlocked || Object.keys(validateTask(draft)).length > 0} loading={action.isPending} onClick={save}>{createdId ? '重试附件上传' : '创建'}</Button>}
        </footer></section>

        </TaskCreateLayout>
        </div>
    </Form>;
}
