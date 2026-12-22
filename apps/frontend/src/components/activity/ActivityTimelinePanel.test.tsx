import { reportWorkbenchContextEvent } from '@/lib/analytics/workbench';
import { WORKBENCH_EVENTS } from '@/lib/analytics';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ButtonHTMLAttributes, ChangeEventHandler, ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ActivityTimelineItem } from '@/api/activityApi';
import { ActivityCommentThread } from './ActivityCommentThread';
import { ActivityTimelinePanel } from './ActivityTimelinePanel';
import taskProgressAgreeSolid from '@/assets/task-progress-agree-solid.svg';
import taskProgressDisagreeSolid from '@/assets/task-progress-disagree-solid.svg';
import { activityItemDomId } from './activityDeepLink';
import type { ActivityEditorPayload } from './activityEditorPayload';
import { createActivityMentionMarkdown } from './activityMentionMarkdown';
import { bugProgressFixture } from '@/views/workbench/board/bugProgressTestFixtures';

vi.mock('@/lib/analytics/workbench', () => ({ reportWorkbenchContextEvent: vi.fn() }));

const validPayload: ActivityEditorPayload = {
    content: '**有效内容**',
    contentFormat: 'markdown',
    mentionedUserIds: ['user-2'],
    attachments: [],
    limenMediaAttachments: [],
    plainTextLength: 4,
    isEmpty: false,
    isOverLimit: false,
    canSubmit: true,
};

const mocks = vi.hoisted(() => ({
    timelineItems: [] as ActivityTimelineItem[],
    mentionUsers: [
        { id: 'user-1', userKey: 'alice', username: 'Alice', roles: [], status: 'ACTIVE', createdAt: 0, updatedAt: 0 },
        { id: 'user-2', userKey: 'bob', username: 'Bob', roles: [], status: 'ACTIVE', createdAt: 0, updatedAt: 0 },
    ],
    queryOptions: vi.fn(),
    createComment: vi.fn(),
    createReply: vi.fn(),
    deleteComment: vi.fn(),
    deleteTopic: vi.fn(),
    deleteReply: vi.fn(),
    updateComment: vi.fn(),
    updateTopic: vi.fn(),
    updateReply: vi.fn(),
    resolveTopic: vi.fn(),
    showNotification: vi.fn(),
    composerPayload: null as ActivityEditorPayload | null,
    useAllUsersQuery: vi.fn(),
    mentionResults: vi.fn(),
    fetchNextTimelinePage: vi.fn(),
    timelineHasNextPage: false,
    timelineLoading: false,
    timelineIsFetchingNextPage: false,
    fetchActivityAttachmentDownloadURL: vi.fn(),
    refetchActivityReplies: vi.fn(),
    resolveArtifactFile: vi.fn(),
    taskProgressFeedback: vi.fn(),
    limenEnabled: false,
    limenSubmit: vi.fn(),
}));
vi.mock('@gate/gate-ui', async () => {
    const { forwardRef } = await import('react');
    return ({
    Avatar: ({ name }: { name?: string }) => <span>{name}</span>,
    Button: forwardRef<HTMLButtonElement, Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'type'> & { loading?: boolean; type?: string; htmlType?: 'button' | 'submit' | 'reset'; size?: string }>(({ children, loading, type, htmlType, size, ...props }, ref) => (
        <button {...props} ref={ref} type={htmlType ?? 'button'} data-button-type={type} data-button-size={size} disabled={props.disabled || loading}>{children}</button>
    )),
    Input: ({ value, onChange, placeholder }: { value?: string; onChange?: ChangeEventHandler<HTMLInputElement>; placeholder?: string }) => <input placeholder={placeholder} value={value} onChange={onChange} />,
    Checkbox: ({ checked, disabled, onChange, className }: { checked?: boolean; disabled?: boolean; onChange?: ChangeEventHandler<HTMLInputElement>; className?: string }) => (
        <input type="checkbox" checked={checked} disabled={disabled} onChange={onChange} className={className} />
    ),
    Empty: ({ label, img }: { label: string; img?: ReactNode }) => <div>{img}{label}</div>,
    Loading: () => <div>loading</div>,
    Skeleton: () => <div aria-hidden="true" />,
    Modal: Object.assign(
        ({ opened, title, children }: { opened: boolean; title?: ReactNode; children?: ReactNode }) => (
            opened ? <div role="dialog" aria-label={String(title)}>{children}</div> : null
        ),
        { Footer: ({ children }: { children?: ReactNode }) => <div>{children}</div>, Header: ({ children }: { children?: ReactNode }) => <div>{children}</div> },
    ),
    Switch: ({ checked, label, onChange }: { checked: boolean; label: string; onChange?: ChangeEventHandler<HTMLInputElement> }) => (
        <label>{label}<input type="checkbox" checked={checked} onChange={onChange} /></label>
    ),
    showNotification: mocks.showNotification,
    Tooltip: ({ children, label }: { children: ReactNode; label?: ReactNode }) => (
        <span data-tooltip={String(label ?? '')}>{children}</span>
    ),
});
});

vi.mock('@/ui', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@/ui')>();
    const PopupMenu = Object.assign(
        ({ children }: { children: ReactNode }) => <div>{children}</div>,
        {
            Trigger: ({ children }: { children: ReactNode }) => children,
            Content: ({ menu = [] }: { menu?: Array<{ key: string | number; label: ReactNode; onClick?: () => void }> }) => (
                <div>
                    {menu.map((item) => (
                        <button key={item.key} type="button" onClick={item.onClick}>{item.label}</button>
                    ))}
                </div>
            ),
        },
    );
    return {
        ...actual,
        PopupMenu,
        DangerConfirmDialog: ({
            description,
            open,
            title,
            onConfirm,
        }: {
            description: string;
            open: boolean;
            title: string;
            onConfirm: () => void;
        }) => (open ? <div role="dialog" aria-label={title}><p>{description}</p><button type="button" onClick={onConfirm}>确认删除</button></div> : null),
    };
});


vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: { user: { userId: string; username: string; avatarUrl: string } }) => unknown) => selector({ user: { userId: 'user-me', username: '当前用户', avatarUrl: '' } }),
}));

vi.mock('@tanstack/react-query', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@tanstack/react-query')>();
    return {
        ...actual,
        useQueryClient: () => ({
            refetchQueries: vi.fn().mockResolvedValue(undefined),
            getQueriesData: vi.fn().mockReturnValue([]),
        }),
    };
});

vi.mock('./activityAbeePersistSync', async (importOriginal) => {
    const actual = await importOriginal<typeof import('./activityAbeePersistSync')>();
    return {
        ...actual,
        waitForPersistedAbeeReplyVisible: vi.fn().mockResolvedValue(true),
    };
});

vi.mock('@/api/activityApi', () => ({
    useActivityTimelineInfiniteQuery: (input: { itemTypes?: string[] }) => {
        mocks.queryOptions(input);
        return ({
        data: mocks.timelineLoading ? undefined : {
            pages: [{
                items: mocks.timelineItems.filter((item) => !input.itemTypes || input.itemTypes.includes(item.itemType)),
                permissions: {
                    canView: true,
                    canComment: true,
                    canCreateTopic: true,
                    canReply: true,
                    canMention: true,
                    canViewSystemEvents: true,
                },
            }],
        },
        isLoading: mocks.timelineLoading,
        isError: false,
        hasNextPage: mocks.timelineHasNextPage,
        isFetchingNextPage: mocks.timelineIsFetchingNextPage,
        fetchNextPage: mocks.fetchNextTimelinePage,
    }); },
    fetchActivityAttachmentDownloadURL: mocks.fetchActivityAttachmentDownloadURL,
    fetchAllActivityTimeline: vi.fn().mockResolvedValue([]),
    fetchAllActivityReplies: vi.fn().mockResolvedValue([]),
    useCreateActivityCommentMutation: () => ({ mutateAsync: mocks.createComment, isPending: false }),
    useCreateActivityReplyMutation: () => ({ mutateAsync: mocks.createReply, isPending: false }),
    useDeleteActivityCommentMutation: () => ({ mutateAsync: mocks.deleteComment, isPending: false }),
    useDeleteActivityTopicMutation: () => ({ mutateAsync: mocks.deleteTopic, isPending: false }),
    useDeleteActivityReplyMutation: () => ({ mutateAsync: mocks.deleteReply, isPending: false }),
    useUpdateActivityCommentMutation: () => ({ mutateAsync: mocks.updateComment, isPending: false }),
    useUpdateActivityTopicMutation: () => ({ mutateAsync: mocks.updateTopic, isPending: false }),
    useUpdateActivityReplyMutation: () => ({ mutateAsync: mocks.updateReply, isPending: false }),
    useResolveActivityTopicMutation: () => ({ mutateAsync: mocks.resolveTopic, isPending: false, variables: undefined }),
    useTaskProgressFeedbackMutation: () => ({ mutateAsync: mocks.taskProgressFeedback, isPending: false }),
    useActivityRepliesInfiniteQuery: () => ({
        data: { pages: [] },
        isFetchingNextPage: false,
        hasNextPage: false,
        fetchNextPage: vi.fn(),
        refetch: mocks.refetchActivityReplies,
    }),
}));

vi.mock('@/api/requirementApi', () => ({
    useAllUsersQuery: mocks.useAllUsersQuery,
    useRequirementQuery: () => ({ data: undefined }),
}));

vi.mock('@/api/bugApi', () => ({
    useBugDetailQuery: () => ({ data: undefined }),
}));

vi.mock('@/api/spaceApi', () => ({
    useSpacesQuery: () => ({ data: { list: [] } }),
}));

vi.mock('@/store/selectedProjectSpaceId', () => ({
    readSelectedProjectSpaceId: () => '',
}));

vi.mock('react-router-dom', () => ({
    useLocation: () => ({ pathname: '/requirements/req-1', search: '' }),
    useParams: () => ({ id: 'req-1' }),
    useSearchParams: () => [new URLSearchParams(), vi.fn()],
}));

vi.mock('@/views/codrive-agent/LimenThreadStreamContext', () => ({
    LIMEN_ENTRY_ACTIVITY: 'activity',
    LimenThreadStreamProvider: ({ children }: { children: React.ReactNode }) => children,
    useOptionalSharedLimenThreadStream: () => null,
    useOptionalSharedLimenThreadStreamApi: () => mocks.limenEnabled ? {
        submit: mocks.limenSubmit,
        getMessages: () => [],
    } : null,
    useOptionalSharedLimenThreadStreamLive: () => null,
}));

vi.mock('@/views/codrive-agent/hooks/useCodriveAgentVisibility', () => ({
    useCodriveAgentVisibility: () => mocks.limenEnabled,
}));

vi.mock('@/views/codrive-agent/agentEntryPreference', () => ({
    useAgentEntryEnabledForCurrentClient: () => mocks.limenEnabled,
}));

vi.mock('@/views/codrive-agent/telemetry/agentTelemetry', () => ({
    trackAgentEvent: vi.fn(),
}));

vi.mock('@/hooks/useRequirementArtifactContent', () => ({
    useRequirementArtifactContent: () => ({
        resolveArtifactFile: mocks.resolveArtifactFile,
    }),
}));

vi.mock('@/components/ArtifactPreviewModal', () => ({
    ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX: 1100,
    ArtifactPreviewModal: ({
        body,
        fileName,
        loading,
        open,
    }: {
        body: string;
        fileName: string;
        loading?: boolean;
        open: boolean;
    }) => (open ? <div role="dialog" aria-label={`预览 ${fileName}`}>{loading ? '加载文件内容...' : body}</div> : null),
}));

vi.mock('./ActivityComposer', () => ({
    ActivityComposer: ({
        onSubmit,
        fetchMentions,
        value,
        editing,
        submitting,
    }: {
        onSubmit: (payload: ActivityEditorPayload) => Promise<void>;
        fetchMentions?: (query: string) => Promise<unknown[]>;
        value?: string;
        editing?: boolean;
        submitting?: boolean;
    }) => (
        <>
            <div aria-label="回复输入框" contentEditable suppressContentEditableWarning tabIndex={0} />
            {value ? <output aria-label="编辑器回填内容">{value}</output> : null}
            <button disabled={submitting} type="button" onClick={() => void onSubmit(mocks.composerPayload ?? validPayload)}>{editing ? '保存编辑' : '提交动态'}</button>
            <button type="button" onClick={() => void fetchMentions?.('alice').then(mocks.mentionResults)}>读取提及候选</button>
        </>
    ),
}));

vi.mock('./ActivityRichTextEditor', () => ({
    ActivityRichTextEditor: ({ onChange }: { onChange?: (payload: ActivityEditorPayload) => void }) => (
        <button type="button" onClick={() => onChange?.(validPayload)}>编辑动态内容</button>
    ),
}));

const commentItem: ActivityTimelineItem = {
    id: 'comment-1',
    objectType: 'bug',
    objectId: 'bug-1',
    itemType: 'comment',
    occurredAt: 1_700_000_000,
    createdAt: 1_700_000_000,
    permissions: { canReply: true, canEdit: true, canDelete: true },
    replyCount: 0,
    replyPreview: [],
    author: { id: 'user-1', type: 'user', name: '张三' },
    content: { format: 'markdown', raw: '**请确认**' },
};

const topicItem: ActivityTimelineItem = {
    ...commentItem,
    id: 'topic-1',
    itemType: 'topic',
    title: '待确认方案',
    status: 'open',
};

describe('ActivityTimelinePanel interactions', () => {
    beforeEach(() => {
        Object.defineProperty(Element.prototype, 'scrollIntoView', {
            configurable: true,
            writable: true,
            value: vi.fn(),
        });
        mocks.timelineItems = [commentItem, topicItem];
        mocks.createComment.mockReset().mockResolvedValue({});
        mocks.createReply.mockReset().mockResolvedValue({ reply: { id: 'reply-new' } });
        mocks.deleteComment.mockReset().mockResolvedValue({});
        mocks.deleteReply.mockReset().mockResolvedValue({});
        mocks.resolveTopic.mockReset().mockResolvedValue({});
        mocks.showNotification.mockReset();
        mocks.composerPayload = null;
        mocks.useAllUsersQuery.mockReset().mockReturnValue({ data: mocks.mentionUsers });
        mocks.mentionResults.mockReset();
        mocks.fetchNextTimelinePage.mockReset().mockResolvedValue({});
        mocks.timelineHasNextPage = false;
        mocks.timelineLoading = false;
        mocks.timelineIsFetchingNextPage = false;
        mocks.fetchActivityAttachmentDownloadURL.mockReset().mockResolvedValue({ url: 'https://download.example/file' });
        mocks.refetchActivityReplies.mockReset().mockResolvedValue(undefined);
        mocks.resolveArtifactFile.mockReset().mockResolvedValue({
            fileName: '动态区能力升级.md',
            body: '# 动态区能力升级',
            format: 'markdown',
            mimeType: 'text/markdown',
        });
        mocks.deleteTopic.mockReset().mockResolvedValue({});
        mocks.updateComment.mockReset().mockResolvedValue({});
        mocks.updateTopic.mockReset().mockResolvedValue({});
        mocks.updateReply.mockReset().mockResolvedValue({});
        mocks.taskProgressFeedback.mockReset().mockResolvedValue({});
        mocks.limenEnabled = false;
        mocks.limenSubmit.mockReset();
    });

    afterEach(() => {
        cleanup();
        vi.unstubAllGlobals();
    });

    it('renders requirement review events in server order with clickable task numbers and no edit actions', () => {
        const title = '【产品验收复核】需求';
        const verbs = ['产品验收复核任务 MIS-0123 已完成', '将验收结果从「通过」变更为「条件通过」（任务 MIS-0123）', '确认验收结果为「通过」（任务 MIS-0123）', '创建了产品验收复核任务 【产品验收复核】需求 · MIS-0123（经办人 Sara）'];
        const kinds = ['task_completed', 'result_changed', 'result_confirmed', 'task_created'];
        mocks.timelineItems = kinds.map((kind, index) => ({id: `review-${index}`, objectType: 'requirement', objectId: 'req-1', itemType: 'system_event', eventType: `product_acceptance.${kind}`,
            occurredAt: 1_700_000_000 - index, createdAt: 1_700_000_000 - index,
            actor: {id: 'system', type: 'system', name: '系统'}, permissions: {canReply: false, canEdit: false, canDelete: false},
            detailTarget: {targetType: 'relation', objectType: 'mission', objectId: 'review-task', spaceId: 'review-space', missionNo: 'MIS-0123', title},
            detail: {sentence: {template: 'action', verb: verbs[index]}},
        }));
        const {container} = render(<ActivityTimelinePanel objectType="requirement" objectId="req-1" />);
        const links = screen.getAllByRole('link', {name: `${title} · MIS-0123`});
        expect(links).toHaveLength(4);
        links.forEach((link, index) => { expect(link.getAttribute('href')).toBe('/project-space/tasks?spaceId=review-space&independentTask=review-task'); expect(link.closest('.activity-event__fragment')?.textContent).toBe(kinds[index] === 'task_created' ? verbs[index] : verbs[index].replace('MIS-0123', `${title} · MIS-0123`)); });
        expect(container.querySelectorAll('.activity-event__row')).toHaveLength(4);
        expect(screen.queryByRole('button', {name: /编辑|删除|回复评论/})).toBeNull();
    });

    it('opens replies on demand and retains drafts when closed or switching recipients', async () => {
        mocks.timelineItems = [{ ...commentItem, replyCount: 1, replyPreview: [{
            id: 'reply-draft', parentItemId: commentItem.id, parentItemType: 'comment',
            objectType: 'bug', objectId: 'bug-1', author: { id: 'bob', type: 'user', name: 'Bob' },
            content: { format: 'markdown', raw: '请确认接口' }, createdAt: 1_700_000_000, updatedAt: 1_700_000_000,
            permissions: { canReply: true, canEdit: false, canDelete: false },
        }] }];
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        const thread = document.getElementById(activityItemDomId(commentItem.id))!;
        expect(within(thread).queryByLabelText('回复输入框')).toBeNull();
        fireEvent.click(within(thread).getByRole('button', { name: '回复评论' }));
        const rootInput = within(thread).getByLabelText('回复输入框');
        rootInput.textContent = '保留根评论草稿';
        fireEvent.keyDown(rootInput, { key: 'Escape' });
        expect(rootInput.closest('[hidden]')).not.toBeNull();
        if (within(thread).queryByRole('button', { name: /条回复/ })) fireEvent.click(within(thread).getByRole('button', { name: /条回复/ }));
        fireEvent.click(within(thread).getByRole('button', { name: '回复Bob' }));
        expect(within(thread).getByText('正在回复 Bob')).toBeTruthy();
        const activeComposer = thread.querySelector('[data-reply-composer]:not([hidden])')!;
        const replyInput = within(activeComposer as HTMLElement).getByLabelText('回复输入框');
        replyInput.textContent = '保留回复草稿';
        fireEvent.click(within(thread).getByRole('button', { name: '回复评论' }));
        expect(rootInput.textContent).toBe('保留根评论草稿');
        expect(rootInput.closest('[hidden]')).toBeNull();
        expect(replyInput.closest('[hidden]')).not.toBeNull();
        fireEvent.click(within(thread).getByRole('button', { name: '回复Bob' }));
        expect(replyInput.textContent).toBe('保留回复草稿');
        fireEvent.keyDown(replyInput, { key: 'Escape', isComposing: true });
        expect(replyInput.closest('[hidden]')).toBeNull();
    });

    it.each(['requirement', 'task', 'bug', 'project'] as const)('uses the shared rail in %s details and obeys revoked reply permission', (objectType) => {
        mocks.timelineItems = [{ ...commentItem, objectType }];
        const { container, rerender } = render(<ActivityTimelinePanel objectType={objectType} objectId="object-1" />);
        expect(container.querySelectorAll('.activity-timeline__marker')).toHaveLength(1);
        fireEvent.click(screen.getByRole('button', { name: '回复评论' }));
        const draft = container.querySelector('[data-reply-composer]')!;
        expect(draft.hasAttribute('hidden')).toBe(false);
        mocks.timelineItems = [{ ...commentItem, objectType, permissions: { canReply: false, canEdit: false, canDelete: false } }];
        rerender(<ActivityTimelinePanel objectType={objectType} objectId="object-1" />);
        expect(draft.hasAttribute('hidden')).toBe(true);
        expect(screen.queryByRole('button', { name: '回复评论' })).toBeNull();
        expect(screen.queryByRole('button', { name: '更多操作' })).toBeNull();
    });

    it('keeps project progress health and manager-only editing in the shared comment layout', () => {
        mocks.timelineItems = [{ ...topicItem, objectType: 'project', subType: 'progress', detail: { riskType: 'normal' } }];
        const { rerender } = render(<ActivityTimelinePanel objectType="project" objectId="project-1" canManageProjectProgress={false} />);
        expect(screen.getByText('发布了项目进展')).toBeTruthy();
        expect(screen.getByRole('button', { name: '回复评论' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '更多操作' })).toBeNull();
        rerender(<ActivityTimelinePanel objectType="project" objectId="project-1" canManageProjectProgress />);
        fireEvent.click(screen.getByText('编辑'));
        expect(screen.getByRole('button', { name: '保存编辑' })).toBeTruthy();
        expect(screen.getByText('删除')).toBeTruthy();
    });

    it('disables replies to busy Abee without blocking human replies and preserves implied mentions', async () => {
        const item: ActivityTimelineItem = { ...commentItem, replyCount: 1, replyPreview: [{
            id: 'reply-abee', parentItemId: commentItem.id, parentItemType: 'comment', objectType: 'bug', objectId: 'bug-1',
            author: { id: 'abee', type: 'system', name: 'Abee' }, content: { format: 'markdown', raw: '建议补充验收条件' },
            createdAt: 1_700_000_000, updatedAt: 1_700_000_000, permissions: { canReply: true, canEdit: false, canDelete: false },
        }] };
        const submit = vi.fn().mockResolvedValue('new-reply');
        const props = { item, replySubmitting: false, fetchMentions: async () => [], onSubmitReply: submit };
        const { rerender } = render(<ActivityCommentThread {...props} abeeBusy />);
        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
        expect((screen.getByRole('button', { name: '回复Abee' }) as HTMLButtonElement).disabled).toBe(true);
        expect((screen.getByRole('button', { name: '回复评论' }) as HTMLButtonElement).disabled).toBe(false);
        rerender(<ActivityCommentThread {...props} abeeBusy={false} />);
        fireEvent.click(screen.getByRole('button', { name: '回复Abee' }));
        fireEvent.click(screen.getByRole('button', { name: '提交动态' }));
        await waitFor(() => expect(submit).toHaveBeenCalledWith(
            expect.objectContaining({ mentionedUserIds: ['user-2', 'abee'] }),
            { itemType: 'reply', id: 'reply-abee' },
        ));
    });

    it('opens finalized requirement artifact preview from system event', async () => {
        mocks.timelineItems = [{
            id: 'event-1',
            objectType: 'requirement',
            objectId: 'req-1',
            itemType: 'system_event',
            occurredAt: 1_700_000_000,
            createdAt: 1_700_000_000,
            eventType: 'requirement_artifact_finalized',
            actionType: 'update',
            actor: { id: 'user-1', type: 'user', name: '张三' },
            detail: {
                sentence: { template: 'append', verb: '将需求开发(666)产物定稿为' },
                changes: [{
                    field: 'artifact',
                    label: '产物',
                    newValue: '动态区能力升级.md',
                    newDisplay: { type: 'text', raw: '动态区能力升级.md', display: '动态区能力升级.md' },
                }],
                detailTarget: { targetType: 'artifact', objectId: 'artifact-1' },
            },
            detailTarget: { targetType: 'artifact', objectId: 'artifact-1' },
        }];

        render(<ActivityTimelinePanel objectType="requirement" objectId="req-1" />);

        fireEvent.click(screen.getByRole('button', { name: '预览 动态区能力升级.md' }));

        await waitFor(() => {
            expect(mocks.resolveArtifactFile).toHaveBeenCalledWith(
                { artifactId: 'artifact-1', name: '动态区能力升级.md', fileName: '动态区能力升级.md' },
                { forceRefresh: true, preferRemoteContent: true },
            );
        });
        expect((await screen.findByRole('dialog', { name: '预览 动态区能力升级.md' })).textContent).toContain('# 动态区能力升级');
    });

    it('opens link finalized artifact directly from system event', async () => {
        const windowOpenSpy = vi.spyOn(window, 'open').mockImplementation(() => null);
        mocks.timelineItems = [{
            id: 'event-link-1',
            objectType: 'requirement',
            objectId: 'req-1',
            itemType: 'system_event',
            occurredAt: 1_700_000_100,
            createdAt: 1_700_000_100,
            eventType: 'requirement_artifact_finalized',
            actionType: 'update',
            actor: { id: 'user-1', type: 'user', name: '张三' },
            detail: {
                sentence: { template: 'append', verb: '将需求开发(666)产物定稿为' },
                changes: [{
                    field: 'artifact',
                    label: '产物',
                    newValue: '设计稿链接',
                    newDisplay: { type: 'text', raw: '设计稿链接', display: '设计稿链接' },
                }],
                detailTarget: { targetType: 'artifact', objectId: 'artifact-link-1', artifactKind: 'LINK', sourceUrl: 'https://example.com/design' },
            },
            detailTarget: { targetType: 'artifact', objectId: 'artifact-link-1', artifactKind: 'LINK', sourceUrl: 'https://example.com/design' },
        }];

        try {
            render(<ActivityTimelinePanel objectType="requirement" objectId="req-1" />);

            fireEvent.click(screen.getByRole('button', { name: '打开链接 设计稿链接' }));

            expect(mocks.resolveArtifactFile).not.toHaveBeenCalled();
            expect(windowOpenSpy).toHaveBeenCalledWith('https://example.com/design', '_blank', 'noopener,noreferrer');
        } finally {
            windowOpenSpy.mockRestore();
        }
    });

    it('renders uploaded timeline attachments as downloadable file cards', async () => {
        mocks.timelineItems = [{
            ...commentItem,
            attachments: [{
                id: 'attachment-1',
                fileName: '测试报告-信号机器人删除信号-20260908.html',
                fileSize: 12728,
                contentType: 'text/html',
                createdAt: 1_700_000_001,
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const list = screen.getByLabelText('动态附件');
        expect(list.textContent).toContain('测试报告-信号机器人删除信号-20260908.html');
        expect(list.textContent).toContain('12.43KB');
        expect(screen.queryByRole('link', { name: '下载附件 测试报告-信号机器人删除信号-20260908.html' })).toBeNull();
        const downloadButton = screen.getByRole('button', { name: '下载附件 测试报告-信号机器人删除信号-20260908.html' });
        fireEvent.click(downloadButton);
        await vi.waitFor(() => {
            expect(mocks.fetchActivityAttachmentDownloadURL).toHaveBeenCalledWith('attachment-1');
        });
    });

    it('puts exact time and timezone in the dynamic item time Tooltip', () => {
        mocks.timelineItems = [commentItem];

        const { container } = render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const tooltip = container.querySelector('[data-tooltip]');
        expect(tooltip?.getAttribute('data-tooltip')).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \(UTC[+-]\d{1,2}(?::\d{2})?\)$/);
        expect(tooltip?.textContent).not.toContain('UTC');
    });

    it('renders structured Abee progress and saves feedback for the current assignee', async () => {
        mocks.timelineItems = [{
            ...commentItem,
            id: 'abee-progress-1',
            objectType: 'task',
            objectId: 'task-1',
            content: { format: 'markdown', raw: 'raw projection must stay hidden' },
            origin: { type: 'task_progress_comment', refId: 'result-1' },
            taskProgress: {
                resultId: 'result-1',
                resultType: 'BLOCKED',
                urgency: 'RED',
                actionRequired: true,
                actionCode: 'RESOLVE_BLOCKER',
                actionText: '请先解除接口依赖',
                reasonText: '依赖方尚未确认交付时间',
                evidenceCommentIds: ['comment-1'],
                nextHandlerUserId: 'user-me',
                evaluatedAt: '2026-09-04T08:00:00Z',
                aiPluginStatus: 'SUCCEEDED',
                feedback: null,
            },
        }];

        render(<ActivityTimelinePanel objectType="task" objectId="task-1" taskAssigneeUserId="user-me" />);

        const progress = screen.getByTestId('task-progress-comment');
        expect(progress.textContent).toContain('需要行动-需立即处理');
        expect(progress.querySelector('dl')?.textContent).toContain('下一步处理人当前用户');
        expect(progress.querySelector('dl')?.textContent).toContain('待处理动作请先解除接口依赖');
        expect(progress.querySelector('dl')?.textContent).toContain('判断依据依赖方尚未确认交付时间');
        expect(progress.querySelector('dl')?.textContent).toContain('引用来源任务评论（1条）');
        expect(progress.querySelector('time')?.dateTime).toBe('2026-09-04T08:00:00Z');
        expect(screen.getByText('请先解除接口依赖')).toBeTruthy();
        expect(screen.queryByText('raw projection must stay hidden')).toBeNull();
        const feedbackGroup = screen.getByRole('group', { name: 'Abee建议是否准确？' });
        expect(feedbackGroup.closest('[data-task-progress-evaluated-at]')?.querySelector('time')).toBeTruthy();
        expect(feedbackGroup.closest('[data-task-progress-header]')).toBeNull();
        expect(progress.contains(feedbackGroup)).toBe(true);
        expect(screen.getByRole('button', { name: '准确' }).textContent).toBe('');
        expect(screen.getByRole('button', { name: '不准确' }).textContent).toBe('');
        for (const label of ['准确', '不准确']) {
            const button = screen.getByRole('button', { name: label });
            expect(button.closest('[data-tooltip]')?.getAttribute('data-tooltip')).toBe(label);
            expect(button.hasAttribute('title')).toBe(false);
        }
        let completeFeedback: (() => void) | undefined;
        mocks.taskProgressFeedback.mockImplementationOnce(() => new Promise<void>((resolve) => { completeFeedback = resolve; }));
        fireEvent.click(screen.getByRole('button', { name: '准确' }));
        expect(screen.getByRole('button', { name: '准确' }).className).toContain('var(--color-core-yellow-6)');
        expect(screen.getByRole('button', { name: '准确' }).querySelector('[aria-hidden]')?.getAttribute('style')).toContain(taskProgressAgreeSolid);
        expect((screen.getByRole('button', { name: '准确' }) as HTMLButtonElement).disabled).toBe(true);
        expect((screen.getByRole('button', { name: '不准确' }) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '不准确' }));
        expect(mocks.taskProgressFeedback).toHaveBeenCalledTimes(1);
        expect(reportWorkbenchContextEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.ABEE_FEEDBACK, expect.objectContaining({ feedback: 'up', entity_type: 'task' }));
        expect(vi.mocked(reportWorkbenchContextEvent).mock.calls.filter(([event]) => event === WORKBENCH_EVENTS.ABEE_FEEDBACK)).toHaveLength(1);
        completeFeedback?.();
        await waitFor(() => expect((screen.getByRole('button', { name: '准确' }) as HTMLButtonElement).disabled).toBe(false));
        await waitFor(() => {
            expect(mocks.taskProgressFeedback).toHaveBeenCalledWith({
                commentId: 'abee-progress-1',
                value: 'AGREE',
                objectType: 'task',
                objectId: 'task-1',
            });
        });
        fireEvent.click(screen.getByRole('button', { name: '不准确' }));
        await waitFor(() => expect(mocks.taskProgressFeedback).toHaveBeenLastCalledWith(expect.objectContaining({ value: 'DISAGREE' })));
        expect(screen.getByRole('button', { name: '不准确' }).className).toContain('var(--color-core-yellow-6)');
        expect(screen.getByRole('button', { name: '不准确' }).querySelector('[aria-hidden]')?.getAttribute('style')).toContain(taskProgressDisagreeSolid);
        expect(screen.getByRole('button', { name: '准确' }).className).toContain('var(--color-text-text-secondary)');
        fireEvent.click(screen.getByRole('button', { name: '不准确' }));
        await waitFor(() => expect(mocks.taskProgressFeedback).toHaveBeenLastCalledWith(expect.objectContaining({ value: null })));
        expect(screen.getByRole('button', { name: '不准确' }).className).toContain('var(--color-text-text-secondary)');
        expect(screen.getByRole('button', { name: '不准确' }).querySelector('[aria-hidden]')?.getAttribute('style')).toContain('task-progress-feedback.png');
        expect(vi.mocked(reportWorkbenchContextEvent).mock.calls.filter(([event]) => event === WORKBENCH_EVENTS.ABEE_FEEDBACK)).toHaveLength(2);
        mocks.taskProgressFeedback.mockRejectedValueOnce(new Error('反馈保存失败'));
        fireEvent.click(screen.getByRole('button', { name: '准确' }));
        await waitFor(() => expect(screen.getByRole('button', { name: '准确' }).getAttribute('aria-pressed')).toBe('false'));
        expect(screen.getByRole('button', { name: '准确' }).className).toContain('var(--color-text-text-secondary)');
        expect(screen.getByRole('button', { name: '准确' }).querySelector('[aria-hidden]')?.getAttribute('style')).toContain('task-progress-feedback.png');
    });

    it('renders Bug guidance for observers and permits feedback only for current executors', async () => {
        mocks.timelineItems = [{
            ...commentItem, id: 'bug-progress', objectType: 'bug', objectId: 'bug-1',
            origin: { type: 'bug_progress', refId: 'intent-1' }, bugProgress: { ...bugProgressFixture, feedback: null },
            content: { format: 'markdown', raw: 'raw Bug projection' }, mentionedUsers: [],
        }];
        const { rerender } = render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" bugAssigneeUserIds={['user-2']} />);
        const progress = screen.getByTestId('bug-progress-comment');
        expect(progress.textContent).toContain('当前用户、Bob');
        expect(progress.textContent).toContain('立即回归验证；确认已发布正式环境；记录验证版本；验证不通过时重新打开');
        expect(progress.textContent).not.toContain('@');
        expect(screen.queryByText('raw Bug projection')).toBeNull();
        expect(screen.queryByRole('button', { name: '准确' })).toBeNull();
        // Being listed in the old result never grants permission. A new live executor can provide feedback.
        rerender(<ActivityTimelinePanel objectType="bug" objectId="bug-1" bugAssigneeUserIds={['user-2', 'user-me']} />);
        fireEvent.click(screen.getByRole('button', { name: '准确' }));
        await waitFor(() => expect(mocks.taskProgressFeedback).toHaveBeenCalledWith({ commentId: 'bug-progress', objectType: 'bug', objectId: 'bug-1', value: 'AGREE' }));
        rerender(<ActivityTimelinePanel objectType="bug" objectId="bug-1" bugAssigneeUserIds={[]} />);
        expect(screen.queryByRole('button', { name: '准确' })).toBeNull();
        expect(screen.getByTestId('bug-progress-comment')).toBeTruthy();
    });

    it('uses the live task assignee for feedback and hides it after reassignment or deletion', () => {
        mocks.timelineItems = [{
            ...commentItem, id: 'abee-history', objectType: 'task', objectId: 'task-1',
            origin: { type: 'task_progress_daily', refId: 'result-history' },
            taskProgress: {
                resultId: 'result-history', resultType: 'ON_TRACK', urgency: 'GREEN', actionRequired: false,
                actionCode: 'WAIT', actionText: '按计划推进', reasonText: '排期正常', nextHandlerUserId: 'user-old',
                evidenceCommentIds: [], evaluatedAt: '2026-09-04T08:00:00Z', aiPluginStatus: 'SUCCEEDED', feedback: 'AGREE',
            },
        }];
        const { rerender } = render(<ActivityTimelinePanel objectType="task" objectId="task-1" taskAssigneeUserId="user-me" />);
        expect(screen.getByRole('button', { name: '准确' }).getAttribute('aria-pressed')).toBe('true');
        mocks.timelineItems = [{ ...mocks.timelineItems[0], taskProgress: { ...mocks.timelineItems[0].taskProgress!, nextHandlerUserId: 'user-me' } }];
        rerender(<ActivityTimelinePanel objectType="task" objectId="task-1" taskAssigneeUserId="user-new" />);
        expect(screen.queryByRole('group', { name: 'Abee建议是否准确？' })).toBeNull();
        rerender(<ActivityTimelinePanel objectType="task" objectId="task-1" />);
        expect(screen.queryByRole('button', { name: '准确' })).toBeNull();
        mocks.timelineItems = [{ ...mocks.timelineItems[0], deletedAt: 1_700_000_001 }];
        rerender(<ActivityTimelinePanel objectType="task" objectId="task-1" taskAssigneeUserId="user-me" />);
        expect(screen.queryByRole('group', { name: 'Abee建议是否准确？' })).toBeNull();
        expect(mocks.taskProgressFeedback).not.toHaveBeenCalled();
    });

    it.each([
        ['SCHEDULE_MISSING', 'YELLOW', true, '信息不完整'],
        ['ON_TRACK', 'GREEN', false, '暂不需要行动'],
    ] as const)('renders %s with resolved handler, unavailable evidence, and no feedback for another user', (resultType, urgency, actionRequired, label) => {
        mocks.timelineItems = [{ ...commentItem, deletedAt: 1_700_000_001 }, {
            ...commentItem, id: 'abee-progress-2', author: { id: 'abee', type: 'system', name: 'Abee' },
            origin: { type: 'task_progress_daily', refId: 'result-2' },
            content: { format: 'markdown', raw: '评论分析未完成，本次基于已有信息判断。' },
            taskProgress: {
                resultId: 'result-2', resultType, urgency, actionRequired, actionCode: 'WAIT', actionText: '行动建议',
                reasonText: '已有信息', evidenceCommentIds: ['comment-1'], nextHandlerUserId: 'user-2',
                evaluatedAt: '2026-09-04T08:00:00Z', aiPluginStatus: 'SUCCEEDED', feedback: null,
            },
        }];
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        const progress = screen.getByTestId('task-progress-comment');
        expect(progress.textContent).toContain(label);
        expect(progress.querySelector('dl')?.textContent).toContain('下一步处理人Bob');
        expect(progress.textContent).toContain('原依据暂不可查看');
        expect(progress.textContent).toContain('评论分析未完成，本次基于已有信息判断');
        expect(progress.getAttribute('aria-label')).toBe('每日任务检查');
        expect(screen.queryByRole('button', { name: '准确' })).toBeNull();
        expect(screen.queryByRole('button', { name: '不准确' })).toBeNull();
    });


    it('renders a rule result when the backend serializes an empty evidence slice as null', () => {
        mocks.timelineItems = [{
            ...commentItem, id: 'abee-no-evidence',
            taskProgress: {
                resultId: 'result-empty', resultType: 'ON_TRACK', urgency: 'GREEN', actionRequired: false,
                actionCode: 'WAIT', actionText: '按计划推进', reasonText: '排期正常', nextHandlerUserId: '',
                evidenceCommentIds: null as unknown as string[],
                evaluatedAt: '2026-09-04T08:00:00Z', aiPluginStatus: 'FAILED', feedback: null,
            },
        }];
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        expect(screen.getByTestId('task-progress-comment').textContent).toContain('下一步处理人—');
        expect(screen.getByText('任务排期与任务状态')).toBeTruthy();
        expect(screen.getByText('评论分析未完成，本次基于已有信息判断')).toBeTruthy();
    });

    it('loads the next page when the pagination sentinel enters view', () => {
        mocks.timelineHasNextPage = true;
        let callback: IntersectionObserverCallback | undefined;
        const observe = vi.fn();
        vi.stubGlobal('IntersectionObserver', class {
            constructor(nextCallback: IntersectionObserverCallback) {
                callback = nextCallback;
            }

            observe = observe;

            disconnect = vi.fn();

            root = null;

            rootMargin = '';

            thresholds = [];

            takeRecords = () => [];
        });

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(observe).toHaveBeenCalledOnce();
        callback?.([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
        expect(mocks.fetchNextTimelinePage).toHaveBeenCalledOnce();
    });
    it('uses every paginated active user as a filterable @ mention candidate', async () => {
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        fireEvent.click(screen.getAllByText('读取提及候选')[0]);

        await vi.waitFor(() => {
            expect(mocks.mentionResults).toHaveBeenCalledWith([{
                id: 'user-1',
                username: 'Alice',
                avatarUrl: undefined,
            }]);
        });
        expect(mocks.useAllUsersQuery).toHaveBeenCalledWith({ status: 'ACTIVE', pageSize: 100 });
    });
    it('posts replies through the parent item replies endpoint payload', async () => {

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        fireEvent.click(screen.getAllByRole('button', { name: '回复评论' })[0]);
        fireEvent.click(screen.getAllByRole('button', { name: '提交动态' })[0]);

        await waitFor(() => expect(mocks.createReply).toHaveBeenCalledWith({
            parentItemType: 'comment',
            itemId: 'comment-1',
            objectType: 'bug',
            objectId: 'bug-1',
            content: '**有效内容**',
            contentFormat: 'markdown',
            mentionedUserIds: ['user-2'],
            attachments: [],
        }));
        await waitFor(() => expect(mocks.showNotification).toHaveBeenCalledWith({ type: 'success', message: '回复成功' }));
    });

    it('shows a success notification after publishing a comment', async () => {
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const buttons = screen.getAllByText('提交动态');
        fireEvent.click(buttons[buttons.length - 1]!);

        await waitFor(() => expect(mocks.createComment).toHaveBeenCalled());
        await waitFor(() => expect(mocks.showNotification).toHaveBeenCalledWith({ type: 'success', message: '评论成功' }));
    });

    it('Limen 未就绪时只保存一次 @Abee 评论，不调用旧编排接口', async () => {
        mocks.composerPayload = { ...validPayload, mentionedUserIds: ['abee'] };
        const fetchSpy = vi.spyOn(globalThis, 'fetch');
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const buttons = screen.getAllByText('提交动态');
        fireEvent.click(buttons[buttons.length - 1]!);

        await waitFor(() => expect(mocks.createComment).toHaveBeenCalledTimes(1));
        expect(mocks.createComment).toHaveBeenCalledWith(expect.objectContaining({ mentionedUserIds: [] }));
        expect(reportWorkbenchContextEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.ABEE_COMMENT_SEND_RESULT, { entity_type: 'bug' });
        expect(vi.mocked(reportWorkbenchContextEvent).mock.calls.filter(([event]) => event === WORKBENCH_EVENTS.ABEE_COMMENT_SEND_RESULT)).toHaveLength(1);
        await waitFor(() => expect(mocks.showNotification).toHaveBeenCalledWith({
            type: 'error',
            message: '评论已发布，Abee 暂不可用，请稍后重试',
        }));
        expect(fetchSpy.mock.calls.some(([url]) => String(url).includes('/agent-orchestrator/'))).toBe(false);
    });

    it('Limen 未就绪时只保存一次 @Abee 回复，并明确告知未获得 Abee 回复', async () => {
        mocks.timelineItems = [commentItem];
        mocks.composerPayload = { ...validPayload, mentionedUserIds: ['abee'] };
        const fetchSpy = vi.spyOn(globalThis, 'fetch');
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const thread = document.getElementById(activityItemDomId(commentItem.id))!;
        fireEvent.click(within(thread).getByRole('button', { name: '回复评论' }));
        fireEvent.click(within(thread).getByText('提交动态'));

        await waitFor(() => expect(mocks.createReply).toHaveBeenCalledTimes(1));
        expect(mocks.createReply).toHaveBeenCalledWith(expect.objectContaining({ mentionedUserIds: [] }));
        await waitFor(() => expect(mocks.showNotification).toHaveBeenCalledWith({
            type: 'warning',
            message: '回复已发布，Abee 暂不可用，请稍后重试',
        }));
        expect(fetchSpy.mock.calls.some(([url]) => String(url).includes('/agent-orchestrator/'))).toBe(false);
    });

    it('Limen 提交失败时已发布的 @Abee 评论不重复保存', async () => {
        mocks.limenEnabled = true;
        mocks.limenSubmit.mockImplementation(() => { throw new Error('Limen unavailable'); });
        mocks.createComment.mockResolvedValue({ item: { id: 'comment-new' } });
        mocks.composerPayload = { ...validPayload, mentionedUserIds: ['abee'] };
        const fetchSpy = vi.spyOn(globalThis, 'fetch');
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const buttons = screen.getAllByText('提交动态');
        fireEvent.click(buttons[buttons.length - 1]!);

        await waitFor(() => expect(mocks.limenSubmit).toHaveBeenCalledTimes(1));
        expect(mocks.createComment).toHaveBeenCalledTimes(1);
        expect(mocks.showNotification).toHaveBeenCalledWith({
            type: 'error', message: '评论已发布，Abee 回复失败，请稍后重试',
        });
        expect(fetchSpy.mock.calls.some(([url]) => String(url).includes('/agent-orchestrator/'))).toBe(false);
    });

    it('Limen 提交失败时已发布的 @Abee 回复不重复保存', async () => {
        mocks.limenEnabled = true;
        mocks.limenSubmit.mockImplementation(() => { throw new Error('Limen unavailable'); });
        mocks.timelineItems = [commentItem];
        mocks.composerPayload = { ...validPayload, mentionedUserIds: ['abee'] };
        const fetchSpy = vi.spyOn(globalThis, 'fetch');
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const thread = document.getElementById(activityItemDomId(commentItem.id))!;
        fireEvent.click(within(thread).getByRole('button', { name: '回复评论' }));
        fireEvent.click(within(thread).getByText('提交动态'));

        await waitFor(() => expect(mocks.limenSubmit).toHaveBeenCalledTimes(1));
        expect(mocks.createReply).toHaveBeenCalledTimes(1);
        expect(mocks.showNotification).toHaveBeenCalledWith({
            type: 'error', message: '回复已发布，Abee 回复失败，请稍后重试',
        });
        expect(fetchSpy.mock.calls.some(([url]) => String(url).includes('/agent-orchestrator/'))).toBe(false);
    });

    it('does not render a create-topic action in the header', () => {
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.queryByText('发起话题')).toBeNull();
    });

    it('opts into a compact empty timeline without hiding the composer or changing the default empty state', () => {
        mocks.timelineItems = [];
        const { container, rerender } = render(<ActivityTimelinePanel embedded objectType="requirement" objectId="req-1" emptyVariant="compact" />);
        expect(screen.getByText('暂无动态')).toBeTruthy();
        expect(container.querySelector('img')).toBeNull();
        expect(screen.getByText('提交动态')).toBeTruthy();

        rerender(<ActivityTimelinePanel embedded objectType="requirement" objectId="req-1" />);
        // Shared EmptyState intentionally uses text-only presentation in both variants.
        expect(container.querySelector('img')).toBeNull();
        expect(screen.getByText('暂无动态')).toBeTruthy();
        expect(screen.getByText('提交动态')).toBeTruthy();
    });

    it('hides the participant chip when embedded in a detail section', () => {
        const { rerender } = render(<ActivityTimelinePanel objectType="requirement" objectId="req-1" />);
        expect(screen.getByLabelText('动态参与人')).toBeTruthy();

        rerender(<ActivityTimelinePanel embedded objectType="requirement" objectId="req-1" />);
        expect(screen.queryByLabelText('动态参与人')).toBeNull();
        expect(screen.getByRole('region', { name: '动态' })).toBeTruthy();
    });

    it('keeps wrapper padding enabled by default and removable for outer layouts', () => {
        const { rerender } = render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        let panel = screen.getByRole('region', { name: '动态' });
        expect(panel.className).toContain('px-5');
        expect(panel.className).toContain('pb-5');
        expect(panel.className).toContain('pt-4');

        rerender(<ActivityTimelinePanel objectType="bug" objectId="bug-1" wrapperPadding={false} />);
        panel = screen.getByRole('region', { name: '动态' });
        expect(panel.className).not.toContain('px-5');
        expect(panel.className).not.toContain('pb-5');
        expect(panel.className).not.toContain('pt-4');
        expect(panel.className).toContain('gap-4 overflow-auto');
    });

    it('portals the top-level composer into the dock container', () => {
        const dock = document.createElement('div');
        document.body.append(dock);

        render(
            <ActivityTimelinePanel
                composerContainer={dock}
                dockComposer
                embedded
                objectId="req-1"
                objectType="requirement"
            />,
        );

        expect(dock.textContent).toContain('提交动态');
        expect(screen.getByRole('region', { name: '动态' }).contains(dock.querySelector('button'))).toBe(false);

        dock.remove();
    });

    it('renders Markdown content without injecting raw HTML', () => {
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.getAllByText('请确认')).toHaveLength(2);
        expect(screen.getAllByText('请确认').every((element) => element.tagName === 'STRONG')).toBe(true);
    });

    it('does not enable raw HTML in Markdown bodies', () => {
        mocks.timelineItems = [{
            ...commentItem,
            content: { format: 'markdown', raw: '<img src="https://example.invalid/injected.png" alt="injected" />' },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(document.querySelector('img[alt="injected"]')).toBeNull();
    });

    it('preserves the language badge and copy action on fenced code blocks', () => {
        mocks.timelineItems = [{
            ...commentItem,
            content: { format: 'markdown', raw: '```ts\nconst total = 42;\n```' },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.getByText('typescript')).not.toBeNull();
        expect(screen.getByRole('button', { name: '复制代码' })).toBeTruthy();
        expect(screen.getByText('const total = 42;')).not.toBeNull();
    });

    it('keeps rendered task-list checkboxes read-only', () => {
        mocks.timelineItems = [{
            ...commentItem,
            content: { format: 'markdown', raw: '- [x] 任务完成\n- [ ] 待处理任务' },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const checkboxes = screen.getAllByRole('checkbox');
        expect(checkboxes).toHaveLength(2);
        expect((checkboxes[0] as HTMLInputElement).checked).toBe(true);
        expect((checkboxes[1] as HTMLInputElement).checked).toBe(false);
        expect((checkboxes[0] as HTMLInputElement).disabled).toBe(true);
        expect((checkboxes[1] as HTMLInputElement).disabled).toBe(true);
        expect(screen.getByText('任务完成')).not.toBeNull();
        expect(screen.getByText('待处理任务')).not.toBeNull();
    });

    it('renders collapsible details blocks with custom summary toggle', () => {
        mocks.timelineItems = [{
            ...commentItem,
            content: { format: 'markdown', raw: '<details open><summary>折叠标题</summary>折叠正文内容</details>' },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.getByText('折叠标题')).not.toBeNull();
        expect(screen.getByText('折叠正文内容')).not.toBeNull();
        expect(document.querySelector('details[open]')).not.toBeNull();
    });

    it('renders structured Markdown mention links as inert mention text', () => {
        mocks.timelineItems = [{
            ...commentItem,
            content: {
                format: 'markdown',
                raw: `请 ${createActivityMentionMarkdown('user-zhang', '张三')} 和 ${createActivityMentionMarkdown('user-li', '李四')} 确认`,
            },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const zhang = document.querySelector('[data-mention-user-id="user-zhang"]');
        const li = document.querySelector('[data-mention-user-id="user-li"]');
        expect(zhang?.tagName).toBe('SPAN');
        expect(zhang?.textContent).toContain('张三');
        expect(zhang?.textContent).toBe('@张三');
        expect(li?.textContent).toContain('李四');
        expect(zhang?.getAttribute('contenteditable')).toBe('false');
        expect(zhang?.className).toContain('text-[14px]');
        expect(zhang?.closest('a')).toBeNull();
        expect(li?.closest('a')).toBeNull();
    });

    it('highlights a mention of the current user', () => {
        mocks.timelineItems = [{
            ...commentItem,
            content: {
                format: 'markdown',
                raw: `请 ${createActivityMentionMarkdown('user-me', '当前用户')} 确认`,
            },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        const selfMention = document.querySelector('[data-mention-user-id="user-me"]');
        expect(selfMention?.getAttribute('data-mention-self')).toBe('true');
        expect(selfMention?.textContent).toContain('当前用户');
        expect(selfMention?.textContent).toBe('@当前用户');
        expect(selfMention?.getAttribute('aria-label')).toContain('提及你');
    });

    it('uses the link-blue opacity treatment for a deep-linked comment highlight', () => {
        mocks.timelineItems = [commentItem];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" initialCommentId={commentItem.id} />);

        const highlightedComment = document.getElementById(activityItemDomId(commentItem.id));
        expect(highlightedComment?.style.backgroundColor).toContain('4%');
        expect(highlightedComment?.style.borderColor).toContain('20%');
        expect(highlightedComment?.style.backgroundColor).toContain('--color-link-default');
    });

    it.each([
        ['RED', '--color-text-text-error'],
        ['YELLOW', '--color-text-text-warning'],
    ] as const)('uses the %s urgency tone only when locating an Abee progress comment', (urgency, colorToken) => {
        const ordinaryComment: ActivityTimelineItem = {
            ...commentItem,
            id: 'ordinary-task-comment',
            objectType: 'task',
            objectId: 'task-1',
        };
        const progressComment: ActivityTimelineItem = {
            ...commentItem,
            id: 'abee-progress-highlight',
            objectType: 'task',
            objectId: 'task-1',
            origin: { type: 'task_progress_comment', refId: 'result-1' },
            taskProgress: {
                resultId: 'result-1',
                resultType: 'BLOCKED',
                urgency,
                nextHandlerUserId: 'user-me',
                actionRequired: true,
                actionCode: 'RESOLVE_BLOCKER',
                actionText: '处理阻塞',
                reasonText: '存在阻塞',
                evidenceCommentIds: [],
                evaluatedAt: '2026-09-04T08:00:00Z',
                aiPluginStatus: 'SUCCEEDED',
                feedback: null,
            },
        };
        mocks.timelineItems = [ordinaryComment, progressComment];

        const { rerender } = render(<ActivityTimelinePanel objectType="task" objectId="task-1" />);

        const ordinaryElement = document.getElementById(activityItemDomId(ordinaryComment.id));
        const progressElement = document.getElementById(activityItemDomId(progressComment.id));
        expect(progressElement?.style.backgroundColor).toBe(ordinaryElement?.style.backgroundColor);
        expect(progressElement?.style.borderColor).toBe(ordinaryElement?.style.borderColor);
        const progressCard = progressElement?.querySelector<HTMLElement>('.activity-thread__card');
        expect(progressCard).toBeTruthy();
        expect(progressCard?.style.backgroundColor).toBe('');
        expect(progressCard?.style.borderColor).toBe('');

        rerender(<ActivityTimelinePanel objectType="task" objectId="task-1" initialCommentId={progressComment.id} />);
        expect(progressElement?.style.backgroundColor).toContain(colorToken);
        expect(progressElement?.style.backgroundColor).toContain('4%');
        expect(progressElement?.style.borderColor).toContain(colorToken);
        expect(progressElement?.style.borderColor).toContain('20%');
        expect(progressElement?.style.outline).toBe('');
        expect(progressCard?.style.backgroundColor).toContain(colorToken);
        expect(progressCard?.style.borderColor).toContain(colorToken);

        rerender(<ActivityTimelinePanel objectType="task" objectId="task-1" />);
        expect(progressElement?.style.backgroundColor).toBe(ordinaryElement?.style.backgroundColor);
        expect(progressElement?.style.borderColor).toBe(ordinaryElement?.style.borderColor);
        expect(progressCard?.style.backgroundColor).toBe('');
        expect(progressCard?.style.borderColor).toBe('');
    });

    it('does not relocate a deep-linked comment after the timeline refreshes', async () => {
        const scrollIntoView = Element.prototype.scrollIntoView as ReturnType<typeof vi.fn>;
        mocks.timelineItems = [commentItem];

        const { rerender } = render(
            <ActivityTimelinePanel objectType="bug" objectId="bug-1" initialCommentId={commentItem.id} />,
        );

        await waitFor(() => expect(scrollIntoView).toHaveBeenCalled());
        await new Promise((resolve) => window.setTimeout(resolve, 400));
        scrollIntoView.mockClear();

        mocks.timelineItems = [{ ...commentItem }];
        rerender(<ActivityTimelinePanel objectType="bug" objectId="bug-1" initialCommentId={commentItem.id} />);
        await new Promise((resolve) => window.setTimeout(resolve, 400));

        expect(scrollIntoView).not.toHaveBeenCalled();
    });

    it('locates a deep-linked reply through its parent comment', async () => {
        const scrollIntoView = vi.fn();
        Object.defineProperty(Element.prototype, 'scrollIntoView', {
            configurable: true,
            writable: true,
            value: scrollIntoView,
        });
        const reply = {
            id: 'reply-1',
            parentItemId: commentItem.id,
            parentItemType: 'comment' as const,
            objectType: 'bug' as const,
            objectId: 'bug-1',
            author: { id: 'user-2', type: 'user' as const, name: '李四' },
            content: { format: 'markdown' as const, raw: '请看这里' },
            createdAt: 1_700_000_100,
            updatedAt: 1_700_000_100,
            permissions: { canReply: true, canEdit: false, canDelete: false },
        };
        mocks.timelineItems = [{
            ...commentItem,
            replyCount: 1,
            replyPreview: [reply],
        }];

        render(
            <ActivityTimelinePanel
                objectType="bug"
                objectId="bug-1"
                initialCommentId={reply.id}
                initialParentCommentId={commentItem.id}
            />,
        );

        const replyElement = document.getElementById(activityItemDomId(reply.id));
        expect(replyElement?.style.backgroundColor).toContain('4%');
        expect(replyElement?.style.borderColor).toContain('20%');
        await waitFor(() => expect(scrollIntoView.mock.contexts).toContain(replyElement));
    });

    it('expands and collapses replies when a comment has more than the preview', async () => {
        mocks.timelineItems = [{
            ...commentItem,
            replyCount: 4,
            replyPreview: [{
                id: 'reply-1',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '跟帖' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
        expect(await screen.findByRole('button', { name: '收起回复' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: /条回复/ })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '收起回复' }));
        expect(screen.queryByRole('button', { name: '收起回复' })).toBeNull();
        expect(screen.getByRole('button', { name: /条回复/ })).toBeTruthy();
    });
    it('refetches replies when expanded thread still reports remaining replies without next page', async () => {
        mocks.timelineItems = [{
            ...commentItem,
            replyCount: 3,
            replyPreview: [{
                id: 'reply-1',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '跟帖' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));

        expect(mocks.refetchActivityReplies).toHaveBeenCalledTimes(1);
        expect(await screen.findByRole('button', { name: '收起回复' })).toBeTruthy();
    });
    it('expands a folded thread and scrolls to the new reply after replying', async () => {
        const scrollIntoView = vi.fn();
        const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
        HTMLElement.prototype.scrollIntoView = scrollIntoView;
        const replyElement = document.createElement('div');
        replyElement.id = activityItemDomId('reply-new');
        document.body.append(replyElement);
        mocks.timelineItems = [{
            ...commentItem,
            replyCount: 4,
            replyPreview: [{
                id: 'reply-1',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '跟帖' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        try {
            render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

            expect(screen.getByRole('button', { name: /条回复/ })).toBeTruthy();

            fireEvent.click(screen.getAllByRole('button', { name: '回复评论' })[0]);
        fireEvent.click(screen.getAllByRole('button', { name: '提交动态' })[0]);
            await vi.waitFor(() => expect(mocks.createReply).toHaveBeenCalled());

            await vi.waitFor(() => {
                expect(screen.getByRole('button', { name: '收起回复' })).toBeTruthy();
                expect(scrollIntoView).toHaveBeenCalledWith({ block: 'center', behavior: 'auto', inline: 'nearest' });
            }, { timeout: 2500 });
            expect(scrollIntoView.mock.contexts).toContain(replyElement);
            expect(screen.queryByRole('button', { name: /条回复/ })).toBeNull();
        } finally {
            replyElement.remove();
            HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
        }
    });
    it('does not show a collapse toggle after replying when the thread has no expandable replies', async () => {
        const scrollIntoView = vi.fn();
        const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
        HTMLElement.prototype.scrollIntoView = scrollIntoView;
        mocks.timelineItems = [{ ...topicItem }];

        try {
            render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

            expect(screen.queryByRole('button', { name: /条回复/ })).toBeNull();
            expect(screen.queryByRole('button', { name: '收起回复' })).toBeNull();

            fireEvent.click(screen.getAllByRole('button', { name: '回复评论' })[0]);
        fireEvent.click(screen.getAllByRole('button', { name: '提交动态' })[0]);
            await vi.waitFor(() => expect(mocks.createReply).toHaveBeenCalled());

            await vi.waitFor(() => {
                expect(mocks.createReply).toHaveBeenCalled();
            }, { timeout: 2500 });
            expect(scrollIntoView).not.toHaveBeenCalledWith({ block: 'center', behavior: 'auto', inline: 'nearest' });
            expect(screen.queryByRole('button', { name: '收起回复' })).toBeNull();
        } finally {
            HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
        }
    });

    it('deletes topic replies through the more-menu confirm dialog', async () => {
        mocks.timelineItems = [{
            ...topicItem,
            replyCount: 1,
            replyPreview: [{
                id: 'reply-topic-1',
                parentItemId: 'topic-1',
                parentItemType: 'topic',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '话题跟帖' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: true },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));

        fireEvent.click(screen.getByText('删除'));
        expect(screen.getByRole('dialog', { name: '删除回复' }).textContent).toContain('确定删除这条评论吗？');
        fireEvent.click(screen.getByText('确认删除'));

        await waitFor(() => expect(mocks.deleteReply).toHaveBeenCalledWith({
            id: 'reply-topic-1',
            objectType: 'bug',
            objectId: 'bug-1',
            parentItemType: 'topic',
            parentItemId: 'topic-1',
        }));
    });

    it('does not render reply actions or previews on system events', () => {
        mocks.timelineItems = [{
            id: 'evt-1',
            objectType: 'bug',
            objectId: 'bug-1',
            itemType: 'system_event',
            occurredAt: 1_700_000_000,
            createdAt: 1_700_000_000,
            permissions: { canReply: true, canEdit: false, canDelete: false },
            replyCount: 2,
            replyPreview: [{
                id: 'reply-legacy',
                parentItemId: 'evt-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '历史系统回复' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
            actor: { id: 'user-1', type: 'user', name: '张三' },
            summary: '创建了该需求',
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.getByText('创建了该需求')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '回复' })).toBeNull();
        expect(screen.queryByText('历史系统回复')).toBeNull();
        expect(screen.queryByText('还有 1 条回复')).toBeNull();
    });

    it('shows every repeated feedback rollback without expanding a group', () => {
        mocks.timelineItems = Array.from({ length: 3 }, (_, index): ActivityTimelineItem => ({
            id: `rollback-${index}`, objectType: 'feedback', objectId: 'feedback-1', itemType: 'system_event',
            eventType: 'feedback_rollback_node', actionType: 'rollback_node',
            occurredAt: 1_700_000_000_000 - index * 1000, createdAt: 1_700_000_000_000,
            actor: { id: 'user-1', type: 'user', name: '张三' }, summary: '从「受理中」回滚到「待受理」',
        }));
        render(<ActivityTimelinePanel objectType="feedback" objectId="feedback-1" />);
        expect(screen.getAllByText('从「受理中」回滚到「待受理」')).toHaveLength(3);
        expect(screen.queryByRole('button', { name: '展开 2 条' })).toBeNull();
    });

    it('keeps event ordering and places comments and system events on the same rail', () => {
        const makeSystemEvent = (id: string, summary: string): ActivityTimelineItem => ({
            id,
            objectType: 'bug',
            objectId: 'bug-1',
            itemType: 'system_event',
            occurredAt: 1_700_000_000,
            createdAt: 1_700_000_000,
            actor: { id: 'user-1', type: 'user', name: '张三' },
            summary,
            eventType: 'field_updated',
        });
        mocks.timelineItems = [
            makeSystemEvent('evt-1', '系统事件 1'),
            makeSystemEvent('evt-2', '系统事件 2'),
            makeSystemEvent('evt-3', '系统事件 3'),
            commentItem,
            topicItem,
            makeSystemEvent('evt-4', '系统事件 4'),
            makeSystemEvent('evt-5', '系统事件 5'),
            makeSystemEvent('evt-6', '系统事件 6'),
            makeSystemEvent('evt-7', '系统事件 7'),
            { ...commentItem, id: 'comment-2', content: { format: 'markdown', raw: '第二条评论' } },
        ];

        const { container } = render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.queryByText('系统事件 3')).toBeNull();
        expect(screen.queryByText('系统事件 7')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '展开 2 条' }));
        fireEvent.click(screen.getByRole('button', { name: '展开 3 条' }));
        const groups = container.querySelectorAll('[data-activity-timeline-group="system-events"]');
        expect(groups).toHaveLength(2);
        expect(groups[0].textContent).toContain('系统事件 1');
        expect(groups[0].textContent).toContain('系统事件 3');
        expect(groups[0].textContent).not.toContain('请确认');
        expect(groups[1].textContent).toContain('系统事件 4');
        expect(groups[1].textContent).toContain('系统事件 7');
        const articles = container.querySelectorAll('.activity-timeline__item');
        expect(articles).toHaveLength(10);
        expect([...articles].every((article) => article.querySelector('.activity-timeline__marker'))).toBe(true);
        expect(container.querySelector('.activity-timeline__entries')).toBeTruthy();
    });



    it('filters comments and changes through the paginated query and restores all records', () => {
        mocks.timelineItems = [commentItem, topicItem, {
            id: 'evt-filter', objectType: 'bug', objectId: 'bug-1', itemType: 'system_event',
            occurredAt: 1_700_000_000, createdAt: 1_700_000_000, summary: '独立变更记录',
        }];
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        const filters = within(screen.getByRole('group', { name: '动态筛选' }));
        fireEvent.click(filters.getByRole('button', { name: '评论' }));
        expect(mocks.queryOptions).toHaveBeenLastCalledWith(expect.objectContaining({ itemTypes: ['comment', 'topic'] }));
        expect(screen.queryByText('独立变更记录')).toBeNull();
        expect(document.getElementById(activityItemDomId(commentItem.id))).not.toBeNull();
        fireEvent.click(filters.getByRole('button', { name: '变更' }));
        expect(mocks.queryOptions).toHaveBeenLastCalledWith(expect.objectContaining({ itemTypes: ['system_event'] }));
        expect(screen.getByText('独立变更记录')).toBeTruthy();
        expect(document.getElementById(activityItemDomId(commentItem.id))).toBeNull();
        fireEvent.click(filters.getByRole('button', { name: '全部' }));
        expect(document.getElementById(activityItemDomId(commentItem.id))).not.toBeNull();
        expect(screen.getByText('独立变更记录')).toBeTruthy();
    });


    it('preserves the composer DOM and draft while a filter loads, without leaking permission to another object', () => {
        mocks.timelineItems = [];
        const { rerender } = render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        const editor = screen.getByLabelText('回复输入框');
        editor.textContent = '未提交草稿';
        mocks.timelineLoading = true;
        fireEvent.click(within(screen.getByRole('group', { name: '动态筛选' })).getByRole('button', { name: '评论' }));
        expect(screen.getByLabelText('回复输入框')).toBe(editor);
        expect(editor.textContent).toBe('未提交草稿');
        mocks.timelineLoading = false;
        rerender(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        expect(screen.getByLabelText('回复输入框')).toBe(editor);
        mocks.timelineLoading = true;
        rerender(<ActivityTimelinePanel objectType="bug" objectId="bug-2" />);
        expect(screen.queryByLabelText('回复输入框')).toBeNull();
    });

    it('does not collapse events of different types, actors or days', () => {
        const event: ActivityTimelineItem = {
            id: 'evt', objectType: 'bug', objectId: 'bug-1', itemType: 'system_event',
            occurredAt: 1_700_000_000, createdAt: 1_700_000_000, eventType: 'updated',
            actor: { id: 'a', type: 'user', name: 'Alice' }, summary: '变更',
        };
        mocks.timelineItems = [event, { ...event, id: 'evt2', eventType: 'created' },
            { ...event, id: 'evt3', actor: { id: 'b', type: 'user', name: 'Bob' } },
            { ...event, id: 'evt4', occurredAt: event.occurredAt + 86400 }];
        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        expect(screen.queryByRole('button', { name: /展开 \d+ 条/ })).toBeNull();
        expect(document.querySelectorAll('.activity-timeline__item')).toHaveLength(4);
    });

    it('does not render a mark-resolved action on topics', () => {
        mocks.timelineItems = [topicItem];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.getByText('待确认方案')).toBeTruthy();
        expect(screen.queryByText('标记解决')).toBeNull();
    });

    it('renders every card action only when that card grants permission', () => {
        mocks.timelineItems = [
            {
                ...commentItem,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            },
            {
                ...topicItem,
                replyCount: 1,
                replyPreview: [{
                    id: 'reply-topic-1',
                    parentItemId: 'topic-1',
                    parentItemType: 'topic',
                    objectType: 'bug',
                    objectId: 'bug-1',
                    author: { id: 'user-2', type: 'user', name: '李四' },
                    content: { format: 'markdown', raw: '话题跟帖' },
                    createdAt: 1_700_000_100,
                    updatedAt: 1_700_000_100,
                    permissions: { canReply: false, canEdit: false, canDelete: true },
                }],
            },
        ];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));

        expect(screen.getAllByRole('button', { name: '更多操作' })).toHaveLength(1);
        expect(screen.queryByRole('button', { name: '回复李四' })).toBeNull();
        expect(screen.queryByText('编辑')).toBeNull();
        expect(screen.getAllByText('删除')).toHaveLength(1);
    });

    it('does not render card actions when item permissions deny them', () => {
        mocks.timelineItems = [{
            ...commentItem,
            permissions: { canReply: false, canEdit: false, canDelete: false },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.queryByRole('button', { name: '更多操作' })).toBeNull();
        expect(screen.queryByText('提交动态')).toBeTruthy();
    });

    it('lets the first-level comment author edit and delete through the more-actions menu', async () => {
        mocks.timelineItems = [
            {
                ...commentItem,
                author: { id: 'user-me', type: 'user', name: '当前用户' },
                permissions: { canReply: true, canEdit: true, canDelete: true },
            },
            topicItem,
        ];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.getAllByRole('button', { name: '更多操作' })).toHaveLength(1);
        expect(screen.getByText('待确认方案')).toBeTruthy();
        expect(screen.getAllByRole('button', { name: '回复评论' })).toHaveLength(2);

        fireEvent.click(screen.getByText('编辑'));
        expect(screen.getByLabelText('编辑器回填内容').textContent).toBe('**请确认**');
        fireEvent.click(screen.getByRole('button', { name: '保存编辑' }));

        await waitFor(() => expect(mocks.updateComment).toHaveBeenCalledWith({
            id: 'comment-1',
            objectType: 'bug',
            objectId: 'bug-1',
            content: '**有效内容**',
            contentFormat: 'markdown',
            mentionedUserIds: ['user-2'],
            attachments: [],
        }));

        fireEvent.click(screen.getByText('删除'));
        expect(screen.getByRole('dialog', { name: '删除评论' }).textContent).toContain('确定删除这条评论吗？');
        fireEvent.click(screen.getByText('确认删除'));

        await waitFor(() => expect(mocks.deleteComment).toHaveBeenCalledWith({
            id: 'comment-1',
            objectType: 'bug',
            objectId: 'bug-1',
        }));
    });

    it('scrolls the reply composer into view when editing a lower comment', async () => {
        const scrollIntoView = vi.fn();
        const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
        HTMLElement.prototype.scrollIntoView = scrollIntoView;
        mocks.timelineItems = [{
            ...commentItem,
            author: { id: 'user-me', type: 'user', name: '当前用户' },
            permissions: { canReply: true, canEdit: true, canDelete: true },
        }];

        try {
            render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

            fireEvent.click(screen.getByText('编辑'));

            expect(screen.getByLabelText('编辑器回填内容').textContent).toBe('**请确认**');
            await waitFor(() => expect(scrollIntoView).toHaveBeenCalledWith({ block: 'center', behavior: 'smooth' }));
        } finally {
            HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
        }
    });

    it('scrolls and focuses the reply composer after choosing reply from a thread item', async () => {
        const scrollIntoView = vi.fn();
        const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
        HTMLElement.prototype.scrollIntoView = scrollIntoView;
        mocks.timelineItems = [{
            ...commentItem,
            permissions: { canReply: false, canEdit: false, canDelete: false },
            replyCount: 1,
            replyPreview: [{
                id: 'reply-1',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '原回复' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        try {
            render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

            expect(document.getElementById('activity-thread-reply-comment-1')).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
            fireEvent.click(screen.getByRole('button', { name: '回复李四' }));

            const replyRoot = await waitFor(() => {
                const root = document.getElementById('activity-thread-reply-comment-1');
                expect(root).not.toBeNull();
                return root as HTMLElement;
            });
            const replyInput = replyRoot.querySelector<HTMLElement>('[aria-label="回复输入框"]');
            expect(replyInput).not.toBeNull();
            await waitFor(() => expect(scrollIntoView).toHaveBeenCalledWith({ block: 'center', behavior: 'smooth' }));
            await waitFor(() => expect(document.activeElement).toBe(replyInput));
        } finally {
            HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
        }
    });

    it('scrolls and focuses the existing reply composer when selecting a nested reply target', async () => {
        const scrollIntoView = vi.fn();
        const originalScrollIntoView = HTMLElement.prototype.scrollIntoView;
        HTMLElement.prototype.scrollIntoView = scrollIntoView;
        mocks.timelineItems = [{
            ...commentItem,
            permissions: { canReply: true, canEdit: false, canDelete: false },
            replyCount: 1,
            replyPreview: [{
                id: 'reply-1',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '原回复' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        try {
            render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

            fireEvent.click(screen.getByRole('button', { name: '回复评论' }));
            let replyRoot = document.getElementById('activity-thread-reply-comment-1');
            expect(replyRoot).not.toBeNull();
            scrollIntoView.mockClear();
            fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
            fireEvent.click(screen.getByRole('button', { name: '回复李四' }));
            expect(document.querySelectorAll('#activity-thread-reply-comment-1')).toHaveLength(1);
            replyRoot = document.getElementById('activity-thread-reply-comment-1');

            const replyInput = replyRoot?.querySelector<HTMLElement>('[aria-label="回复输入框"]');
            expect(replyInput).not.toBeNull();
            await waitFor(() => expect(scrollIntoView).toHaveBeenCalledWith({ block: 'center', behavior: 'smooth' }));
            await waitFor(() => expect(document.activeElement).toBe(replyInput));
        } finally {
            HTMLElement.prototype.scrollIntoView = originalScrollIntoView;
        }
    });


    it('does not show a more-actions menu on first-level topics', () => {
        mocks.timelineItems = [{
            ...topicItem,
            author: { id: 'user-me', type: 'user', name: '当前用户' },
            permissions: { canReply: true, canEdit: true, canDelete: true },
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        expect(screen.getByText('待确认方案')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '更多操作' })).toBeNull();
        expect(screen.queryByText('编辑')).toBeNull();
        expect(screen.queryByText('删除')).toBeNull();
    });

    it('edits replies only through their canEdit action', async () => {
        mocks.timelineItems = [{
            ...commentItem,
            permissions: { canReply: true, canEdit: false, canDelete: false },
            replyCount: 1,
            replyPreview: [{
                id: 'reply-1',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '原回复' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: false, canEdit: true, canDelete: false },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));

        fireEvent.click(screen.getByText('编辑'));
        expect(screen.getByLabelText('编辑器回填内容').textContent).toBe('原回复');
        fireEvent.click(screen.getByRole('button', { name: '保存编辑' }));

        await waitFor(() => expect(mocks.updateReply).toHaveBeenCalledWith({
            id: 'reply-1',
            objectType: 'bug',
            objectId: 'bug-1',
            parentItemType: 'comment',
            parentItemId: 'comment-1',
            content: '**有效内容**',
            contentFormat: 'markdown',
            mentionedUserIds: ['user-2'],
            attachments: [],
            retainedAttachmentIds: undefined,
        }));
    });

    it('posts topic replies through the topic parent type', async () => {
        mocks.timelineItems = [topicItem];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        fireEvent.click(screen.getAllByRole('button', { name: '回复评论' })[0]);
        fireEvent.click(screen.getAllByRole('button', { name: '提交动态' })[0]);

        await waitFor(() => expect(mocks.createReply).toHaveBeenCalledWith({
            parentItemType: 'topic',
            itemId: 'topic-1',
            objectType: 'bug',
            objectId: 'bug-1',
            content: '**有效内容**',
            contentFormat: 'markdown',
            mentionedUserIds: ['user-2'],
            attachments: [],
        }));
        await waitFor(() => expect(mocks.showNotification).toHaveBeenCalledWith({ type: 'success', message: '回复成功' }));
    });

    it('posts a nested reply against the selected reply parent', async () => {
        mocks.timelineItems = [{
            ...topicItem,
            replyCount: 1,
            replyPreview: [{
                id: 'reply-b',
                parentItemId: 'topic-1',
                parentItemType: 'topic',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-b', type: 'user', name: '用户B' },
                content: { format: 'markdown', raw: 'B的回复' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
        fireEvent.click(screen.getByRole('button', { name: '回复用户B' }));
        fireEvent.click(screen.getAllByRole('button', { name: '提交动态' })[0]);

        await waitFor(() => expect(mocks.createReply).toHaveBeenCalledWith({
            parentItemType: 'reply',
            itemId: 'reply-b',
            objectType: 'bug',
            objectId: 'bug-1',
            content: '**有效内容**',
            contentFormat: 'markdown',
            mentionedUserIds: ['user-2'],
            attachments: [],
        }));
    });

    it('hides the root composer for a soft-deleted comment but reveals it for a nested reply', async () => {
        mocks.timelineItems = [{
            ...commentItem,
            content: { format: 'markdown', raw: '' },
            deletedAt: 1_700_000_200,
            permissions: { canReply: true, canEdit: false, canDelete: false },
            replyCount: 1,
            replyPreview: [{
                id: 'reply-1',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-2', type: 'user', name: '李四' },
                content: { format: 'markdown', raw: '跟帖' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        expect(screen.getByText('该评论已删除')).toBeTruthy();
        expect(screen.getByText('该评论已删除').closest('.activity-thread__card')).toBeNull();
        expect(document.getElementById('activity-thread-reply-comment-1')).toBeNull();

        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
        fireEvent.click(screen.getByRole('button', { name: '回复李四' }));
        await waitFor(() => expect(document.getElementById('activity-thread-reply-comment-1')).not.toBeNull());
    });

    it('renders a deleted comment without an empty card or action row', () => {
        mocks.timelineItems = [{
            ...commentItem,
            deletedAt: 1_700_000_200,
            permissions: { canReply: true, canEdit: true, canDelete: true },
            replyCount: 0,
            replyPreview: [],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        const post = screen.getByText('该评论已删除').closest('.activity-thread__post');
        expect(post?.querySelector('.activity-thread__card')).toBeNull();
        expect(post?.querySelector('.activity-thread__footer')).toBeNull();
        expect(screen.queryByRole('button', { name: '回复评论' })).toBeNull();
        expect(screen.queryByRole('button', { name: '更多操作' })).toBeNull();
    });

    it('keeps a soft-deleted reply visible as a placeholder', () => {
        mocks.timelineItems = [{
            ...topicItem,
            replyCount: 1,
            replyPreview: [{
                id: 'reply-deleted',
                parentItemId: 'topic-1',
                parentItemType: 'topic',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-b', type: 'user', name: '用户B' },
                content: { format: 'markdown', raw: '' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                deletedAt: 1_700_000_200,
                replyTo: { id: 'reply-x', author: { id: 'user-x', type: 'user', name: '用户X' } },
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        expect(screen.getByText('此消息已删除')).toBeTruthy();
        expect(screen.queryByText('用户X')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
        expect(screen.getByRole('button', { name: '回复用户B' })).toBeTruthy();
    });

    it('renders reply-to-user in the author row per Figma 2315:291838', () => {
        mocks.timelineItems = [{
            ...topicItem,
            replyCount: 1,
            replyPreview: [{
                id: 'reply-c',
                parentItemId: 'topic-1',
                parentItemType: 'topic',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'user-c', type: 'user', name: 'Alan' },
                replyTo: { id: 'reply-b', author: { id: 'user-b', type: 'user', name: 'Xingchi' } },
                content: { format: 'markdown', raw: '跟帖内容' },
                createdAt: 1_700_000_100,
                updatedAt: 1_700_000_100,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
        }];

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);
        fireEvent.click(screen.getByRole('button', { name: /条回复/ }));
        const header = document.getElementById(activityItemDomId('reply-c'))?.querySelector('.activity-thread__header');
        expect(header?.textContent).toContain('Alan');
        expect(header?.textContent).toContain('回复');
        expect(header?.textContent).toContain('Xingchi');
        expect(screen.getByText('跟帖内容')).toBeTruthy();
    });
});

describe('ActivityTimelinePanel reply loading isolation', () => {
    it('passes loading only to the thread whose reply is being submitted', async () => {
        const pending = (() => {
            let resolve!: () => void;
            const promise = new Promise<void>((done) => { resolve = done; });
            return { promise, resolve };
        })();
        mocks.timelineItems = [commentItem, { ...topicItem, id: 'topic-2', title: '另一个话题' }];
        mocks.createReply.mockReset().mockReturnValue(pending.promise);

        render(<ActivityTimelinePanel objectType="bug" objectId="bug-1" />);

        screen.getAllByRole('button', { name: '回复评论' }).forEach((button) => fireEvent.click(button));
        const replySubmitButtons = [
            within(document.getElementById('activity-thread-reply-comment-1')!).getByRole('button', { name: '提交动态' }) as HTMLButtonElement,
            within(document.getElementById('activity-thread-reply-topic-2')!).getByRole('button', { name: '提交动态' }) as HTMLButtonElement,
        ];
        expect(replySubmitButtons[0]).toBeTruthy();
        expect(replySubmitButtons[1]).toBeTruthy();

        fireEvent.click(replySubmitButtons[0]);
        await waitFor(() => expect(replySubmitButtons[0].disabled).toBe(true));
        expect(replySubmitButtons[1].disabled).toBe(false);

        pending.resolve();
        await waitFor(() => expect(replySubmitButtons[0].disabled).toBe(false));
    });
});
