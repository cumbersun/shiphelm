import { showNotification } from '@gate/gate-ui';
import type { ApiRequestError } from '@/utils/request';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { FeedbackDetail } from '@/api/feedbackApi';
import { activityTimelineKey, type ActivityTimelineItem } from '@/api/activityApi';
import { FeedbackDetailPanel, FeedbackDetailSurface } from './FeedbackDetailPanel';
import type { RightDrawerProps } from '@/ui/RightDrawer';
import { ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import { readFeedbackWriteAttempt, rememberFeedbackWriteAttempt } from './feedbackWriteAttempt';

const m = vi.hoisted(() => ({ copy: vi.fn(), readHtml: vi.fn(), bugDetail: vi.fn(), enums: vi.fn(), save: vi.fn(), remove: vi.fn(), action: vi.fn(), detail: vi.fn(), link: vi.fn(), unlink: vi.fn(), bind: vi.fn(), unbind: vi.fn(), history: vi.fn(), download: vi.fn(), search: vi.fn(), createProps: vi.fn(), bugCreateProps: vi.fn(), drawerProps: vi.fn(), businessOptions: vi.fn(), businessTree: vi.fn() }));
vi.mock('@/utils/clipboard', () => ({ copyText: m.copy }));
vi.mock('@/api/feedbackApi', () => ({ saveFeedbackDraft: m.save, deleteFeedback: m.remove, executeFeedbackAction: m.action, fetchFeedbackDetail: m.detail, associateFeedback: m.link, dissociateFeedback: m.unlink, bindFeedbackAttachment: m.bind, unbindFeedbackAttachment: m.unbind, fetchFeedbackHistory: m.history, fetchFeedbackAttachmentDownloadURL: m.download }));
vi.mock('@/api/bugApi', () => ({ fetchBugDetail: m.bugDetail }));
vi.mock('@/api/enumApi', () => ({ useEnumsQuery: m.enums }));
vi.mock('@/api/queryPlatformApi', () => ({ searchQueryPlatform: m.search }));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: [{ id: 'user-1', username: '当前用户' }, { id: 'user-2', username: '测试同学' }] }, isPending: false, isError: false }), useAllUsersQuery: () => ({ data: [{ id: 'user-1', username: '当前用户', avatarUrl: '/creator.png' }, { id: 'user-2', username: '测试同学' }] }) }));
vi.mock('@/api/parentBusinessApi', async (importOriginal) => ({ ...await importOriginal<typeof import('@/api/parentBusinessApi')>(), useBusinessTreeQuery: () => ({ data: { list: m.businessTree() ?? [] } }), getSelectableBusinessTreeCascaderOptions: m.businessOptions }));
vi.mock('@/api/tagApi', () => ({ useVisibleTagsQuery: () => ({ data: [{ id: 'tag-1', name: '体验改善' }] }) }));
vi.mock('@/views/requirement-create/CreateRequirementPage', () => ({ CreateRequirementPage: (props: unknown) => { m.createProps(props); return <div>原完整新建需求模块</div>; } }));
vi.mock('@/views/project-space/bugs/BugCreateModal', () => ({ BugCreateModal: (props: unknown) => { m.bugCreateProps(props); return <div>原完整新建 Bug 模块</div>; } }));
vi.mock('@/components/activity/ActivityTimelinePanel', () => ({ ActivityTimelinePanel: ({ objectType, objectId }: { objectType: string; objectId: string }) => <div>{objectType}:{objectId} 动态</div> }));
vi.mock('@/components/rich-text-editor', async () => {
    const { forwardRef, useImperativeHandle, useRef } = await import('react');
    return { RichTextEditor: forwardRef(({ value, onChange, disabled, onBlur, status }: { value: string; onChange: (value: string) => void; disabled: boolean; onBlur?: () => void; status?: React.ReactNode }, ref) => {
        const latest = useRef(value); latest.current = value;
        useImperativeHandle(ref, () => ({ getHtmlAfterUploads: () => m.readHtml() ?? Promise.resolve(latest.current) }), []);
        return <div><textarea aria-label="富文本内容" value={value} disabled={disabled} onBlur={onBlur} onChange={(event) => onChange(event.target.value)} />{status}</div>;
    }) };
});
vi.mock('@/components/RichTextEditor', async () => {
    const { forwardRef, useImperativeHandle, useRef } = await import('react');
    return { RichTextEditor: forwardRef(({ value, onChange, disabled, onBlur, status }: { value: string; onChange: (value: string) => void; disabled: boolean; onBlur?: () => void; status?: React.ReactNode }, ref) => {
        const latest = useRef(value); latest.current = value;
        useImperativeHandle(ref, () => ({ getHtmlAfterUploads: () => m.readHtml() ?? Promise.resolve(latest.current) }), []);
        return <div><textarea aria-label="富文本内容" value={value} disabled={disabled} onBlur={onBlur} onChange={(event) => onChange(event.target.value)} />{status}</div>;
    }) };
});
vi.mock('@/components/RichTextHtmlPreview', () => ({ RichTextHtmlPreview: ({ html, onClick }: { html: string; onClick?: React.MouseEventHandler }) => <div onClick={onClick}>{html}</div> }));
vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: (props: RightDrawerProps) => { m.drawerProps(props); return props.open ? <div role="dialog" data-right-drawer-content data-node-id={props.dataNodeId}>{props.children as React.ReactNode}</div> : null; } }));

function issue(): Extract<FeedbackDetail, { feedbackType: 'issue' }> {
    return { id: 'feedback-1', feedbackNo: 'FB-1', feedbackType: 'issue', spaceId: 'space-1', title: '反馈标题', description: '反馈描述', businessId: null, userInfo: { uid: '123' },
        stage: 'processing', currentStep: 'issue_evaluation', isSuspended: false, suspendReason: null, resolution: null, version: 3, cycleNo: 1, nodeAttempt: 5,
        createdBy: 'user-1', updatedBy: 'user-1', createdAt: '', updatedAt: '', closedAt: null, participants: [], currentAssignees: [], links: [], attachments: [], blockedReasons: [],
        nodeData: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: '原根因' } }, nodeResults: {}, nodeResultValidity: {}, allowedActions: [{ code: 'submit_issue_evaluation', requiredFields: [] }],
        fieldRules: { 'issueEvaluation.engineeringConclusion': { visible: true, readOnly: false, required: true }, 'issueEvaluation.comment': { visible: true, readOnly: false, required: false } } };
}
function suggestion(): Extract<FeedbackDetail, { feedbackType: 'suggestion' }> { return { ...issue(), feedbackType: 'suggestion', currentStep: 'suggestion_evaluation', nodeData: { suggestionEvaluation: { conclusion: '有效建议', suggestionType: '交互优化' } }, nodeResults: {}, fieldRules: {}, allowedActions: [] }; }
function mount(detail: FeedbackDetail = issue(), client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
    return render(<QueryClientProvider client={client}><MemoryRouter><FeedbackDetailSurface initialDetail={detail} currentUserId="user-1" /></MemoryRouter></QueryClientProvider>);
}

describe('creator handoff requires an inline acceptor selection', () => {
    const pending = (kind: 'suggestion' | 'issue'): FeedbackDetail => ({ ...(kind === 'issue' ? issue() : suggestion()), stage: 'pending_acceptance', currentStep: 'acceptance', nodeData: {}, fieldRules: {}, participants: [], allowedActions: [{ code: 'accept', requiredFields: ['acceptorUserIds'] }] });
    it.each(['suggestion', 'issue'] as const)('requires the %s acceptor beside the field without a dialog or toast', (kind) => {
        const role = kind === 'suggestion' ? 'PD' : 'QC';
        mount(pending(kind));
        expect(screen.queryByText(`请选择${role}受理人`)).toBeNull();
        expect(screen.queryByRole('region', { name: '受理信息' })).toBeNull();
        expect(within(screen.getByRole('region', { name: '参与人员' })).getByRole('button', { name: `选择${role} 参与人` }).textContent).toContain('*');
        fireEvent.click(screen.getByRole('button', { name: /^受理$/ }));
        expect(within(screen.getByRole('region', { name: '参与人员' })).getByRole('alert').textContent).toBe(`请选择${role}受理人`);
        expect(within(screen.getByRole('region', { name: '节点人员与操作' })).getByText(`请选择${role}受理人`)).toBeTruthy();
        expect(m.action).not.toHaveBeenCalled();
        expect(showNotification).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
    });
    it('keeps the atomic handoff for an operator without participant-edit permission', async () => {
        m.action.mockResolvedValue({ operationId: 'handoff', detail: { ...issue(), version: 4, allowedActions: [], fieldRules: {} } });
        mount({ ...pending('issue'), permissions: { editBasics: false, manageParticipants: false } });
        fireEvent.click(screen.getByRole('button', { name: /^受理$/ }));
        fireEvent.click(screen.getByRole('button', { name: '选择QC 参与人' }));
        fireEvent.change(screen.getByRole('listbox', { name: 'QC 参与人' }), { target: { value: 'user-2' } });
        expect(screen.queryByText('请选择QC受理人')).toBeNull();
        const node = within(screen.getByRole('region', { name: '节点人员与操作' }));
        expect(node.getByRole('button', { name: '选择节点负责人' }).textContent).toBe('测试同学');
        expect(node.queryByText(/提单人/)).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /^受理$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledOnce());
        expect(m.action.mock.calls[0][1]).toEqual({ action: 'accept', expectedVersion: 3, fields: { acceptorUserIds: ['user-2'] } });
        expect(m.save).not.toHaveBeenCalled();
        await waitFor(() => expect(screen.queryByRole('button', { name: /^受理$/ })).toBeNull());
    });
    it('keeps server candidate validation inline and preserves the selection', async () => {
        m.action.mockRejectedValue(Object.assign(new Error('invalid candidate'), { status: 400, fieldErrors: { acceptorUserIds: '请选择有效的QC受理人' } }));
        mount(pending('issue'));
        fireEvent.click(screen.getByRole('button', { name: '选择QC 参与人' }));
        fireEvent.change(screen.getByRole('listbox', { name: 'QC 参与人' }), { target: { value: 'user-2' } });
        fireEvent.click(screen.getByRole('button', { name: /^受理$/ }));
        await waitFor(() => expect(screen.getAllByText('请选择有效的QC受理人')).toHaveLength(2));
        expect(showNotification).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog')).toBeNull();
        expect((screen.getByRole('listbox', { name: 'QC 参与人' }) as HTMLSelectElement).value).toBe('user-2');
    });
    it('shows resolved defaults and prevents a non-creator from handing off', () => {
        const detail = pending('suggestion');
        detail.createdBy = 'other'; detail.allowedActions = [];
        detail.participants = [{ id: 'pd', roleCode: 'PD', userId: 'user-2', name: '测试同学' }];
        mount(detail);
        // Read-only member rows render as plain rows instead of disabled triggers.
        expect(screen.queryByRole('button', { name: '选择PD 参与人' })).toBeNull();
        expect(screen.queryByRole('button', { name: /^受理$/ })).toBeNull();
    });
    it.each(['suggestion', 'issue'] as const)('submits the existing %s default without asking for another selection', async (kind) => {
        const detail = pending(kind), role = kind === 'suggestion' ? 'PD' : 'QC';
        detail.participants = [{ id: 'default', roleCode: role, userId: 'user-2', name: '测试同学' }];
        m.action.mockResolvedValue({ operationId: 'handoff', detail: { ...issue(), allowedActions: [] } });
        mount(detail);
        expect(within(screen.getByRole('region', { name: '参与人员' })).getByRole('img', { name: '测试同学' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: /^受理$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledOnce());
        expect(m.action.mock.calls[0][1]).toEqual({ action: 'accept', expectedVersion: 3, fields: { acceptorUserIds: ['user-2'] } });
        expect(showNotification).not.toHaveBeenCalled();
    });
    it('cancels a sidebar candidate edit with Escape without changing the handoff recipient', async () => {
        const detail = pending('issue');
        detail.participants = [{ id: 'default', roleCode: 'QC', userId: 'user-2', name: '测试同学' }];
        m.action.mockResolvedValue({ operationId: 'handoff', detail: { ...issue(), allowedActions: [] } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择QC 参与人' }));
        const picker = screen.getByRole('listbox', { name: 'QC 参与人' });
        fireEvent.change(picker, { target: { value: 'user-1' } });
        fireEvent.keyDown(picker, { key: 'Escape' });
        expect(screen.queryByRole('listbox', { name: 'QC 参与人' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /^受理$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledOnce());
        expect(m.action.mock.calls[0][1].fields.acceptorUserIds).toEqual(['user-2']);
        expect(m.save).not.toHaveBeenCalled();
    });
    it.each(['issue', 'suggestion'] as const)('saves the %s acceptor on the ticket and uses it across node views and handoff', async (kind) => {
        const role = kind === 'issue' ? 'QC' : 'PD';
        const ts = { id: 'ts', roleCode: 'TS', userId: 'user-1', name: '当前用户' };
        const oldAcceptor = { id: 'old', roleCode: role, userId: 'user-1', name: '当前用户' };
        const newAcceptor = { id: 'new', roleCode: role, userId: 'user-2', name: '测试同学' };
        const detail = { ...pending(kind), participants: [ts, oldAcceptor], permissions: { editBasics: true, manageParticipants: true } };
        const saved = { ...detail, version: 4, participants: [ts, newAcceptor] };
        m.save.mockResolvedValue({ operationId: 'save-participants', detail: saved });
        m.action.mockResolvedValue({ operationId: 'handoff', detail: {
            ...saved, version: 5, stage: 'processing', currentStep: kind === 'issue' ? 'issue_evaluation' : 'suggestion_evaluation',
            allowedActions: [], currentAssignees: [newAcceptor],
        } });
        const view = mount(detail);
        const stages = within(screen.getByRole('region', { name: '反馈处理阶段' }));
        const node = within(screen.getByRole('region', { name: '节点人员与操作' }));
        const people = within(screen.getByRole('region', { name: '参与人员' }));
        fireEvent.click(people.getByRole('button', { name: `选择${role} 参与人` }));
        const picker = screen.getByRole('listbox', { name: `${role} 参与人` });
        fireEvent.change(picker, { target: { value: 'user-2' } });
        expect(node.getByText('测试同学')).toBeTruthy();
        fireEvent.click(stages.getByRole('button', { name: '受理中' }));
        expect(node.getByText('测试同学')).toBeTruthy();
        // Model dismissal of the picker by an outside click on the progress bar.
        fireEvent.click(picker);
        await waitFor(() => expect(m.save).toHaveBeenCalledOnce());
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, participants: [{ roleCode: 'TS', userId: 'user-1' }, { roleCode: role, userId: 'user-2' }] });
        expect(m.action).not.toHaveBeenCalled();
        const savedField = await people.findByRole('button', { name: `选择${role} 参与人` });
        expect(within(savedField).getByRole('img', { name: '测试同学' })).toBeTruthy();
        expect(node.getByText('测试同学')).toBeTruthy();
        expect(node.queryByRole('button', { name: '选择节点负责人' })).toBeNull();
        fireEvent.click(stages.getByRole('button', { name: '确认中' }));
        expect(node.getByText('当前用户')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '返回当前节点' }));
        expect(node.getByText('测试同学')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: /^受理$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledOnce());
        expect(m.action.mock.calls[0][1]).toEqual({ action: 'accept', expectedVersion: 4 });
        await waitFor(() => expect(stages.getByRole('button', { name: '受理中' }).getAttribute('aria-current')).toBe('step'));
        expect(node.getByText('测试同学')).toBeTruthy();
        view.unmount();
        mount(saved);
        expect(within(screen.getByRole('region', { name: '节点人员与操作' })).getByText('测试同学')).toBeTruthy();
    });
});

it.each(['collaborationBusinessIds', 'clientTypes', 'tagIds'] as const)('keeps an automatically advanced issue visible when the API returns a null %s array', (field) => {
    const detail: FeedbackDetail = { ...issue(), stage: 'pending_confirmation', currentStep: 'ts_confirmation',
        attributes: { site: ['主站'], businessModule: '业务模块', collaborationBusinessIds: [], clientTypes: ['FE'], tagIds: ['其他'], [field]: null as unknown as string[] },
        nodeData: { confirmation: { completed: true, comment: 'TS 反馈' } }, allowedActions: [], fieldRules: {},
    };
    mount(detail);
    expect(screen.getByRole('region', { name: '反馈处理阶段' }).querySelector('[aria-current="step"]')?.textContent).toBe('确认中');
    expect(screen.getByText('协作业务线')).toBeTruthy();
    expect(screen.getByRole('region', { name: '用户信息' })).toBeTruthy();
});

it('cancels assessment cleanup without writing, then confirms one atomic update', async () => {
    const detail = { ...suggestion(), fieldRules: { 'suggestionEvaluation.conclusion': { visible: true, readOnly: false, required: true } }, links: [{ id: 'link-1', targetId: 'req-1', targetType: 'requirement' as const, source: 'existing' as const, canOpen: true, title: '原关联需求' }] };
    const changed = { ...detail, version: 4, links: [], nodeData: { suggestionEvaluation: { conclusion: '无效建议' } } } as FeedbackDetail;
    m.save.mockResolvedValue({ operationId: 'clear', detail: changed });
    mount(detail);
    const conclusion = screen.getByRole('combobox', { name: '建议评估 处理结论' });
    fireEvent.change(conclusion, { target: { value: '无效建议' } });
    expect(screen.getByText('确认解除关联')).toBeTruthy();
    expect(m.save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect((conclusion as HTMLSelectElement).value).toBe('有效建议');
    expect(screen.getByText('原关联需求')).toBeTruthy();
    fireEvent.change(conclusion, { target: { value: '无效建议' } });
    fireEvent.click(screen.getByRole('button', { name: '解除关联并切换' }));
    await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
    expect(m.save.mock.calls[0][1]).toMatchObject({ expectedVersion: 3, clearLinks: true, nodeData: { suggestionEvaluation: { conclusion: '无效建议' } } });
    await waitFor(() => expect(screen.queryByText('原关联需求')).toBeNull());
    expect(screen.queryByRole('combobox', { name: '建议评估 建议类型' })).toBeNull();
});

it('loads frozen historical values separately from the current form', async () => {
    m.history.mockResolvedValue({ items: [{ id: 'old-submission', moduleKey: 'suggestionEvaluation', submittedVersion: 2, submittedBy: 'old-pd', submittedAt: '2026-10-10T10:00:00Z', valid: false,
        snapshot: { data: { conclusion: '有效建议', suggestionType: '功能优化', reply: '当时的评估意见' }, attachmentIds: [], handlers: [{ userId: 'old-pd', name: '原处理人' }], participants: [], links: [{ id: 'old-link', number: 'REQ-8', title: '当时的需求名称', status: '当时进行中' }] } }], nextCursor: '' });
    mount(suggestion());
    expect(m.history).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '查看阶段历史' }));
    await screen.findByText('当时处理人：原处理人');
    expect(screen.getByText('REQ-8 当时的需求名称 · 当时进行中')).toBeTruthy();
    expect(screen.getByText('当时的评估意见')).toBeTruthy();
    expect(screen.getAllByRole('region', { name: '建议评估当前填写' })).toHaveLength(1);
    expect(m.save).not.toHaveBeenCalled();
});
it('shows the actual submitter once rather than every historical handler', async () => {
    m.history.mockResolvedValue({ items: [{ id: 'old', moduleKey: 'confirmation', submittedVersion: 2, submittedBy: 'actor', submittedAt: '2026-10-10T10:00:00Z', valid: false,
        snapshot: { data: { comment: '历史确认' }, attachmentIds: [],
            handlers: [{ userId: 'other', name: '其他处理人' }, { userId: 'actor', name: '实际操作人' }],
            participants: [{ userId: 'actor', name: '实际操作人', roleCode: 'TS' }, { userId: 'actor', name: '实际操作人', roleCode: 'TSCheck' }] } }], nextCursor: '' });
    mount(suggestion());
    fireEvent.click(screen.getByRole('button', { name: '查看阶段历史' }));
    await screen.findByText('当时处理人：实际操作人');
    expect(screen.queryByText(/当时处理人：.*其他处理人/)).toBeNull();
});
it('does not substitute another handler for an unrecorded submitter', async () => {
    m.history.mockResolvedValue({ items: [{ id: 'old', moduleKey: 'confirmation', submittedVersion: 2, submittedBy: 'former-user', submittedAt: '2026-10-10T10:00:00Z', valid: false,
        snapshot: { data: {}, attachmentIds: [], handlers: [{ userId: 'other', name: '其他处理人' }] } }], nextCursor: '' });
    mount(suggestion());
    fireEvent.click(screen.getByRole('button', { name: '查看阶段历史' }));
    await screen.findByText('当时处理人：former-user');
});

it('marks only the latest valid submission as current across stages and paginated history', async () => {
    const entry = (id: string, moduleKey: string, submittedVersion: number) => ({ id, moduleKey, submittedVersion, submittedBy: 'user-1', submittedAt: '2026-10-16T10:00:00Z', valid: true, snapshot: { data: {}, attachmentIds: [] } });
    m.history.mockImplementation(async (_id, input) => input.cursor ? { items: [entry('assessment', 'suggestionEvaluation', 12)], nextCursor: '' } : { items: [entry('review', 'review', 14), entry('confirmation', 'confirmation', 13)], nextCursor: 'older' });
    const detail: FeedbackDetail = { ...suggestion(), feedbackType: 'suggestion', stage: 'closed', currentStep: 'closed', version: 14, nodeData: {}, nodeResults: {}, nodeResultValidity: {
        suggestionEvaluation: { submissionId: 'assessment', submittedVersion: 12, cycleNo: 1, nodeAttempt: 4, valid: true },
        confirmation: { submissionId: 'confirmation', submittedVersion: 13, cycleNo: 1, nodeAttempt: 5, valid: true },
        review: { submissionId: 'review', submittedVersion: 14, cycleNo: 1, nodeAttempt: 6, valid: true },
    } };
    mount(detail);
    fireEvent.click(screen.getByRole('button', { name: '查看阶段历史' }));
    const history = within(screen.getByRole('region', { name: '阶段历史版本' }));
    await history.findByText(/版本 14 .*当前有效/);
    expect(history.getAllByText(/当前有效/)).toHaveLength(1);
    expect(history.getByText(/版本 13 .*历史记录/)).toBeTruthy();
    fireEvent.click(history.getByRole('button', { name: '加载更多历史' }));
    await history.findByText(/版本 12 .*历史记录/);
    expect(history.getAllByText(/当前有效/)).toHaveLength(1);
    expect(history.queryByRole('button', { name: '提交处理' })).toBeNull();
    expect(Object.values(detail.nodeResultValidity).every((value) => value?.valid)).toBe(true);
});

it('does not relabel an older stage current when the latest valid submission is outside loaded history', async () => {
    m.history.mockResolvedValue({ items: [{ id: 'older', moduleKey: 'suggestionEvaluation', submittedVersion: 12, submittedBy: 'user-1', submittedAt: '2026-10-16T10:00:00Z', valid: true, snapshot: { data: {}, attachmentIds: [] } }], nextCursor: '' });
    mount({ ...suggestion(), feedbackType: 'suggestion', nodeData: {}, nodeResults: {}, nodeResultValidity: {
        suggestionEvaluation: { submissionId: 'older', submittedVersion: 12, cycleNo: 1, nodeAttempt: 4, valid: true },
        review: { submissionId: 'latest', submittedVersion: 14, cycleNo: 1, nodeAttempt: 6, valid: true },
    } });
    fireEvent.click(screen.getByRole('button', { name: '查看阶段历史' }));
    const history = within(screen.getByRole('region', { name: '阶段历史版本' }));
    await history.findByText(/版本 12 .*历史记录/);
    expect(history.queryByText(/当前有效/)).toBeNull();
});

it('shows contiguous snapshot sequence while choosing current by immutable submission id', async () => {
    m.history.mockResolvedValue({ items: [
        { id: 'review', moduleKey: 'review', submittedVersion: 23, displayVersion: 3, submittedBy: 'user-1', submittedAt: '2026-10-16T10:00:00Z', valid: true, snapshot: { data: {}, attachmentIds: [] } },
        { id: 'confirmation', moduleKey: 'confirmation', submittedVersion: 17, displayVersion: 2, submittedBy: 'user-1', submittedAt: '2026-10-16T10:00:00Z', valid: true, snapshot: { data: {}, attachmentIds: [] } },
        { id: 'assessment', moduleKey: 'suggestionEvaluation', submittedVersion: 14, displayVersion: 1, submittedBy: 'user-1', submittedAt: '2026-10-16T10:00:00Z', valid: true, snapshot: { data: {}, attachmentIds: [] } },
    ], nextCursor: '' });
    mount({ ...suggestion(), feedbackType: 'suggestion', nodeData: {}, nodeResults: {}, nodeResultValidity: {
        review: { submissionId: 'review', submittedVersion: 23, cycleNo: 1, nodeAttempt: 6, valid: true },
        confirmation: { submissionId: 'confirmation', submittedVersion: 17, cycleNo: 1, nodeAttempt: 5, valid: true },
        suggestionEvaluation: { submissionId: 'assessment', submittedVersion: 14, cycleNo: 1, nodeAttempt: 4, valid: true },
    } });
    fireEvent.click(screen.getByRole('button', { name: '查看阶段历史' }));
    const history = within(screen.getByRole('region', { name: '阶段历史版本' }));
    await history.findByText(/版本 3 .*当前有效/);
    expect(history.getByText(/版本 2 .*历史记录/)).toBeTruthy();
    expect(history.getByText(/版本 1 .*历史记录/)).toBeTruthy();
    expect(history.queryByText(/版本 (23|17|14) /)).toBeNull();
    expect(history.getAllByText(/当前有效/)).toHaveLength(1);
});

beforeEach(() => { vi.mocked(showNotification).mockClear(); Object.values(m).forEach((fn) => fn.mockReset()); sessionStorage.clear(); localStorage.clear(); m.bugDetail.mockResolvedValue({ assignees: [] }); m.enums.mockReturnValue({ data: { issue_type: [{ cnValue: '交互问题' }], suggestion_type: [{ cnValue: '交互优化' }] } }); m.businessOptions.mockReturnValue([{ value: 'business-1', label: '交易业务' }, { value: 'business-2', label: '钱包业务' }]); m.history.mockResolvedValue({ items: [], nextCursor: '' }); m.search.mockResolvedValue({ entity: 'bug', items: [], pagination: { page: 1, pageSize: 30, total: 0, hasMore: false } }); });

it.each([
    ['loading', { data: undefined, isPending: true }],
    ['empty', { data: { suggestion_type: [] } }],
    ['failure', { data: undefined, isError: true }],
] as const)('selects and submits the PRD suggestion type when the dictionary is %s', async (_, dictionary) => {
    m.enums.mockReturnValue(dictionary);
    const detail = suggestion();
    detail.nodeData = { suggestionEvaluation: { conclusion: '有效建议', priority: 'P1', complexity: 'L1', reply: '回复' } };
    detail.allowedActions = [{ code: 'submit_processing', requiredFields: [] }];
    detail.fieldRules = { 'suggestionEvaluation.conclusion': { visible: true, readOnly: false, required: true } };
    m.action.mockImplementation(async (_id, input) => ({ operationId: 'submitted', detail: { ...detail, version: 4, nodeData: input.fields } }));
    mount(detail);
    const select = screen.getByRole('combobox', { name: '建议评估 建议类型' });
    expect(within(select).getAllByRole('option').map((item) => item.textContent).filter(Boolean)).toEqual(['请选择', '功能优化', '交互优化', '文案优化', '新增功能', '配置修改']);
    fireEvent.change(select, { target: { value: '新增功能' } });
    fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
    await waitFor(() => expect(m.action).toHaveBeenCalledWith(detail.id, expect.objectContaining({ action: 'submit_processing', fields: { suggestionEvaluation: { conclusion: '有效建议', priority: 'P1', complexity: 'L1', reply: '回复', suggestionType: '新增功能' } } }), expect.any(String)));
    expect(m.save).not.toHaveBeenCalled();
    expect((screen.getByRole('combobox', { name: '建议评估 建议类型' }) as HTMLSelectElement).value).toBe('新增功能');
});

it.each([
    ['loading', { data: undefined, isPending: true }],
    ['empty', { data: { issue_type: [] } }],
    ['failure', { data: undefined, isError: true }],
] as const)('selects and submits the PRD issue type when the dictionary is %s', async (_, dictionary) => {
    m.enums.mockReturnValue(dictionary);
    const base = issue();
    if (base.feedbackType !== 'issue') throw new Error('fixture');
    const detail: FeedbackDetail = { ...base, currentStep: 'issue_evaluation', nodeData: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: 'QC 回复' } }, allowedActions: [{ code: 'submit_issue_evaluation', requiredFields: [] }], fieldRules: { 'issueEvaluation.issueType': { visible: true, readOnly: false, required: true } } };
    m.action.mockImplementation(async (_id, input) => ({ operationId: 'submitted', detail: { ...detail, version: 4, nodeData: input.fields } }));
    mount(detail);
    const form = within(screen.getByRole('region', { name: 'QC 评估当前填写' }));
    const select = form.getByRole('combobox', { name: 'QC 评估 问题类型' });
    expect(within(select).getAllByRole('option')).toHaveLength(14);
    fireEvent.change(select, { target: { value: '兼容性问题' } });
    fireEvent.click(form.getByRole('button', { name: '关联 Bug' }));
    expect(screen.getByRole('dialog')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭关联 Bug' }));
    fireEvent.click(screen.getByRole('button', { name: '提交评估' }));
    await waitFor(() => expect(m.action).toHaveBeenCalledWith(detail.id, expect.objectContaining({ action: 'submit_issue_evaluation', fields: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: 'QC 回复', issueType: '兼容性问题' } } }), expect.any(String)));
    expect(m.save).not.toHaveBeenCalled();
});

it.each(['suggestion', 'issue'] as const)('hides legacy upgrade while keeping acceptance for %s', (kind) => {
    mount({ ...(kind === 'issue' ? issue() : suggestion()), stage: 'pending_acceptance', currentStep: 'acceptance', nodeData: {}, fieldRules: {}, allowedActions: [{ code: 'accept', requiredFields: [] }, { code: 'escalate', requiredFields: [] }] });
    expect(screen.getByRole('button', { name: /^受理$/ })).not.toBeNull();
    expect(screen.queryByRole('button', { name: /^升级$/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /^escalate$/ })).toBeNull();
    expect(m.action).not.toHaveBeenCalled();
});

it.each(['suggestion', 'issue'] as const)('never offers standalone draft saving at any editable %s stage', (kind) => {
    const steps: FeedbackDetail['currentStep'][] = kind === 'suggestion' ? ['acceptance', 'suggestion_evaluation', 'ts_confirmation', 'ts_review', 'closed'] : ['acceptance', 'issue_evaluation', 'issue_processing', 'ts_confirmation', 'ts_review', 'closed'];
    for (const currentStep of steps) {
        const stage: FeedbackDetail['stage'] = currentStep === 'acceptance' ? 'pending_acceptance' : currentStep === 'ts_confirmation' ? 'pending_confirmation' : currentStep === 'ts_review' ? 'pending_review' : currentStep === 'closed' ? 'closed' : 'processing';
        const detail = { ...(kind === 'suggestion' ? suggestion() : issue()), stage, currentStep, fieldRules: { 'suggestionEvaluation.reply': { visible: true, readOnly: false, required: true }, 'issueEvaluation.comment': { visible: true, readOnly: false, required: true }, 'issueProcessing.rootCause': { visible: true, readOnly: false, required: true }, 'confirmation.comment': { visible: true, readOnly: false, required: false }, 'review.timeliness': { visible: true, readOnly: false, required: true } } };
        const view = mount(detail);
        expect(screen.queryByRole('button', { name: '保存草稿' })).toBeNull();
        view.unmount();
    }
    expect(m.save).not.toHaveBeenCalled();
});

it.each(['bug', 'requirement'] as const)('shows an accessible loading state within the %s candidate list', (targetType) => {
    m.search.mockReturnValue(new Promise(() => undefined));
    mount(targetType === 'bug' ? issue() : suggestion());
    fireEvent.click(screen.getByRole('button', { name: targetType === 'bug' ? '关联 Bug' : '关联已有需求或新建需求' }));
    const label = targetType === 'bug' ? 'Bug' : '需求';
    const list = screen.getByLabelText(`可关联${label}列表`);
    expect(within(list).getByRole('status', { name: `正在加载${label}` })).toBeTruthy();
});

it.each(['suggestion', 'issue'] as const)('only offers description attachments throughout the %s workflow', (kind) => {
    const steps: FeedbackDetail['currentStep'][] = kind === 'suggestion' ? ['acceptance', 'suggestion_evaluation', 'ts_confirmation', 'ts_review', 'closed'] : ['acceptance', 'issue_evaluation', 'issue_processing', 'ts_confirmation', 'ts_review', 'closed'];
    for (const currentStep of steps) {
        const stage: FeedbackDetail['stage'] = currentStep === 'acceptance' ? 'pending_acceptance' : currentStep === 'ts_confirmation' ? 'pending_confirmation' : currentStep === 'ts_review' ? 'pending_review' : currentStep === 'closed' ? 'closed' : 'processing';
        const view = mount({ ...(kind === 'suggestion' ? suggestion() : issue()), stage, currentStep, permissions: { editBasics: true, manageParticipants: false } });
        expect(screen.queryByRole('button', { name: '添加描述附件' }) !== null).toBe(stage !== 'closed');
        expect(screen.queryByRole('button', { name: '添加阶段附件' })).toBeNull();
        expect(Array.from(view.container.querySelectorAll('input[type="file"]')).map((input) => input.getAttribute('aria-label'))).toEqual(stage === 'closed' ? [] : ['添加 description 附件']);
        view.unmount();
    }
    expect(m.bind).not.toHaveBeenCalled();
});

it.each(['suggestion', 'issue'] as const)('keeps old %s review attachments readable without stage add or remove actions', async (kind) => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    m.download.mockResolvedValue({ url: '/old-review.txt' });
    try {
        mount({ ...(kind === 'suggestion' ? suggestion() : issue()), stage: 'pending_review', currentStep: 'ts_review', permissions: { editBasics: true, manageParticipants: false },
            attachments: [{ id: 'old-review', storageObjectId: 'storage-1', moduleKey: 'review', fileName: '旧审核附件.txt', sizeBytes: 123, contentType: 'text/plain', createdAt: '' }] });
        const section = within(screen.getByRole('region', { name: 'TS Check 审核当前填写' }));
        expect(section.queryByRole('button', { name: '添加阶段附件' })).toBeNull();
        expect(section.queryByRole('button', { name: '移除附件 旧审核附件.txt' })).toBeNull();
        expect(section.getByRole('button', { name: '预览附件 旧审核附件.txt' })).toBeTruthy();
        fireEvent.click(section.getByRole('button', { name: '旧审核附件.txt' }));
        await waitFor(() => expect(m.download).toHaveBeenCalledWith('old-review', undefined));
        expect(m.unbind).not.toHaveBeenCalled();
    } finally { open.mockRestore(); }
});

it('downloads a historical stage attachment with its formal submission identity', async () => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    m.download.mockResolvedValue({ url: '/historical.txt' });
    try {
        mount({ ...suggestion(), stage: 'closed', currentStep: 'closed', nodeData: {},
            nodeResults: { review: { submissionId: 'review-submission', submittedBy: 'user-1', submittedAt: '', data: {}, attachmentIds: ['historical-file'] } } });
        fireEvent.click(screen.getByRole('button', { name: '历史附件' }));
        await waitFor(() => expect(m.download).toHaveBeenCalledWith('historical-file', 'review-submission'));
        expect(screen.queryByRole('button', { name: '移除附件 历史附件' })).toBeNull();
    } finally { open.mockRestore(); }
});

it.each(['suggestion', 'issue'] as const)('replaces the old %s confirmation result with one editable form after return and shows the new result after resubmission', async (kind) => {
    const confirmation = { submissionId: 'old-confirmation', submittedBy: 'user-1', submittedAt: '', attachmentIds: [], data: { comment: '原确认意见' } };
    const initial: FeedbackDetail = { ...(kind === 'issue' ? issue() : suggestion()), stage: 'pending_review', currentStep: 'ts_review', nodeData: { review: {} }, nodeResults: { confirmation },
        allowedActions: [{ code: 'return_confirmation', requiredFields: [] }], fieldRules: {} };
    const returned: FeedbackDetail = { ...initial, stage: 'pending_confirmation', currentStep: 'ts_confirmation', version: 4, nodeAttempt: 6, nodeData: { confirmation: { comment: '原确认意见' } },
        nodeResultValidity: { confirmation: { submissionId: 'old-confirmation', valid: false, submittedVersion: 3, cycleNo: 1, nodeAttempt: 4 } },
        allowedActions: [{ code: 'confirm_pass', requiredFields: [] }], fieldRules: { 'confirmation.comment': { visible: true, readOnly: false, required: false } } };
    m.action.mockResolvedValueOnce({ operationId: 'return', detail: returned }).mockResolvedValueOnce({ operationId: 'confirm', detail: { ...initial, version: 5, nodeResults: { confirmation: { ...confirmation, submissionId: 'new-confirmation', data: { comment: '重新确认意见' } } } } });
    mount(initial);
    expect(screen.getByRole('region', { name: 'TS 确认结果' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '退回确认' }));
    const form = await screen.findByRole('region', { name: 'TS 确认当前填写' });
    expect(screen.queryByRole('region', { name: 'TS 确认结果' })).toBeNull();
    expect(screen.getAllByRole('region', { name: '确认模块' })).toHaveLength(1);
    const editor = within(form).getByRole('textbox', { name: '富文本内容' });
    expect((editor as HTMLTextAreaElement).value).toBe('原确认意见');
    fireEvent.change(editor, { target: { value: '重新确认意见' } });
    fireEvent.click(screen.getByRole('button', { name: '通过' }));
    const result = await screen.findByRole('region', { name: 'TS 确认结果' });
    expect(within(result).getByText('重新确认意见')).toBeTruthy();
    expect(screen.queryByRole('region', { name: 'TS 确认当前填写' })).toBeNull();
    expect(m.action.mock.calls[1][1]).toEqual({ action: 'confirm_pass', expectedVersion: 4, fields: { confirmation: { completed: true, comment: '重新确认意见' } } });
    expect(m.save).not.toHaveBeenCalled();
});

it('opens requirement association from inside the initial assessment form and preserves the pending reply', async () => {
    const detail = { ...suggestion(), nodeData: { suggestionEvaluation: { conclusion: '有效建议', suggestionType: '功能优化', reply: '未提交回复' } }, fieldRules: { 'suggestionEvaluation.reply': { visible: true, readOnly: false, required: true } } } as FeedbackDetail;
    mount(detail);
    const form = within(screen.getByRole('region', { name: '建议评估当前填写' }));
    const association = form.getByRole('region', { name: '关联对象' });
    expect(within(association).queryByRole('table')).toBeNull();
    fireEvent.click(within(association).getByRole('button', { name: '关联已有需求或新建需求' }));
    expect(await screen.findByRole('dialog')).toBeTruthy();
    expect(screen.getAllByRole('region', { name: '关联对象' })).toHaveLength(1);
    expect((form.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('未提交回复');
    expect(m.save).not.toHaveBeenCalled();
    expect(m.action).not.toHaveBeenCalled();
});

it('shows already linked requirements inside the current assessment form', () => {
    mount({ ...suggestion(), links: [{ id: 'link-1', targetId: 'req-1', targetType: 'requirement', source: 'existing', canOpen: true, number: 'REQ-1', title: '已关联需求' }] });
    const form = within(screen.getByRole('region', { name: '建议评估当前填写' }));
    expect(form.getByRole('table')).toBeTruthy();
    expect(form.getByRole('link', { name: 'REQ-1 已关联需求' })).toBeTruthy();
});

it.each(['suggestion', 'issue'] as const)('shows only the restored current %s assessment after return and the new result after resubmission', async (kind) => {
    const key = kind === 'suggestion' ? 'suggestionEvaluation' : 'issueEvaluation';
    const title = kind === 'suggestion' ? '建议评估' : 'QC 评估';
    const action = kind === 'suggestion' ? 'submit_processing' : 'submit_issue_evaluation';
    const originalData = kind === 'suggestion' ? { conclusion: '有效建议', suggestionType: '交互优化', priority: 'P1', complexity: 'L1', reply: '原回复内容' } : { engineeringConclusion: '确认 Bug', issueType: '交互问题', comment: '原回复内容' };
    const result = { submissionId: 'old-assessment', submittedBy: 'user-1', submittedAt: '', attachmentIds: [], data: originalData };
    const initial = { ...(kind === 'suggestion' ? suggestion() : issue()), stage: 'pending_confirmation', currentStep: 'ts_confirmation', nodeData: { confirmation: { comment: '需要重新处理' } }, nodeResults: { [key]: result }, nodeResultValidity: {}, allowedActions: [{ code: 'return_processing', requiredFields: [] }], fieldRules: {} } as FeedbackDetail;
    const returned = { ...initial, stage: 'processing', currentStep: kind === 'suggestion' ? 'suggestion_evaluation' : 'issue_evaluation', version: 4, nodeAttempt: 6, nodeData: { [key]: originalData }, nodeResultValidity: { [key]: { submissionId: 'old-assessment', valid: false, submittedVersion: 3, cycleNo: 1, nodeAttempt: 3 } }, allowedActions: [{ code: action, requiredFields: [] }], fieldRules: { [`${key}.${kind === 'suggestion' ? 'reply' : 'comment'}`]: { visible: true, readOnly: false, required: true } } } as FeedbackDetail;
    const nextData = { ...originalData, [kind === 'suggestion' ? 'reply' : 'comment']: '修正后的内容' };
    m.action.mockResolvedValueOnce({ operationId: 'return', detail: returned }).mockResolvedValueOnce({ operationId: 'assessment', detail: { ...initial, version: 5, nodeResults: { [key]: { ...result, submissionId: 'new-assessment', data: nextData } } } });
    mount(initial);
    fireEvent.click(screen.getByRole('button', { name: '退回处理' }));
    const form = await screen.findByRole('region', { name: `${title}当前填写` });
    expect(screen.queryByRole('region', { name: `${title}结果` })).toBeNull();
    expect(screen.queryByText('已失效')).toBeNull();
    const editor = within(form).getByRole('textbox', { name: '富文本内容' });
    expect((editor as HTMLTextAreaElement).value).toBe('原回复内容');
    fireEvent.change(editor, { target: { value: '修正后的内容' } });
    fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
    expect(within(await screen.findByRole('region', { name: `${title}结果` })).getByText('修正后的内容')).toBeTruthy();
    expect(screen.queryByRole('region', { name: `${title}当前填写` })).toBeNull();
    expect(m.action.mock.calls[1][1]).toEqual({ action, expectedVersion: 4, fields: { [key]: nextData } });
    expect(m.save).not.toHaveBeenCalled();
});

it.each(['suggestion', 'issue'] as const)('groups secondary and next-step actions in order at every %s stage', (kind) => {
    const cases: Array<{ stage: FeedbackDetail['stage']; step: FeedbackDetail['currentStep']; actions: string[]; labels: string[] }> = [
        { stage: 'pending_acceptance', step: 'acceptance', actions: ['accept'], labels: ['受理'] },
        { stage: 'processing', step: kind === 'suggestion' ? 'suggestion_evaluation' : 'issue_processing', actions: kind === 'suggestion' ? ['submit_processing', 'suspend'] : ['submit_processing'], labels: kind === 'suggestion' ? ['挂起', '提交处理'] : ['提交处理'] },
        { stage: 'pending_confirmation', step: 'ts_confirmation', actions: ['confirm_pass', 'return_processing', ...(kind === 'issue' ? ['suspend'] : [])], labels: ['退回处理', '通过'] },
        { stage: 'pending_review', step: 'ts_review', actions: ['close', 'return_confirmation'], labels: ['退回确认', '关闭'] },
        { stage: 'processing', step: kind === 'suggestion' ? 'suggestion_evaluation' : 'issue_processing', actions: ['resume'], labels: ['继续处理'] },
        { stage: 'closed', step: 'closed', actions: ['reopen'], labels: [] },
        ...(kind === 'issue' ? [{ stage: 'processing' as const, step: 'issue_evaluation' as const, actions: ['submit_issue_evaluation'], labels: ['提交评估'] }] : []),
    ];
    for (const { stage, step, actions, labels } of cases) {
        const allowedActions = actions.map((code) => ({ code, requiredFields: [] }));
        const view = mount({ ...(kind === 'suggestion' ? suggestion() : issue()), stage, currentStep: step, allowedActions, nodeData: kind === 'suggestion' ? { suggestionEvaluation: { conclusion: '无法判断' } } : {}, isSuspended: actions.includes('resume') } as FeedbackDetail);
        const operations = within(screen.getByRole('region', { name: '节点人员与操作' }));
        const actionsGroup = operations.queryByRole('group', { name: '节点操作' });
        const buttons = actionsGroup ? within(actionsGroup).getAllByRole('button') : [];
        expect(buttons.map((button) => button.textContent)).toEqual(labels);
        expect(operations.queryByRole('textbox', { name: '挂起原因' })).toBeNull();
        expect(operations.queryByRole('button', { name: '下次跟进时间' })).toBeNull();
        expect(allowedActions.map((action) => action.code)).toEqual(actions);
        view.unmount();
    }
    expect(m.action).not.toHaveBeenCalled();
});

function nestedBusinessOptions() {
    m.businessOptions.mockReturnValue([{ value: 'space-1', label: '业务空间', nonSelectable: true, children: [
        { value: 'business-1', label: '交易业务', title: '业务空间 / 交易业务', children: [{ value: 'business-1-child', label: '交易子业务', title: '业务空间 / 交易业务 / 交易子业务' }] },
        { value: 'business-2', label: '钱包业务', title: '业务空间 / 钱包业务', children: [{ value: 'business-2-child', label: '钱包子业务', title: '业务空间 / 钱包业务 / 钱包子业务' }] },
        { value: 'disabled-business', label: '停用业务', disabled: true },
    ] }]);
}

function businessMenu() { return within(document.querySelector<HTMLElement>('[data-cascader-panel]')!); }

describe('feedback detail actions and retry boundaries', () => {
    it('saves the selected resource module ID without overwriting other attributes or node drafts', async () => {
        m.businessTree.mockReturnValue([{ id: 'space-1', businesses: [{ id: 'business-1', modules: [{ id: 'module-2', businessId: 'business-1', name: '新模块', status: 'ACTIVE' }] }] }]);
        const attributes = { site: '主站', businessModule: '历史文本', collaborationBusinessIds: ['business-2'], clientTypes: ['BE'], tagIds: ['tag-1'] };
        const detail = { ...issue(), businessId: 'business-1', attributes, permissions: { editBasics: true, manageParticipants: true } };
        m.save.mockResolvedValue({ operationId: 'module', detail: { ...detail, version: 4, attributes: { ...attributes, businessModuleId: 'module-2', businessModule: '新模块' } } });
        mount(detail);
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '尚未提交的根因' } });
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务模块' }));
        fireEvent.change(screen.getByLabelText('主导业务模块'), { target: { value: 'module-2' } });
        await waitFor(() => expect(m.save).toHaveBeenCalledOnce());
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, attributes: { ...attributes, businessModuleId: 'module-2', businessModule: '新模块' } });
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('尚未提交的根因');
    });
    it('displays and edits watchers separately from QC participants', async () => {
        const detail = { ...issue(), permissions: { editBasics: true, manageParticipants: true }, participants: [{ id: 'watch', roleCode: 'WATCHER', userId: 'user-2', name: '协作测试' }, { id: 'qc', roleCode: 'QC', userId: 'user-1', name: '主导测试' }] };
        m.save.mockResolvedValue({ operationId: 'watcher', detail: { ...detail, version: 4, participants: [detail.participants[1]] } });
        mount(detail);
        expect(screen.getByRole('button', { name: '选择关注人' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '选择关注人' }));
        expect(screen.getByRole('button', { name: '收起关注人选择' }).textContent).toBe('');
        const select = screen.getByLabelText('关注人') as HTMLSelectElement;
        for (const option of select.options) option.selected = false;
        fireEvent.change(select); fireEvent.click(select);
        await waitFor(() => expect(m.save).toHaveBeenCalledOnce());
        expect(m.save.mock.calls[0][1].participants).toEqual([{ roleCode: 'QC', userId: 'user-1' }]);
    });
    it('validates suspension in the dialog, retries with the same draft and resumes at processing', async () => {
        const detail = { ...suggestion(), nodeData: { suggestionEvaluation: { conclusion: '有效建议', reply: '请补充场景' } }, allowedActions: [{ code: 'submit_processing', requiredFields: [] }, { code: 'suspend', requiredFields: ['suspendReason'] }], fieldRules: { 'suggestionEvaluation.conclusion': { visible: true, readOnly: false, required: true }, 'suggestionEvaluation.reply': { visible: true, readOnly: false, required: true } } } as FeedbackDetail;
        const suspended = { ...detail, version: 4, isSuspended: true, suspendReason: '等待用户补充', nodeData: { suggestionEvaluation: { conclusion: '无法判断', reply: '请补充场景' } }, allowedActions: [{ code: 'resume', requiredFields: [] }] };
        const resumed = { ...suspended, version: 5, isSuspended: false, suspendReason: null, allowedActions: detail.allowedActions };
        m.action.mockRejectedValueOnce(new Error('网络中断，请重试'))
            .mockResolvedValueOnce({ operationId: 'suspend', detail: suspended })
            .mockResolvedValueOnce({ operationId: 'resume', detail: resumed });
        mount(detail);
        fireEvent.change(screen.getByLabelText('建议评估 处理结论'), { target: { value: '无法判断' } });
        fireEvent.click(screen.getByRole('button', { name: /^挂起$/ }));
        const dialog = within(await screen.findByRole('dialog'));
        expect(dialog.getByText('挂起反馈')).toBeTruthy();
        const confirm = dialog.getByRole('button', { name: '确认挂起' });
        fireEvent.click(confirm);
        expect(dialog.getByText('请填写挂起原因')).toBeTruthy();
        expect(dialog.getByText('请选择下次跟进时间')).toBeTruthy();
        expect(m.action).not.toHaveBeenCalled();

        const reason = dialog.getByRole('textbox', { name: '挂起原因' }) as HTMLInputElement;
        fireEvent.change(reason, { target: { value: '等待用户补充' } });
        fireEvent.click(dialog.getByRole('button', { name: '下次跟进时间' }));
        const calendar = screen.getByRole('gridcell', { name: '16' }).closest('[role="dialog"]');
        expect(calendar?.contains(document.activeElement)).toBe(true);
        fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
        expect(screen.queryByRole('gridcell', { name: '16' })).toBeNull();
        expect(document.activeElement).toBe(dialog.getByRole('button', { name: '下次跟进时间' }));

        fireEvent.click(dialog.getByRole('button', { name: '下次跟进时间' }));
        fireEvent.click(screen.getByRole('gridcell', { name: '16' }));
        fireEvent.click(screen.getByRole('button', { name: '确定' }));
        expect(document.activeElement).toBe(dialog.getByRole('button', { name: /^下次跟进时间：/ }));
        fireEvent.click(confirm);
        await dialog.findByText('网络中断，请重试');
        expect(reason.value).toBe('等待用户补充');
        expect(dialog.getByRole('button', { name: /^下次跟进时间：/ })).toBeTruthy();

        fireEvent.click(confirm);
        await screen.findByRole('button', { name: '继续处理' });
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(m.save).not.toHaveBeenCalled();
        expect(m.action.mock.calls[0][1]).toEqual({ action: 'suspend', expectedVersion: 3, fields: { suspendReason: '等待用户补充', nextFollowUpAt: expect.any(String), suggestionEvaluation: { conclusion: '无法判断', reply: '请补充场景' } } });
        expect(m.action.mock.calls[1]).toEqual(m.action.mock.calls[0]);
        const progress = within(screen.getByRole('region', { name: '反馈处理阶段' }));
        expect(progress.getByText('受理中').title).toContain('已挂起');
        expect(screen.queryByRole('region', { name: 'TS 确认当前填写' })).toBeNull();
        expect(screen.queryByRole('button', { name: /^提交处理$|^提交评估$/ })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '继续处理' }));
        await screen.findByRole('button', { name: /^提交处理$|^提交评估$/ });
        expect(m.action.mock.calls[2][1]).toEqual({ action: 'resume', expectedVersion: 4 });
        expect(progress.getByText('受理中').title).not.toContain('已挂起');
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('请补充场景');
        expect(screen.queryByRole('region', { name: 'TS 确认当前填写' })).toBeNull();
    });

    it('discards the cancelled issue suspension and preserves the evaluation draft without a write', async () => {
        const detail = issue();
        detail.allowedActions.push({ code: 'suspend', requiredFields: ['suspendReason', 'nextFollowUpAt'] });
        mount(detail);
        const editor = screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement;
        fireEvent.change(editor, { target: { value: '尚未提交的根因' } });
        const suspend = screen.getByRole('button', { name: /^挂起$/ });
        fireEvent.click(suspend);
        const dialog = within(await screen.findByRole('dialog'));
        fireEvent.change(dialog.getByRole('textbox', { name: '挂起原因' }), { target: { value: '临时填写' } });
        fireEvent.click(dialog.getByRole('button', { name: '取消' }));

        expect(screen.queryByRole('dialog')).toBeNull();
        expect(document.activeElement).toBe(suspend);
        expect(editor.value).toBe('尚未提交的根因');
        expect(m.action).not.toHaveBeenCalled();
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(suspend);
        const reopened = within(await screen.findByRole('dialog'));
        expect((reopened.getByRole('textbox', { name: '挂起原因' }) as HTMLInputElement).value).toBe('');
    });

    it('refreshes the activity immediately after submitting and again after outbox delivery, cancelling timers on close', async () => {
        vi.useFakeTimers();
        try {
            const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
            const invalidate = vi.spyOn(client, 'invalidateQueries');
            const refetch = vi.spyOn(client, 'refetchQueries');
            m.action.mockResolvedValue({ operationId: 'saved', detail: { ...issue(), version: 4 } });
            const view = mount(issue(), client);
            await act(async () => { fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ })); });
            expect(invalidate).toHaveBeenCalledWith({ queryKey: ['activity-timeline', 'feedback', 'feedback-1'] });
            invalidate.mockClear(); refetch.mockClear();
            await act(async () => { await vi.advanceTimersByTimeAsync(6_000); });
            expect(refetch).toHaveBeenCalledWith({ queryKey: ['activity-timeline', 'feedback', 'feedback-1'], type: 'active' });
            await act(async () => { fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ })); });
            view.unmount(); invalidate.mockClear(); refetch.mockClear();
            await vi.advanceTimersByTimeAsync(6_000);
            expect(invalidate).not.toHaveBeenCalled(); expect(refetch).not.toHaveBeenCalled();
        } finally { vi.useRealTimers(); }
    });
    it('does not refresh the activity for a failed submission', async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const invalidate = vi.spyOn(client, 'invalidateQueries');
        m.action.mockRejectedValue(new Error('提交失败'));
        mount(issue(), client);
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '提交失败' })));
        expect(screen.queryByText('提交失败')).toBeNull();
        expect(invalidate).not.toHaveBeenCalled();
    });
    it('keeps refreshing late rollback and termination records until both operation receipts arrive', async () => {
        vi.useFakeTimers();
        try {
            const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
            const refetch = vi.spyOn(client, 'refetchQueries').mockResolvedValue(undefined);
            const original = { ...issue(), allowedActions: [{ code: 'rollback_node', requiredFields: [] }] };
            const rolledBack = { ...original, version: 4, stage: 'pending_acceptance' as const, currentStep: 'acceptance' as const, nodeAttempt: 6, allowedActions: [{ code: 'terminate', requiredFields: [] }] };
            m.action.mockResolvedValueOnce({ operationId: 'late-rollback', detail: rolledBack }).mockResolvedValueOnce({ operationId: 'late-terminate', detail: { ...rolledBack, version: 5, isTerminated: true, allowedActions: [] } });
            const view = mount(original, client);
            const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));
            click('节点更多操作');
            click('回滚节点');
            await act(async () => { click('确认'); });
            click('更多');
            click('终止反馈单');
            await act(async () => { click('确认'); });
            expect(m.action).toHaveBeenCalledTimes(2);
            const key = activityTimelineKey('feedback', original.id);
            const event = (id: string): Partial<ActivityTimelineItem> => ({ id, detail: { detailTarget: { sourceEventId: id } } });
            const put = (items: Partial<ActivityTimelineItem>[]) => client.setQueryData(key, { pages: [{ items }], pageParams: [undefined] });
            refetch.mockClear();
            await act(async () => { await vi.advanceTimersByTimeAsync(6_000); });
            expect(refetch).toHaveBeenCalledTimes(1);
            put([event('late-rollback')]);
            await act(async () => { await vi.advanceTimersByTimeAsync(6_000); });
            expect(refetch).toHaveBeenCalledTimes(2);
            put([event('late-terminate'), event('late-rollback')]);
            await act(async () => { await vi.advanceTimersByTimeAsync(6_000); });
            expect(refetch).toHaveBeenCalledTimes(3);
            await act(async () => { await vi.advanceTimersByTimeAsync(12_000); });
            expect(refetch).toHaveBeenCalledTimes(3);
            view.unmount();
        } finally { vi.useRealTimers(); }
    });
    it.each(['issue', 'suggestion'] as const)('shows the actual %s stage without browse controls or changing the draft', (feedbackType) => {
        const detail = feedbackType === 'issue' ? issue() : { ...suggestion(), nodeData: { suggestionEvaluation: { conclusion: '无效建议', reply: '原回复' } }, fieldRules: { 'suggestionEvaluation.reply': { visible: true, readOnly: false, required: true } } } as FeedbackDetail;
        mount({ ...detail, participants: [
            { id: 'ts', roleCode: 'TS', userId: 'user-1', name: '当前用户' },
            { id: 'acceptor', roleCode: feedbackType === 'issue' ? 'QC' : 'PD', userId: 'user-2', name: '测试同学' },
        ] });
        const progress = within(screen.getByRole('region', { name: '反馈处理阶段' }));
        expect(progress.getAllByRole('listitem').map((item) => item.textContent)).toEqual(['已受理', '受理中', '确认中', '审核中', '已关闭']);
        expect(progress.getAllByRole('button')).toHaveLength(5);
        expect(progress.getByText('受理中').getAttribute('aria-current')).toBe('step');
        expect(progress.getByText('已受理').getAttribute('data-completed')).toBe('true');
        expect(progress.getByText('确认中').getAttribute('data-completed')).toBe('false');
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '尚未保存的内容' } });
        fireEvent.click(progress.getByText('确认中'));
        expect(screen.queryByRole('button', { name: '提交处理' })).toBeNull();
        expect(screen.getByRole('region', { name: 'TS 确认当前填写' })).toBeTruthy();
        fireEvent.click(progress.getByText('已受理'));
        const historicalNode = within(screen.getByRole('region', { name: '节点人员与操作' }));
        expect(historicalNode.getByText('测试同学')).toBeTruthy();
        expect(historicalNode.queryByText('当前用户')).toBeNull();
        expect(historicalNode.queryByRole('button', { name: '选择节点负责人' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '返回当前节点' }));
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('尚未保存的内容');
        expect(screen.queryByRole('region', { name: 'TS 确认当前填写' })).toBeNull();
        expect(screen.queryByRole('button', { name: '保存草稿' })).toBeNull();
        expect(m.action).not.toHaveBeenCalled(); expect(m.save).not.toHaveBeenCalled(); expect(m.detail).not.toHaveBeenCalled();
    });
    it.each(['pending_acceptance', 'processing', 'pending_confirmation', 'pending_review', 'closed'] as const)('composes suggestion modules from actual stage %s', (stage) => {
        const result = (data: Record<string, unknown>, submissionId: string) => ({ data, submissionId, submittedBy: 'user-1', submittedAt: '2026-10-10', attachmentIds: [] });
        const steps = { pending_acceptance: 'acceptance', processing: 'suggestion_evaluation', pending_confirmation: 'ts_confirmation', pending_review: 'ts_review', closed: 'closed' } as const;
        const past = stage === 'pending_confirmation' || stage === 'pending_review' || stage === 'closed';
        const detail = { ...suggestion(), stage, currentStep: steps[stage],
            nodeResults: {
                ...(past ? { suggestionEvaluation: result({ conclusion: '无效建议', reply: '评估结果回复' }, 'evaluation') } : {}),
                ...(stage === 'pending_review' || stage === 'closed' ? { confirmation: result({ comment: '确认结果意见' }, 'confirmation') } : {}),
                ...(stage === 'closed' ? { review: result({ timeliness: '检查通过', accuracy: '检查通过', resolutionRate: '持续提升' }, 'review') } : {}),
            }, nodeData: { suggestionEvaluation: { conclusion: '无效建议', reply: '' }, confirmation: {}, review: {} },
            allowedActions: stage === 'closed' ? [] : [{ code: stage === 'pending_review' ? 'close' : stage === 'pending_confirmation' ? 'confirm_pass' : stage === 'processing' ? 'submit_processing' : 'accept', requiredFields: [] }],
            fieldRules: { 'suggestionEvaluation.reply': { visible: true, readOnly: false, required: true }, 'confirmation.comment': { visible: true, readOnly: false, required: false }, 'review.timeliness': { visible: true, readOnly: false, required: true } },
        } as FeedbackDetail;
        mount(detail);
        expect(screen.getByRole('region', { name: '反馈描述' })).toBeTruthy();
        expect(screen.queryByRole('region', { name: '建议评估当前填写' }) !== null).toBe(stage === 'processing');
        expect(screen.queryByRole('region', { name: '建议评估结果' }) !== null).toBe(past);
        expect(screen.queryByRole('region', { name: 'TS 确认当前填写' }) !== null).toBe(stage === 'pending_confirmation');
        expect(screen.queryByRole('region', { name: 'TS 确认结果' }) !== null).toBe(stage === 'pending_review' || stage === 'closed');
        expect(screen.queryByRole('region', { name: 'TS Check 审核当前填写' }) !== null).toBe(stage === 'pending_review');
        expect(screen.queryByRole('region', { name: 'TS Check 审核结果' }) !== null).toBe(stage === 'closed');
        if (stage === 'closed' || stage === 'pending_acceptance') expect(within(screen.getByRole('main')).queryByRole('textbox')).toBeNull();
        if (stage === 'pending_acceptance') expect(screen.queryByRole('region', { name: '受理信息' })).toBeNull();
        if (stage === 'pending_acceptance') expect(screen.queryByRole('region', { name: '关联对象' })).toBeNull();
        if (past) expect(within(screen.getByRole('region', { name: '建议评估结果' })).queryByRole('textbox')).toBeNull();
        expect(screen.getAllByText('feedback:feedback-1 动态')).toHaveLength(1);
        expect(m.action).not.toHaveBeenCalled();
    });
    it.each([
        ['pending_acceptance', 'acceptance'], ['processing', 'issue_evaluation'], ['processing', 'issue_processing'],
        ['pending_confirmation', 'ts_confirmation'], ['pending_review', 'ts_review'], ['closed', 'closed'],
    ] as const)('composes issue modules from actual stage %s and step %s', (stage, step) => {
        const result = (data: Record<string, unknown>, submissionId: string) => ({ data, submissionId, submittedBy: 'user-1', submittedAt: '2026-10-10', attachmentIds: [] });
        const qcSubmitted = step === 'issue_processing' || ['pending_confirmation', 'pending_review', 'closed'].includes(stage);
        const processingSubmitted = ['pending_confirmation', 'pending_review', 'closed'].includes(stage);
        const confirmationSubmitted = stage === 'pending_review' || stage === 'closed';
        mount({ ...issue(), stage, currentStep: step, nodeResults: {
            ...(qcSubmitted ? { issueEvaluation: result({ engineeringConclusion: '确认 Bug', issueType: '交互问题', comment: 'QC 结论' }, 'qc') } : {}),
            ...(processingSubmitted ? { issueProcessing: result({ rootCause: '处理根因', hasFinancialLoss: false }, 'process') } : {}),
            ...(confirmationSubmitted ? { confirmation: result({ passed: true, comment: '确认内容' }, 'confirm') } : {}),
            ...(stage === 'closed' ? { review: result({ timeliness: { result: '检查通过' }, analysis: { result: '检查通过' }, accuracy: { result: '检查通过' }, reasonableness: { result: '持续提升' } }, 'review') } : {}),
        }, nodeData: { issueEvaluation: {}, issueProcessing: {}, confirmation: {}, review: {} }, allowedActions: [], fieldRules: {} } as FeedbackDetail);
        expect(screen.getByRole('region', { name: '反馈描述' })).toBeTruthy();
        expect(screen.queryByRole('region', { name: 'QC 评估当前填写' }) !== null).toBe(['issue_evaluation', 'issue_processing'].includes(step));
        expect(screen.queryByRole('region', { name: 'QC 评估结果' }) !== null).toBe(qcSubmitted && stage !== 'processing');
        expect(screen.queryByRole('region', { name: '问题处理当前填写' })).toBeNull();
        expect(screen.queryByRole('region', { name: '问题处理结果' }) !== null).toBe(processingSubmitted);
        expect(screen.queryByRole('region', { name: 'TS 确认当前填写' }) !== null).toBe(stage === 'pending_confirmation');
        expect(screen.queryByRole('region', { name: 'TS 确认结果' }) !== null).toBe(confirmationSubmitted);
        expect(screen.queryByRole('region', { name: 'TS Check 审核当前填写' }) !== null).toBe(stage === 'pending_review');
        expect(screen.queryByRole('region', { name: 'TS Check 审核结果' }) !== null).toBe(stage === 'closed');
        expect(screen.queryByRole('list', { name: '问题单评估步骤' })).toBeNull();
        expect(screen.queryAllByRole('region', { name: '评估模块' }).length).toBe(stage === 'pending_acceptance' ? 0 : 1);
        expect(screen.queryByRole('region', { name: '问题处理模块' })).toBeNull();
        expect(screen.queryByRole('region', { name: '建议评估当前填写' })).toBeNull();
        expect(screen.getAllByText('feedback:feedback-1 动态')).toHaveLength(1);
    });
    it.each(['非 Bug', '无法判断'])('shows QC results and confirmation without issue processing for %s', (engineeringConclusion) => {
        mount({ ...issue(), stage: 'pending_confirmation', currentStep: 'ts_confirmation', nodeData: { confirmation: {} }, nodeResults: {
            issueEvaluation: { submissionId: 'qc', submittedBy: 'user-1', submittedAt: '2026-10-10', attachmentIds: [], data: { engineeringConclusion, issueType: '交互问题', comment: 'QC 评估说明' } },
        }, fieldRules: {}, allowedActions: [] } as FeedbackDetail);
        expect(screen.getByRole('region', { name: 'QC 评估结果' })).toBeTruthy();
        expect(screen.getByRole('region', { name: 'TS 确认当前填写' })).toBeTruthy();
        expect(screen.queryByRole('region', { name: '问题处理结果' })).toBeNull();
        expect(screen.queryByRole('region', { name: '问题处理当前填写' })).toBeNull();
        expect(screen.queryByText('是否资损')).toBeNull();
        expect(screen.queryByRole('region', { name: '审核模块' })).toBeNull();
    });
    it.each(['issue', 'suggestion'] as const)('retains %s evaluation and confirmation results while showing the review module', (feedbackType) => {
        const evaluationKey = feedbackType === 'issue' ? 'issueEvaluation' : 'suggestionEvaluation';
        const evaluationTitle = feedbackType === 'issue' ? 'QC 评估结果' : '建议评估结果';
        const result = (data: Record<string, unknown>, submissionId: string) => ({ data, submissionId, submittedBy: 'user-1', submittedAt: '2026-10-10', attachmentIds: [] });
        mount({ ...(feedbackType === 'issue' ? issue() : suggestion()), stage: 'pending_review', currentStep: 'ts_review', nodeData: { review: {} }, nodeResults: {
            [evaluationKey]: result(feedbackType === 'issue' ? { engineeringConclusion: '确认 Bug', comment: 'QC 回复' } : { conclusion: '无效建议', reply: '建议回复' }, 'evaluation'),
            ...(feedbackType === 'issue' ? { issueProcessing: result({ rootCause: '正式根因', hasFinancialLoss: true, financialLossAmount: '10', needsRetrospective: true, retrospectiveUrl: 'https://example.com/review' }, 'processing') } : {}),
            confirmation: result({ comment: '正式确认意见' }, 'confirmation'),
        }, allowedActions: [{ code: 'close', requiredFields: [] }], fieldRules: {} } as FeedbackDetail);
        expect(screen.getByRole('region', { name: 'TS Check 审核当前填写' })).toBeTruthy();
        expect(screen.getByRole('region', { name: evaluationTitle })).toBeTruthy();
        expect(screen.getByRole('region', { name: 'TS 确认结果' })).toBeTruthy();
        expect(screen.queryByText('分析度') !== null).toBe(feedbackType === 'issue');
        expect(screen.queryByText('解决率') !== null).toBe(feedbackType === 'suggestion');
        if (feedbackType === 'issue') for (const value of ['正式根因', '10', 'https://example.com/review']) expect(screen.getByText(value)).toBeTruthy();
        expect(screen.getByRole('button', { name: '关闭' })).toBeTruthy();
    });
    it('keeps a suspended feedback at its actual stage and exposes its resume action', () => {
        mount({ ...issue(), stage: 'pending_confirmation', currentStep: 'ts_confirmation', isSuspended: true, nodeData: { confirmation: { comment: '挂起确认内容' } }, allowedActions: [{ code: 'resume', requiredFields: [] }], fieldRules: {} });
        const progress = within(screen.getByRole('region', { name: '反馈处理阶段' }));
        expect(progress.getByText('确认中').getAttribute('aria-current')).toBe('step');
        expect(progress.getByText('确认中').title).toContain('已挂起');
        expect(screen.getByText('挂起确认内容')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '保存草稿' })).toBeNull();
        expect(screen.getByRole('button', { name: '继续处理' })).toBeTruthy();
        expect(m.action).not.toHaveBeenCalled();
    });
    it.each(['bug', 'requirement'] as const)('opens %s association in the shared right drawer and closes it without changing links', (targetType) => {
        mount(targetType === 'bug' ? issue() : suggestion());
        fireEvent.click(screen.getByRole('button', { name: targetType === 'bug' ? '关联 Bug' : '关联已有需求或新建需求' }));
        expect(screen.getByRole('dialog').getAttribute('data-node-id')).toBe('feedback-association-drawer');
        const props = m.drawerProps.mock.calls[m.drawerProps.mock.calls.length - 1][0] as RightDrawerProps;
        expect(props).toMatchObject({ open: true, width: 'min(940px, calc(100vw - 24px))', closeOnClickOutside: true, closeOnEscape: true });
        expect((props.zIndex ?? 100) + 1).toBeLessThan(ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX);
        act(() => props.onOpenChange(false));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(m.link).not.toHaveBeenCalled();
        expect(m.unlink).not.toHaveBeenCalled();
    });
    it.each(['bug', 'requirement'] as const)('keeps the %s association drawer open without an unconfirmed-result warning during submission', async (targetType) => {
        let finish!: (value: unknown) => void;
        const detail = targetType === 'bug' ? issue() : suggestion();
        const number = targetType === 'bug' ? 'BUG-1' : 'REQ-1';
        m.search.mockResolvedValue({ items: [{ id: 'target-1', bugNo: number, requirement_no: number, title: '等待关联' }], pagination: { page: 1, hasMore: false } });
        m.link.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: targetType === 'bug' ? '关联 Bug' : '关联已有需求或新建需求' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: targetType === 'bug' ? `选择 Bug ${number}` : `选择需求 ${number}` }));
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        expect(m.link).toHaveBeenCalledTimes(1);
        expect(screen.queryByText(/上次关联操作的结果尚未确认/)).toBeNull();
        expect(screen.queryByText(/重试将继续原操作，已成功的关联会保留。/)).toBeNull();
        const props = m.drawerProps.mock.calls[m.drawerProps.mock.calls.length - 1][0] as RightDrawerProps;
        expect(props).toMatchObject({ closeOnClickOutside: false, closeOnEscape: false });
        act(() => props.onOpenChange(false));
        expect(screen.getByRole('dialog')).toBeTruthy();
        expect(screen.getByRole('button', { name: targetType === 'bug' ? '关闭关联 Bug' : '关闭关联需求' }).hasAttribute('disabled')).toBe(true);
        await act(async () => finish({ detail: { ...detail, version: 4, links: [{ id: 'linked', targetType, targetId: 'target-1', source: 'existing', canOpen: true, number, title: '等待关联' }] } }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    });
    it.each(['issue', 'suggestion'] as const)('shows %s formal results once in their stage section without a standalone submission-history module', (feedbackType) => {
        const key = feedbackType === 'issue' ? 'issueEvaluation' : 'suggestionEvaluation';
        const title = feedbackType === 'issue' ? 'QC 评估结果' : '建议评估结果';
        const data = feedbackType === 'issue' ? { engineeringConclusion: '非 Bug', issueType: '交互问题', comment: '正式评估回复' } : { conclusion: '无效建议', reply: '正式评估回复' };
        mount({ ...(feedbackType === 'issue' ? issue() : suggestion()), stage: 'closed', currentStep: 'closed', allowedActions: [], nodeData: {},
            nodeResults: { [key]: { submissionId: 'submission-1', submittedBy: 'user-2', submittedAt: '2026-10-10T05:00:00Z', data, attachmentIds: [] } },
            nodeResultValidity: { [key]: { submissionId: 'submission-1', submittedVersion: 2, cycleNo: 1, nodeAttempt: 1, valid: true } },
        } as FeedbackDetail);
        const section = within(screen.getByRole('region', { name: title }));
        expect(section.getByText('正式评估回复')).toBeTruthy();
        expect(section.getByText('已提交')).toBeTruthy();
        expect(screen.getAllByText('正式评估回复')).toHaveLength(1);
        expect(screen.queryByRole('region', { name: '提交历史' })).toBeNull();
        expect(screen.queryByText('提交历史')).toBeNull();
        expect(screen.queryByRole('button', { name: '查看提交历史' })).toBeNull();
        expect(screen.queryByRole('button', { name: '加载更多历史' })).toBeNull();
        expect(screen.getAllByText('feedback:feedback-1 动态')).toHaveLength(1);
        expect(m.history).not.toHaveBeenCalled();
    });
    it('keeps the submitted result in its stage section after advancing without fetching submission history', async () => {
        m.action.mockResolvedValueOnce({ operationId: 'submit', detail: { ...issue(), version: 4, currentStep: 'ts_confirmation', stage: 'pending_confirmation',
            nodeData: { confirmation: {} }, fieldRules: {}, allowedActions: [],
            nodeResults: { issueProcessing: { submissionId: 'submission-1', submittedBy: 'user-1', submittedAt: '2026-10-10T05:00:00Z', data: { rootCause: '正式处理根因', hasFinancialLoss: false }, attachmentIds: [] } },
            nodeResultValidity: { issueProcessing: { submissionId: 'submission-1', submittedVersion: 4, cycleNo: 1, nodeAttempt: 5, valid: true } },
        } });
        mount();
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await screen.findByRole('region', { name: 'TS 确认当前填写' });
        const progress = within(screen.getByRole('region', { name: '反馈处理阶段' }));
        expect(progress.getByText('确认中').getAttribute('aria-current')).toBe('step');
        expect(progress.getAllByRole('button')).toHaveLength(5);
        expect(within(screen.getByRole('region', { name: '问题处理结果' })).getByText('正式处理根因')).toBeTruthy();
        expect(screen.getAllByText('正式处理根因')).toHaveLength(1);
        expect(screen.queryByRole('region', { name: '提交历史' })).toBeNull();
        expect(m.history).not.toHaveBeenCalled();
    });
    it('shows the existing requirement candidate names and optional text attributes', () => {
        mount({ ...issue(), businessId: 'business-1', attributes: { site: '主站', businessModule: '订单', collaborationBusinessIds: ['business-2'], clientTypes: ['BE'], tagIds: ['tag-1'] } });
        const sidebar = within(screen.getByRole('complementary', { name: '反馈属性' }));
        for (const value of ['交易业务', '钱包业务', '体验改善', '主站', '订单', 'BE']) expect(sidebar.getAllByText(value).length).toBeGreaterThan(0);
        expect(sidebar.getByText('主导业务线')).toBeTruthy();
        expect(sidebar.queryByText(/主导业务线：/)).toBeNull();
    });
    it('uses the requirement detail sidebar format with creator, date, avatar roles and all user information fields', () => {
        mount({ ...issue(), createdAt: '2026-10-10T05:21:00Z', participants: [{ id: 'ts', roleCode: 'TS', userId: 'user-1', name: '当前用户', avatarUrl: '/creator.png' }] });
        const sidebar = within(screen.getByRole('complementary', { name: '反馈属性' }));
        expect(sidebar.getByText('反馈类型')).toBeTruthy();
        expect(sidebar.getByText('创建人')).toBeTruthy();
        expect(sidebar.getByText('创建时间')).toBeTruthy();
        expect(sidebar.getByText('2026-10-10')).toBeTruthy();
        expect(sidebar.getAllByRole('img', { name: '当前用户' }).length).toBeGreaterThanOrEqual(2);
        const userInfo = within(sidebar.getByRole('region', { name: '用户信息' }));
        for (const label of ['用户 UID', '时区', '日期时间', '用户版本', '市场', '钱包地址', '交易哈希', '合约地址', '链']) expect(userInfo.getByText(label)).toBeTruthy();
        for (const label of ['时区', '用户版本', '市场', '钱包地址', '交易哈希', '合约地址', '链']) expect(userInfo.getByText(`填写${label}`)).toBeTruthy();
        expect(userInfo.getByText('选择日期时间')).toBeTruthy();
        expect(userInfo.queryByText('-')).toBeNull();
    });
    it('shows collaboration groups below participants and links each group to its own Lark chat', () => {
        const collaborationGroups = [
            { chatId: 'oc_cex', name: 'RDJ支持-线上问题反馈', chatUrl: 'https://applink.larksuite.com/client/chat/open?chatId=oc_cex' },
            { chatId: 'oc_web3', name: 'Web3支持-用户反馈', chatUrl: 'https://applink.larksuite.com/client/chat/open?chatId=oc_web3' },
        ];
        mount({ ...issue(), collaborationGroups });
        const sidebar = within(screen.getByRole('complementary', { name: '反馈属性' }));
        const groupRegion = sidebar.getByRole('region', { name: '协作群' });
        expect(groupRegion.previousElementSibling).toBe(sidebar.getByRole('region', { name: '参与人员' }));
        const groups = within(groupRegion);
        expect(groups.getAllByRole('link')).toHaveLength(collaborationGroups.length);
        for (const group of collaborationGroups) {
            const link = groups.getByRole('link', { name: group.name });
            expect(link.getAttribute('href')).toBe(group.chatUrl);
            expect(link.getAttribute('target')).toBe('_blank');
        }
    });
    it('places edits with their header or sidebar section and uses a hidden file picker behind the attachment action', () => {
        mount({ ...issue(), permissions: { editBasics: true, manageParticipants: true } });
        expect(within(screen.getByRole('main')).queryByRole('button', { name: '编辑参与人' })).toBeNull();
        expect(within(screen.getByRole('main')).queryByRole('button', { name: '编辑属性' })).toBeNull();
        expect(screen.queryByRole('button', { name: '编辑资料' })).toBeNull();
        expect(within(screen.getByRole('banner')).getByRole('button', { name: '编辑反馈标题' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '编辑参与人' })).toBeNull();
        expect(screen.queryByRole('button', { name: '编辑属性' })).toBeNull();
        expect(within(screen.getByRole('complementary', { name: '反馈属性' })).getByRole('button', { name: '选择QC 参与人' })).toBeTruthy();
        expect((screen.getByLabelText('添加 description 附件') as HTMLInputElement).hidden).toBe(true);
        expect(screen.getByRole('button', { name: '添加描述附件' })).toBeTruthy();
    });
    it.each([undefined, 500])('unlocks a failed submission and retries from its original button with the same key (status %s)', async (status) => {
        m.action.mockRejectedValueOnce(Object.assign(new Error('网络中断'), { status })).mockResolvedValueOnce({ operationId: 'saved', detail: { ...issue(), version: 4, nodeData: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: '新根因' } } } });
        mount();
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '新根因' } });
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '网络中断' })));
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('新根因');
        expect(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }).hasAttribute('disabled')).toBe(false);
        const first = m.action.mock.calls[0];
        expect(first).toEqual(['feedback-1', { action: 'submit_issue_evaluation', expectedVersion: 3, fields: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: '新根因' } } }, expect.any(String)]);
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledTimes(2));
        expect(m.action.mock.calls[1]).toEqual(first);
        await waitFor(() => expect(screen.queryByRole('button', { name: '重试上次操作' })).toBeNull());
        expect(sessionStorage.length).toBe(0);
    });
    it('unlocks a restored failed submission after definitive association validation', async () => {
        const attempt = { key: 'terminated-dependency', request: { kind: 'action' as const, input: { action: 'submit_issue_evaluation' as const, expectedVersion: 3, fields: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: '保留内容' } } } } };
        rememberFeedbackWriteAttempt('user-1', 'feedback-1', attempt);
        m.action.mockRejectedValueOnce(Object.assign(new Error('请修复关联后重新提交'), { status: 400, apiCode: 'FIELD_VALIDATION_ERROR', fieldErrors: { links: '关联项已终止，请修复关联后重新提交' } }));
        mount();
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '保留内容' } });
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await waitFor(() => expect(readFeedbackWriteAttempt('user-1', 'feedback-1')).toBeNull());
        expect(m.action).toHaveBeenCalledWith('feedback-1', attempt.request.input, attempt.key);
        expect(screen.queryByRole('button', { name: '重试上次操作' })).toBeNull();
        expect(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }).hasAttribute('disabled')).toBe(false);
        const editor = screen.getByRole('textbox', { name: '富文本内容' });
        fireEvent.change(editor, { target: { value: '修正关联后继续填写' } });
        expect((editor as HTMLTextAreaElement).value).toBe('修正关联后继续填写');
    });
    it('keeps edits usable across repeated server errors and submits changed input as a new operation', async () => {
        const failed = Object.assign(new Error('服务暂不可用，请稍后重试'), { status: 500 });
        m.action.mockRejectedValueOnce(failed).mockRejectedValueOnce(failed).mockResolvedValueOnce({ detail: { ...issue(), version: 4 } });
        mount();
        const submit = screen.getByRole('button', { name: /^提交处理$|^提交评估$/ });
        fireEvent.click(submit);
        await waitFor(() => expect(showNotification).toHaveBeenCalledTimes(1));
        expect(submit.hasAttribute('disabled')).toBe(false);
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        fireEvent.click(submit);
        await waitFor(() => expect(showNotification).toHaveBeenCalledTimes(2));
        expect(m.action.mock.calls[1]).toEqual(m.action.mock.calls[0]);
        expect(showNotification).toHaveBeenLastCalledWith(expect.objectContaining({ type: 'error', position: 'top-center', message: failed.message }));
        const editor = screen.getByRole('textbox', { name: '富文本内容' });
        expect(editor.hasAttribute('disabled')).toBe(false);
        fireEvent.change(editor, { target: { value: '重新填写的内容' } });
        fireEvent.click(submit);
        await waitFor(() => expect(m.action).toHaveBeenCalledTimes(3));
        expect(m.action.mock.calls[2][1].fields.issueEvaluation.comment).toBe('重新填写的内容');
        expect(m.action.mock.calls[2][2]).not.toBe(m.action.mock.calls[0][2]);
        await waitFor(() => expect(readFeedbackWriteAttempt('user-1', 'feedback-1')).toBeNull());
    });
    it('unlocks suggestion submission after 500 and preserves its input for retry', async () => {
        const initial = { ...suggestion(), fieldRules: Object.fromEntries(['conclusion', 'suggestionType', 'priority', 'complexity', 'reply'].map((key) => [`suggestionEvaluation.${key}`, { visible: true, readOnly: false, required: false }])), allowedActions: [{ code: 'submit_processing', requiredFields: [] }], nodeData: { suggestionEvaluation: { conclusion: '有效建议', suggestionType: '交互优化', priority: 'P0', complexity: 'L4', reply: '建议回复' } } } as FeedbackDetail;
        m.action.mockRejectedValueOnce(Object.assign(new Error('failed to execute feedback action'), { status: 500 })).mockResolvedValueOnce({ detail: { ...initial, version: 4 } });
        mount(initial);
        fireEvent.click(screen.getByRole('button', { name: '提交处理' }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ message: 'failed to execute feedback action' })));
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        expect(screen.getByRole('button', { name: '提交处理' }).hasAttribute('disabled')).toBe(false);
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('建议回复');
        fireEvent.click(screen.getByRole('button', { name: '提交处理' }));
        await waitFor(() => expect(m.action).toHaveBeenCalledTimes(2));
        expect(m.action.mock.calls[1]).toEqual(m.action.mock.calls[0]);
    });
    it.each(['action', 'attribute'] as const)('does not show the unknown-result warning during a normal %s write or after success', async (kind) => {
        let finish!: (value: unknown) => void;
        const write = kind === 'action' ? m.action : m.save;
        write.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
        mount();
        if (kind === 'action') {
            fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '保存后的根因' } });
            fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        } else {
            fireEvent.click(screen.getByRole('button', { name: '编辑用户 UID' }));
            fireEvent.change(screen.getByRole('textbox', { name: '用户 UID' }), { target: { value: '999' } });
            fireEvent.blur(screen.getByRole('textbox', { name: '用户 UID' }));
        }
        expect(write).toHaveBeenCalledTimes(1);
        expect(readFeedbackWriteAttempt('user-1', 'feedback-1')).toBeTruthy();
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        expect(screen.queryByRole('button', { name: '重试上次操作' })).toBeNull();
        expect(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }).hasAttribute('disabled')).toBe(true);
        await act(async () => finish({ operationId: 'saved', detail: { ...issue(), version: 4,
            ...(kind === 'action' ? { nodeData: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: '保存后的根因' } } } : { userInfo: { uid: '999' } }),
        } }));
        await waitFor(() => expect(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }).hasAttribute('disabled')).toBe(false));
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        expect(screen.queryByRole('button', { name: '重试上次操作' })).toBeNull();
        expect(readFeedbackWriteAttempt('user-1', 'feedback-1')).toBeNull();
        if (kind === 'action') expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('保存后的根因');
        else expect(screen.getByRole('button', { name: '编辑用户 UID' }).textContent).toContain('999');
    });
    it('restores an unknown result without locking the form and retries through the original field', async () => {
        const attempt = { key: 'restored-save', request: { kind: 'save' as const, input: { expectedVersion: 3, userInfo: { uid: '999' } } } };
        rememberFeedbackWriteAttempt('user-1', 'feedback-1', attempt);
        let finish!: (value: unknown) => void;
        m.save.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
        mount();
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '编辑用户 UID' }));
        fireEvent.change(screen.getByRole('textbox', { name: '用户 UID' }), { target: { value: '999' } });
        fireEvent.blur(screen.getByRole('textbox', { name: '用户 UID' }));
        expect(m.save).toHaveBeenCalledWith('feedback-1', attempt.request.input, attempt.key);
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        expect(screen.queryByRole('button', { name: '重试上次操作' })).toBeNull();
        await act(async () => finish({ operationId: 'restored-save', detail: { ...issue(), version: 4, userInfo: { uid: '999' } } }));
        expect(screen.getByRole('button', { name: '编辑用户 UID' }).textContent).toContain('999');
        expect(readFeedbackWriteAttempt('user-1', 'feedback-1')).toBeNull();
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
    });
    it('does not advance the node before the action succeeds and only submits the current module', async () => {
        let finish!: (value: unknown) => void;
        m.action.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
        mount();
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        expect(screen.queryByText('上次操作的结果尚未确认')).toBeNull();
        expect(screen.getByRole('region', { name: 'QC 评估当前填写' })).toBeTruthy();
        expect(m.action.mock.calls[0][1]).toEqual({ action: 'submit_issue_evaluation', expectedVersion: 3, fields: { issueEvaluation: { engineeringConclusion: '确认 Bug', comment: '原根因' } } });
        finish({ operationId: 'submit', detail: { ...issue(), stage: 'pending_confirmation', currentStep: 'ts_confirmation', version: 4, nodeData: { confirmation: {} }, fieldRules: {}, allowedActions: [] } });
        await screen.findByRole('region', { name: 'TS 确认当前填写' });
        expect(screen.queryByRole('region', { name: '问题处理当前填写' })).toBeNull();
    });
    it.each(['无效建议', '无法判断'])('clears local hidden values for %s without a separate draft save', (conclusion) => {
        const detail = { ...issue(), feedbackType: 'suggestion', currentStep: 'suggestion_evaluation', nodeData: { suggestionEvaluation: { conclusion: '有效建议', suggestionType: '交互优化', priority: 'P1', complexity: 'L3', reply: '回复' } }, fieldRules: Object.fromEntries(['conclusion', 'suggestionType', 'priority', 'complexity', 'reply'].map((key) => [`suggestionEvaluation.${key}`, { visible: true, readOnly: false, required: true }])) } as FeedbackDetail;
        const first = mount(detail);
        fireEvent.change(screen.getByLabelText('建议评估 优先级'), { target: { value: 'P2' } });
        fireEvent.change(screen.getByLabelText('建议评估 处理结论'), { target: { value: conclusion } });
        expect(screen.queryByLabelText('建议评估 优先级')).toBeNull();
        expect(screen.queryByRole('button', { name: '保存草稿' })).toBeNull();
        expect(m.save).not.toHaveBeenCalled();
        expect(m.action).not.toHaveBeenCalled();
        first.unmount();
        mount(detail);
        expect(screen.queryByLabelText('建议评估 建议类型')).toBeNull();
        expect(screen.queryByLabelText('建议评估 优先级')).toBeNull();
        expect(screen.queryByLabelText('建议评估 复杂度')).toBeNull();
        fireEvent.change(screen.getByLabelText('建议评估 处理结论'), { target: { value: '有效建议' } });
        expect((screen.getByLabelText('建议评估 建议类型') as HTMLSelectElement).value).toBe('');
        expect((screen.getByLabelText('建议评估 优先级') as HTMLSelectElement).value).toBe('');
        expect((screen.getByLabelText('建议评估 复杂度') as HTMLSelectElement).value).toBe('');
    });
    it.each(['无效建议', '无法判断'])('sends %s with conclusion and reply only', async (conclusion) => {
        const detail = { ...issue(), allowedActions: [{ code: 'submit_processing', requiredFields: [] }], feedbackType: 'suggestion', currentStep: 'suggestion_evaluation', nodeData: { suggestionEvaluation: { conclusion: '有效建议', suggestionType: '交互优化', priority: 'P1', complexity: 'L3', reply: '回复' } }, fieldRules: { 'suggestionEvaluation.conclusion': { visible: true, readOnly: false, required: true }, 'suggestionEvaluation.reply': { visible: true, readOnly: false, required: true } } } as FeedbackDetail;
        m.action.mockRejectedValue(new Error('网络中断'));
        mount(detail);
        fireEvent.change(screen.getByLabelText('建议评估 处理结论'), { target: { value: conclusion } });
        expect(screen.queryByLabelText('建议评估 优先级')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledTimes(1));
        expect(m.action.mock.calls[0][1].fields).toEqual({ suggestionEvaluation: { conclusion, reply: '回复' } });
    });
    it('retains the draft after a conflict and requires reviewing the latest version before another write', async () => {
        m.action.mockRejectedValueOnce({ response: { status: 409 } }).mockResolvedValueOnce({ operationId: 'saved', detail: { ...issue(), version: 5 } });
        m.detail.mockResolvedValue({ ...issue(), version: 4 });
        mount();
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '保留的输入' } });
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await screen.findByRole('button', { name: '核对最新版本' });
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('保留的输入');
        expect(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }).hasAttribute('disabled')).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '核对最新版本' }));
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledTimes(2));
        expect(m.action.mock.calls[1][1]).toMatchObject({ expectedVersion: 4, fields: { issueEvaluation: { comment: '保留的输入' } } });
    });
    it('does not apply the old processing draft to a concurrently advanced confirmation node', async () => {
        m.action.mockRejectedValue({ response: { status: 409 } });
        m.detail.mockResolvedValue({ ...issue(), version: 4, currentStep: 'ts_confirmation', stage: 'pending_confirmation', nodeAttempt: 6 });
        mount();
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await screen.findByRole('button', { name: '核对最新版本' });
        fireEvent.click(screen.getByRole('button', { name: '核对最新版本' }));
        expect(screen.getByRole('region', { name: '未提交内容参考' })).toBeTruthy();
        expect(within(screen.getByRole('region', { name: '未提交内容参考' })).getByText('原根因')).toBeTruthy();
        expect(screen.getByRole('region', { name: 'TS 确认当前填写' })).toBeTruthy();
        expect(m.action).toHaveBeenCalledTimes(1);
    });
    it('blocks basic information and attachment edits while suspended', () => {
        mount({ ...issue(), isSuspended: true, allowedActions: [{ code: 'resume', requiredFields: [] }], permissions: { editBasics: true, manageParticipants: true } });
        expect(screen.getByRole('button', { name: '反馈标题' }).getAttribute('aria-disabled')).toBe('true');
        expect(screen.getByRole('button', { name: '编辑用户 UID' }).hasAttribute('disabled')).toBe(true);
        expect(screen.queryByRole('button', { name: '添加描述附件' })).toBeNull();
        expect(m.save).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '继续处理' })).toBeTruthy();
    });
    it('accepts a 300-character title and blocks 301 characters when editing', async () => {
        const title = '名'.repeat(300);
        m.save.mockResolvedValue({ operationId: 'title', detail: { ...issue(), version: 4, title } });
        mount();
        fireEvent.click(screen.getByRole('button', { name: '编辑反馈标题' }));
        const input = screen.getByRole('textbox', { name: '反馈标题' });
        expect(input.getAttribute('maxlength')).toBe('300');
        fireEvent.change(input, { target: { value: title + '名' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        expect(m.save).not.toHaveBeenCalled();
        expect(screen.getByText('反馈标题最多 300 字')).toBeTruthy();
        fireEvent.change(input, { target: { value: title } });
        fireEvent.keyDown(input, { key: 'Enter' });
        await screen.findByRole('heading', { name: title });
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, title });
    });
    it('saves a directly edited title on Enter without changing the description, user information or node draft', async () => {
        m.save.mockResolvedValue({ operationId: 'title', detail: { ...issue(), version: 4, title: '新标题' } });
        mount();
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '未提交的根因' } });
        fireEvent.click(screen.getByRole('button', { name: '编辑反馈标题' }));
        const input = screen.getByRole('textbox', { name: '反馈标题' });
        fireEvent.change(input, { target: { value: ' 新标题 ' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        fireEvent.blur(input);
        await screen.findByRole('heading', { name: '新标题' });
        expect(m.save).toHaveBeenCalledTimes(1);
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, title: '新标题' });
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('未提交的根因');
        expect(screen.queryByRole('button', { name: '保存资料' })).toBeNull();
    });
    it('cancels title edits with Escape and keeps a blank title or an IME Enter from being submitted', () => {
        mount();
        fireEvent.click(screen.getByRole('button', { name: '编辑反馈标题' }));
        const input = screen.getByRole('textbox', { name: '反馈标题' });
        fireEvent.change(input, { target: { value: '临时标题' } });
        fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.change(input, { target: { value: '   ' } });
        fireEvent.blur(input);
        expect(screen.getByText('请输入反馈标题')).toBeTruthy();
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.keyDown(input, { key: 'Escape' });
        fireEvent.blur(input);
        expect(screen.getByRole('heading', { name: '反馈标题' })).toBeTruthy();
        expect(m.save).not.toHaveBeenCalled();
    });
    it('edits the description in place and saves only it on blur while preserving the processing draft', async () => {
        m.save.mockResolvedValue({ operationId: 'description', detail: { ...issue(), version: 4, description: '更新后的描述' } });
        mount();
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '保留处理草稿' } });
        fireEvent.click(screen.getByRole('button', { name: '编辑反馈描述' }));
        const editor = within(document.querySelector<HTMLElement>('.detail-description-editor')!).getByRole('textbox', { name: '富文本内容' });
        fireEvent.change(editor, { target: { value: '更新后的描述' } });
        fireEvent.blur(editor);
        await screen.findByText('更新后的描述');
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, description: '更新后的描述' });
        expect(document.querySelector('.detail-description-editor')).toBeNull();
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('保留处理草稿');
    });
    it('cancels description editing without submitting or adding a whole basic-information form', () => {
        mount();
        fireEvent.keyDown(screen.getByRole('button', { name: '编辑反馈描述' }), { key: 'Enter' });
        const editor = within(document.querySelector<HTMLElement>('.detail-description-editor')!).getByRole('textbox', { name: '富文本内容' });
        fireEvent.change(editor, { target: { value: '临时描述' } });
        fireEvent.keyDown(editor, { key: 'Escape' });
        fireEvent.blur(editor);
        expect(screen.getByText('反馈描述')).toBeTruthy();
        expect(document.querySelector('.detail-description-editor')).toBeNull();
        expect(screen.queryByRole('region', { name: '编辑反馈资料' })).toBeNull();
        expect(m.save).not.toHaveBeenCalled();
    });
    it('preserves a failed inline title and retries the original request before displaying the saved title', async () => {
        m.save.mockRejectedValueOnce(new Error('标题保存网络中断')).mockResolvedValueOnce({ operationId: 'title', detail: { ...issue(), version: 4, title: '待保存标题' } });
        mount();
        fireEvent.click(screen.getByRole('button', { name: '编辑反馈标题' }));
        fireEvent.change(screen.getByRole('textbox', { name: '反馈标题' }), { target: { value: '待保存标题' } });
        fireEvent.blur(screen.getByRole('textbox', { name: '反馈标题' }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '标题保存网络中断' })));
        expect((screen.getByRole('textbox', { name: '反馈标题' }) as HTMLInputElement).value).toBe('待保存标题');
        const first = m.save.mock.calls[0];
        fireEvent.blur(screen.getByRole('textbox', { name: '反馈标题' }));
        await screen.findByRole('heading', { name: '待保存标题' });
        expect(m.save.mock.calls[1]).toEqual(first);
        expect(screen.queryByRole('textbox', { name: '反馈标题' })).toBeNull();
    });
    it('preserves an inline description during conflict review and submits it using the latest version', async () => {
        m.save.mockRejectedValueOnce({ response: { status: 409 } }).mockResolvedValueOnce({ operationId: 'description', detail: { ...issue(), version: 5, description: '我的描述' } });
        m.detail.mockResolvedValue({ ...issue(), version: 4, description: '他人更新的描述' });
        mount();
        fireEvent.click(screen.getByRole('button', { name: '编辑反馈描述' }));
        const editor = within(document.querySelector<HTMLElement>('.detail-description-editor')!).getByRole('textbox', { name: '富文本内容' });
        fireEvent.change(editor, { target: { value: '我的描述' } });
        fireEvent.blur(editor);
        fireEvent.click(await screen.findByRole('button', { name: '核对最新版本' }));
        await screen.findByText('我的描述');
        fireEvent.click(await screen.findByRole('button', { name: '重试' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(2));
        expect(m.save.mock.calls[1][1]).toEqual({ expectedVersion: 4, description: '我的描述' });
    });
    it('keeps the title and description read-only when editBasics permission is denied', () => {
        mount({ ...issue(), permissions: { editBasics: false, manageParticipants: false } });
        fireEvent.click(screen.getByRole('button', { name: '反馈标题' }));
        expect(screen.queryByRole('textbox', { name: '反馈标题' })).toBeNull();
        expect(screen.queryByRole('button', { name: '编辑反馈描述' })).toBeNull();
        expect(document.querySelector('.detail-description-editor')).toBeNull();
        expect(m.save).not.toHaveBeenCalled();
    });
    it('shows participant management only when the server grants it and preserves the node draft on save', async () => {
        const detail = { ...issue(), permissions: { editBasics: true, manageParticipants: true }, participants: [{ id: 'person-1', roleCode: 'QC', userId: 'user-1', name: '当前用户' }, { id: 'ts', roleCode: 'TS', userId: 'user-1', name: '当前用户' }] };
        m.save.mockResolvedValue({ operationId: 'people', detail: { ...detail, version: 4, participants: [detail.participants[1], { id: 'qc', roleCode: 'QC', userId: 'user-2', name: '测试同学' }] } });
        mount(detail);
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '尚未提交的根因' } });
        fireEvent.click(screen.getByRole('button', { name: '选择QC 参与人' }));
        const select = screen.getByLabelText('QC 参与人') as HTMLSelectElement;
        for (const option of select.options) option.selected = option.value === 'user-2';
        fireEvent.change(select);
        const node = within(screen.getByRole('region', { name: '节点人员与操作' }));
        expect(node.getByRole('button', { name: '选择节点负责人' }).textContent).toBe('测试同学');
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(select);
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, participants: [{ roleCode: 'TS', userId: 'user-1' }, { roleCode: 'QC', userId: 'user-2' }] });
        await waitFor(() => expect(screen.queryByLabelText('QC 参与人')).toBeNull());
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('尚未提交的根因');
        const assignee = node.getByRole('button', { name: '选择节点负责人' });
        expect(assignee.textContent).toBe('测试同学');
        expect(within(node.getByRole('group', { name: '节点操作' })).queryByRole('button', { name: '选择节点负责人' })).toBeNull();
        fireEvent.click(assignee);
        expect(node.getByRole('button', { name: '收起QC负责人选择' })).toBeTruthy();
    });
    it('keeps ticket-wide participant editing available while another stage is shown', async () => {
        const detail = { ...issue(), permissions: { editBasics: true, manageParticipants: true }, participants: [{ id: 'qc', roleCode: 'QC', userId: 'user-1', name: '当前用户' }, { id: 'ts', roleCode: 'TS', userId: 'user-2', name: '测试同学' }] };
        m.save.mockResolvedValue({ operationId: 'ts', detail: { ...detail, version: 4, participants: [detail.participants[0], { ...detail.participants[1], userId: 'user-1', name: '当前用户' }] } });
        mount(detail);
        const people = within(screen.getByRole('region', { name: '参与人员' }));
        fireEvent.click(within(screen.getByRole('region', { name: '反馈处理阶段' })).getByRole('button', { name: '确认中' }));
        const node = within(screen.getByRole('region', { name: '节点人员与操作' }));
        expect(node.getByText('测试同学')).toBeTruthy();
        expect(node.queryByRole('button', { name: '选择节点负责人' })).toBeNull();
        expect(people.getByRole('button', { name: '选择QC 参与人' })).toBeTruthy();
        fireEvent.click(people.getByRole('button', { name: '选择TS 参与人' }));
        const picker = screen.getByRole('listbox', { name: 'TS 参与人' });
        fireEvent.change(picker, { target: { value: 'user-1' } });
        expect(node.getByText('当前用户')).toBeTruthy();
        fireEvent.click(picker);
        await waitFor(() => expect(m.save).toHaveBeenCalledOnce());
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, participants: [{ roleCode: 'QC', userId: 'user-1' }, { roleCode: 'TS', userId: 'user-1' }] });
        const savedField = await people.findByRole('button', { name: '选择TS 参与人' });
        expect(within(savedField).getByRole('img', { name: '当前用户' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '返回当前节点' }));
        expect(node.getByRole('button', { name: '选择节点负责人' }).textContent).toBe('当前用户');
        expect(m.action).not.toHaveBeenCalled();
    });
    it('shows historical sites read-only while saving other attributes and preserving the node draft', async () => {
        const attributes = { site: ['主站', '日本站'], businessModule: '订单', collaborationBusinessIds: ['business-2'], clientTypes: ['BE'], tagIds: ['tag-1'] };
        const detail = { ...issue(), businessId: 'business-1', attributes };
        const next = { ...attributes, tagIds: ['其他'] };
        m.save.mockResolvedValue({ operationId: 'tag', detail: { ...detail, version: 4, attributes: next } });
        mount(detail);
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '尚未提交的根因' } });
        const properties = within(screen.getByRole('region', { name: '属性' }));
        expect(properties.queryByRole('button', { name: /(?:选择|编辑)所属站点/ })).toBeNull();
        const siteRow = properties.getByText('所属站点', { exact: true }).parentElement!;
        expect(siteRow.textContent).toContain('主站');
        expect(siteRow.textContent).toContain('日本站');
        fireEvent.click(siteRow);
        expect(screen.queryByPlaceholderText('搜索站点')).toBeNull();
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(properties.getByRole('button', { name: '选择反馈单打标' }));
        fireEvent.change(screen.getByLabelText('反馈单打标'), { target: { value: '其他' } });
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, attributes: next });
        await waitFor(() => expect(properties.getByRole('button', { name: '选择反馈单打标' }).textContent).toContain('其他'));
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('尚未提交的根因');
    });
    it('confirms a date and time with a narrow user-information patch and displays the saved result', async () => {
        const occurredAt = '2026-10-16 10:40:50';
        const detail = { ...issue(), userInfo: { uid: '123', chain: 'Gate chain', occurredAt: '2026-10-12 09:30:15' } };
        m.save.mockResolvedValue({ operationId: 'date', detail: { ...detail, version: 4, userInfo: { ...detail.userInfo, occurredAt } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择日期时间' }));
        fireEvent.click(screen.getByRole('gridcell', { name: '16' }));
        fireEvent.click(screen.getAllByRole('option', { name: '10' })[0]);
        fireEvent.click(screen.getAllByRole('option', { name: '40' })[0]);
        fireEvent.click(screen.getAllByRole('option', { name: '50' })[1]);
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确定' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledOnce());
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, userInfo: { occurredAt } });
        await waitFor(() => expect(screen.getByRole('button', { name: '选择日期时间' }).textContent).toContain(occurredAt));
        expect(screen.getByRole('button', { name: '编辑链' }).textContent).toContain('Gate chain');
    });
    it('patches user information on blur and cancels edits with Escape', async () => {
        const detail = { ...issue(), userInfo: { uid: '123', chain: 'Gate chain' } };
        m.save.mockResolvedValue({ operationId: 'uid', detail: { ...detail, version: 4, userInfo: { ...detail.userInfo, uid: '999' } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '编辑用户 UID' }));
        const input = screen.getByRole('textbox', { name: '用户 UID' });
        fireEvent.change(input, { target: { value: '999' } });
        fireEvent.blur(input);
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, userInfo: { uid: '999' } });
        await waitFor(() => expect(screen.queryByRole('textbox', { name: '用户 UID' })).toBeNull());
        fireEvent.click(screen.getByRole('button', { name: '编辑链' }));
        const chain = screen.getByRole('textbox', { name: '链' });
        fireEvent.change(chain, { target: { value: '取消的修改' } });
        fireEvent.keyDown(chain, { key: 'Escape' });
        expect(screen.queryByRole('textbox', { name: '链' })).toBeNull();
        expect(screen.getByText('Gate chain')).toBeTruthy();
        expect(m.save).toHaveBeenCalledTimes(1);
    });
    it('saves the new lead business and removes it from collaboration without changing other attributes', async () => {
        const attributes = { site: '主站', businessModule: '订单', collaborationBusinessIds: ['business-2'], clientTypes: ['BE'], tagIds: ['tag-1'] };
        const detail = { ...issue(), businessId: 'business-1', attributes };
        m.save.mockResolvedValue({ operationId: 'business', detail: { ...detail, version: 4, businessId: 'business-2', attributes: { ...attributes, businessModule: '', businessModuleId: undefined, collaborationBusinessIds: [] } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务线' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包业务' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, businessId: 'business-2', attributes: { ...attributes, businessModule: '', businessModuleId: undefined, collaborationBusinessIds: [] } });
        await waitFor(() => expect(screen.queryByLabelText('主导业务线')).toBeNull());
    });
    it('limits both business pickers to the feedback space when the shared API returns all spaces', async () => {
        const api = await vi.importActual<typeof import('@/api/parentBusinessApi')>('@/api/parentBusinessApi');
        const tree = [
            { id: 'space-1', name: '当前空间', status: 'ACTIVE', businesses: [{ id: 'business-1', name: '本空间业务', status: 'ACTIVE' }] },
            { id: 'foreign-space', name: '其他空间', status: 'ACTIVE', businesses: [{ id: 'foreign-business', name: '其他业务', status: 'ACTIVE' }] },
        ];
        m.businessOptions.mockImplementation(api.getSelectableBusinessTreeCascaderOptions);
        m.businessTree.mockReturnValue(tree);
        for (const label of ['主导业务线', '协作业务线']) {
            const view = mount(issue());
            fireEvent.click(screen.getByRole('button', { name: `选择${label}` }));
            const menu = within(document.querySelector<HTMLElement>('[data-cascader-panel]')!);
            expect(menu.getByRole('button', { name: '当前空间' })).toBeTruthy();
            expect(menu.queryByRole('button', { name: '其他空间' })).toBeNull();
            expect(menu.queryByRole('button', { name: '其他业务' })).toBeNull();
            view.unmount();
        }
    });
    it('navigates the requirement business tree and saves only the selected lead business id', async () => {
        nestedBusinessOptions();
        const attributes = { site: '主站', businessModule: '订单', collaborationBusinessIds: ['business-2-child'], clientTypes: ['BE'], tagIds: ['tag-1'] };
        const detail = { ...issue(), businessId: 'business-1', attributes };
        m.save.mockResolvedValue({ operationId: 'business', detail: { ...detail, version: 4, businessId: 'business-2-child', attributes: { ...attributes, businessModule: '', businessModuleId: undefined, collaborationBusinessIds: [] } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务线' }));
        expect(screen.getByPlaceholderText('搜索业务线')).toBeTruthy();
        // 空间节点用于展开路径，不可提交为业务线；不能将导航按钮视为禁用。
        expect((businessMenu().getByRole('button', { name: '业务空间' }) as HTMLButtonElement).disabled).toBe(false);
        fireEvent.click(businessMenu().getByRole('button', { name: '业务空间' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '停用业务' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包业务' }));
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包子业务' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, businessId: 'business-2-child', attributes: { ...attributes, businessModule: '', businessModuleId: undefined, collaborationBusinessIds: [] } });
        await waitFor(() => expect(screen.getByRole('button', { name: '选择主导业务线' }).textContent).toContain('钱包子业务'));
    });
    it('selects multiple collaboration businesses in the tree, preserves children of the lead and commits on dismiss', async () => {
        nestedBusinessOptions();
        const attributes = { site: '主站', businessModule: '订单', collaborationBusinessIds: [], clientTypes: ['BE'], tagIds: ['tag-1'] };
        const detail = { ...issue(), businessId: 'business-1', attributes };
        const nextIds = ['business-1-child', 'business-2-child'];
        m.save.mockResolvedValue({ operationId: 'collaboration', detail: { ...detail, version: 4, attributes: { ...attributes, collaborationBusinessIds: nextIds } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择协作业务线' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '业务空间' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '交易业务' }));
        // 主导业务不可重复选择，但仍需展开以选择其子业务。
        expect(businessMenu().getByRole('button', { name: '交易业务' }).getAttribute('data-selected')).not.toBe('true');
        fireEvent.click(businessMenu().getByRole('button', { name: '交易子业务' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包业务' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包业务' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包子业务' }));
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '收起协作业务线选择' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, attributes: { ...attributes, collaborationBusinessIds: nextIds } });
    });
    it('does not save an unchanged collaboration tree and allows removing the final selection', async () => {
        nestedBusinessOptions();
        const attributes = { site: '主站', businessModule: '订单', collaborationBusinessIds: ['business-2-child'], clientTypes: ['BE'], tagIds: ['tag-1'] };
        const detail = { ...issue(), businessId: 'business-1', attributes };
        m.save.mockResolvedValue({ operationId: 'clear-collaboration', detail: { ...detail, version: 4, attributes: { ...attributes, collaborationBusinessIds: [] } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择协作业务线' }));
        fireEvent.click(screen.getByRole('button', { name: '收起协作业务线选择' }));
        await waitFor(() => expect(screen.getByRole('button', { name: '选择协作业务线' })).toBeTruthy());
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '选择协作业务线' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包子业务' }));
        fireEvent.click(screen.getByRole('button', { name: '收起协作业务线选择' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, attributes: { ...attributes, collaborationBusinessIds: [] } });
    });
    it('cancels a collaboration tree draft with Escape without closing or saving the feedback', () => {
        nestedBusinessOptions();
        mount({ ...issue(), businessId: 'business-1' });
        fireEvent.click(screen.getByRole('button', { name: '选择协作业务线' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '业务空间' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包业务' }));
        fireEvent.keyDown(screen.getByRole('button', { name: '收起协作业务线选择' }), { key: 'Escape' });
        expect(screen.getByRole('button', { name: '选择协作业务线' })).toBeTruthy();
        expect(screen.getByRole('banner')).toBeTruthy();
        expect(m.save).not.toHaveBeenCalled();
    });
    it('retains the selected lead business after a failed save and retries the identical request', async () => {
        nestedBusinessOptions();
        const detail = { ...issue(), businessId: 'business-1' };
        m.save.mockRejectedValueOnce(new Error('业务线保存失败')).mockResolvedValueOnce({ operationId: 'business', detail: { ...detail, version: 4, businessId: 'business-2-child' } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择主导业务线' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包业务' }));
        fireEvent.click(businessMenu().getByRole('button', { name: '钱包子业务' }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '业务线保存失败' })));
        expect(screen.queryByText('业务线保存失败')).toBeNull();
        expect(screen.getByRole('button', { name: '重试保存' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '选择主导业务线' })).toBeTruthy();
        const first = m.save.mock.calls[0];
        expect(first[1].businessId).toBe('business-2-child');
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(2));
        expect(m.save.mock.calls[1]).toEqual(first);
        await waitFor(() => expect(screen.getByRole('button', { name: '选择主导业务线' }).textContent).toContain('钱包子业务'));
    });
    it('retains an inline edit after network failure and applies the exact saved value after retry', async () => {
        const detail = { ...issue(), userInfo: { uid: '123' } };
        m.save.mockRejectedValueOnce(new Error('网络中断')).mockResolvedValueOnce({ operationId: 'uid', detail: { ...detail, version: 4, userInfo: { uid: '999' } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '编辑用户 UID' }));
        const input = screen.getByRole('textbox', { name: '用户 UID' });
        fireEvent.change(input, { target: { value: '999' } });
        fireEvent.blur(input);
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '网络中断' })));
        expect((screen.getByRole('textbox', { name: '用户 UID' }) as HTMLInputElement).value).toBe('999');
        const first = m.save.mock.calls[0];
        fireEvent.blur(screen.getByRole('textbox', { name: '用户 UID' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(2));
        expect(m.save.mock.calls[1]).toEqual(first);
        await waitFor(() => expect(screen.queryByRole('textbox', { name: '用户 UID' })).toBeNull());
        expect(screen.getByText('999')).toBeTruthy();
    });
    it('keeps sidebar values read-only without permissions', () => {
        mount({ ...issue(), permissions: { editBasics: false, manageParticipants: false } });
        expect(screen.queryByRole('button', { name: '选择所属站点' })).toBeNull();
        expect(screen.getByRole('button', { name: '编辑用户 UID' }).hasAttribute('disabled')).toBe(true);
        expect(screen.queryByRole('button', { name: '选择QC 参与人' })).toBeNull();
        expect(screen.getByRole('button', { name: '选择主导业务线' }).hasAttribute('disabled')).toBe(true);
        expect(screen.queryByRole('button', { name: '选择协作业务线' })).toBeNull();
        fireEvent.click(screen.getByText('所属站点', { exact: true }));
        expect(screen.queryByRole('textbox', { name: '所属站点' })).toBeNull();
        expect(m.save).not.toHaveBeenCalled();
    });
    it('commits multiple clients when the picker closes and keeps required selections from being emptied', async () => {
        const attributes = { site: '主站', businessModule: '订单', collaborationBusinessIds: [], clientTypes: ['BE'], tagIds: ['tag-1'] };
        const detail = { ...issue(), businessId: 'business-1', attributes };
        m.save.mockResolvedValue({ operationId: 'clients', detail: { ...detail, version: 4, attributes: { ...attributes, clientTypes: ['FE', 'BE'] } } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '选择所属端' }));
        const select = screen.getByLabelText('所属端') as HTMLSelectElement;
        for (const option of select.options) option.selected = ['FE', 'BE'].includes(option.value);
        fireEvent.change(select);
        expect(m.save).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '收起所属端选择' }));
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
        expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, attributes: { ...attributes, clientTypes: ['FE', 'BE'] } });
        await waitFor(() => expect(screen.queryByLabelText('所属端')).toBeNull());
        fireEvent.click(screen.getByRole('button', { name: '选择所属端' }));
        const empty = screen.getByLabelText('所属端') as HTMLSelectElement;
        for (const option of empty.options) option.selected = false;
        fireEvent.change(empty);
        fireEvent.click(screen.getByRole('button', { name: '收起所属端选择' }));
        await screen.findByText('请至少选择一项');
        expect(m.save).toHaveBeenCalledTimes(1);
        fireEvent.keyDown(empty, { key: 'Escape' });
        expect(screen.queryByLabelText('所属端')).toBeNull();
    });
    it('preserves the inline value after a version conflict and writes using the reviewed version', async () => {
        const detail = { ...issue(), userInfo: { uid: '123' } };
        m.save.mockRejectedValueOnce({ response: { status: 409 } }).mockResolvedValueOnce({ operationId: 'uid', detail: { ...detail, version: 5, userInfo: { uid: '999' } } });
        m.detail.mockResolvedValue({ ...detail, version: 4, userInfo: { uid: '777' } });
        mount(detail);
        fireEvent.click(screen.getByRole('button', { name: '编辑用户 UID' }));
        const input = screen.getByRole('textbox', { name: '用户 UID' });
        fireEvent.change(input, { target: { value: '999' } });
        fireEvent.blur(input);
        await screen.findByRole('button', { name: '核对最新版本' });
        expect((input as HTMLInputElement).value).toBe('999');
        expect(input.hasAttribute('disabled')).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '核对最新版本' }));
        fireEvent.blur(input);
        await waitFor(() => expect(m.save).toHaveBeenCalledTimes(2));
        expect(m.save.mock.calls[1][1]).toEqual({ expectedVersion: 4, userInfo: { uid: '999' } });
        await waitFor(() => expect(screen.queryByRole('textbox', { name: '用户 UID' })).toBeNull());
    });
    it('uses the entire existing requirement create module with only feedbackId added', () => {
        mount(suggestion());
        fireEvent.click(screen.getByRole('button', { name: '关联已有需求或新建需求' }));
        fireEvent.click(screen.getByRole('tab', { name: '新建需求' }));
        expect(screen.getByText('原完整新建需求模块')).toBeTruthy();
        expect(m.createProps.mock.calls[m.createProps.mock.calls.length - 1]?.[0]).toMatchObject({ embedded: true, navigateAfterCreated: false, spaceId: 'space-1', feedbackId: 'feedback-1' });
        expect(m.createProps.mock.calls[m.createProps.mock.calls.length - 1]?.[0].initialValues).toBeUndefined();
    });
    it('shows the compact Bug table and opens the independent association drawer from its plus action', async () => {
        const link = { id: 'link-1', targetType: 'bug' as const, targetId: 'bug-1', source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '已关联问题', status: 'closed' };
        mount({ ...issue(), links: [link] });
        const outer = within(screen.getByRole('region', { name: '关联对象' }));
        const table = outer.getByRole('table');
        expect(within(table).getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual(['编号', '标题', '状态', '操作']);
        expect(table.className).toContain('border-separate');
        expect(outer.getByRole('button', { name: '关联 Bug' }).className).toContain('detail-section-action-button');
        expect(outer.queryByRole('button', { name: '搜索缺陷' })).toBeNull();
        expect(outer.queryByRole('button', { name: '关联已有 Bug 或新建 Bug' })).toBeNull();
        expect(outer.getByRole('link', { name: 'BUG-1 已关联问题' })).toBeTruthy();
        expect(outer.queryByRole('textbox')).toBeNull();
        expect(outer.queryByRole('combobox')).toBeNull();
        expect(outer.queryByRole('button', { name: '解除关联' })).toBeNull();
        expect(outer.queryByRole('button', { name: '新建 Bug' })).toBeNull();
        expect(m.search).not.toHaveBeenCalled();
        fireEvent.click(outer.getByRole('button', { name: '关联 Bug' }));
        const dialog = within(screen.getByRole('dialog'));
        expect(dialog.getByRole('textbox', { name: '搜索 Bug' })).toBeTruthy();
        expect(dialog.getByRole('tab', { name: '关联已有 Bug' }).getAttribute('aria-selected')).toBe('true');
        expect(dialog.getByRole('checkbox', { name: '选择 Bug BUG-1' }).getAttribute('checked')).not.toBeNull();
        await waitFor(() => expect(m.search).toHaveBeenCalledWith(expect.objectContaining({ entity: 'bug', spaceId: 'space-1', filter: { logic: 'and', children: [] } })));
        fireEvent.click(dialog.getByRole('button', { name: '取消' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(m.link).not.toHaveBeenCalled();
    });
    it('loads current assignees for linked Bugs outside the candidate page and never reads inaccessible targets', async () => {
        const links = [
            { id: 'link-1', targetId: 'bug-old', targetType: 'bug' as const, source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '旧关联问题' },
            { id: 'link-2', targetId: 'secret', targetType: 'bug' as const, source: 'existing' as const, canOpen: false },
        ];
        m.bugDetail.mockResolvedValue({ id: 'bug-old', assignees: [{ userId: 'inactive-user', userName: '历史经办人', avatarUrl: '/old-assignee.png' }] });
        mount({ ...issue(), links });
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        await waitFor(() => expect(m.bugDetail).toHaveBeenCalledWith('bug-old'));
        const avatar = await within(screen.getByRole('dialog')).findByRole('img', { name: '历史经办人' });
        expect(avatar).toBeTruthy();
        expect(m.bugDetail).not.toHaveBeenCalledWith('secret');
        expect(within(screen.getByRole('dialog')).getByRole('checkbox', { name: '选择 Bug BUG-1' }).getAttribute('checked')).not.toBeNull();
    });
    it('keeps linked rows usable when assignee details fail to load', async () => {
        m.bugDetail.mockRejectedValue(new Error('not readable'));
        mount({ ...issue(), links: [{ id: 'link-1', targetId: 'bug-old', targetType: 'bug', source: 'existing', canOpen: true, number: 'BUG-1', title: '旧关联问题' }] });
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        await waitFor(() => expect(m.bugDetail).toHaveBeenCalledWith('bug-old'));
        expect(within(screen.getByRole('dialog')).getByRole('checkbox', { name: '选择 Bug BUG-1' }).hasAttribute('disabled')).toBe(false);
    });
    it('keeps the four Bug columns and the plus entry when no Bug is linked', () => {
        mount(issue());
        const outer = within(screen.getByRole('region', { name: '关联对象' }));
        expect(outer.getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual(['编号', '标题', '状态', '操作']);
        expect(outer.getByText('暂无关联 BUG')).toBeTruthy();
        expect(outer.getByRole('button', { name: '关联 Bug' })).toBeTruthy();
        expect(m.search).not.toHaveBeenCalled();
    });
    it('opens association from a collapsed Bug section and preserves the feedback draft', async () => {
        mount(issue());
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '待提交根因' } });
        fireEvent.click(screen.getByRole('button', { name: '折叠BUG' }));
        await waitFor(() => expect(within(screen.getByRole('region', { name: '关联对象' })).queryByRole('table')).toBeNull());
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        expect(screen.getByRole('dialog')).toBeTruthy();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(within(screen.getByRole('region', { name: '关联对象' })).getByRole('table')).toBeTruthy();
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('待提交根因');
        expect(m.save).not.toHaveBeenCalled();
        expect(m.action).not.toHaveBeenCalled();
    });
    it('unlinks only the selected Bug from its row and retains the current node draft', async () => {
        const link = { id: 'link-1', targetType: 'bug' as const, targetId: 'bug-1', source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '已关联问题', status: 'closed' };
        m.unlink.mockResolvedValue({ detail: { ...issue(), version: 4, links: [] } });
        mount({ ...issue(), links: [link] });
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '待提交根因' } });
        fireEvent.click(screen.getByRole('button', { name: '解除关联 Bug BUG-1' }));
        await screen.findByText('暂无关联 BUG');
        expect(m.unlink).toHaveBeenCalledWith('feedback-1', 'link-1', 3, expect.any(String));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('待提交根因');
        expect(m.link).not.toHaveBeenCalled();
        expect(m.action).not.toHaveBeenCalled();
    });
    it('retains a Bug row after unlink failure and retries the exact write', async () => {
        const link = { id: 'link-1', targetType: 'bug' as const, targetId: 'bug-1', source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '已关联问题' };
        m.unlink.mockRejectedValueOnce(new Error('解除关联失败')).mockResolvedValueOnce({ detail: { ...issue(), version: 4, links: [] } });
        mount({ ...issue(), links: [link] });
        fireEvent.click(screen.getByRole('button', { name: '解除关联 Bug BUG-1' }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '解除关联失败' })));
        expect(screen.queryByText('解除关联失败')).toBeNull();
        expect(screen.getByRole('link', { name: 'BUG-1 已关联问题' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '关联 Bug' }).hasAttribute('disabled')).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '解除关联 Bug BUG-1' }));
        await screen.findByText('暂无关联 BUG');
        expect(m.unlink.mock.calls[1]).toEqual(m.unlink.mock.calls[0]);
    });
    it('hides Bug association operations without edit permission and masks inaccessible targets', () => {
        const links = [{ id: 'link-1', targetType: 'bug' as const, targetId: 'secret', source: 'existing' as const, canOpen: false, number: 'BUG-SECRET', title: '保密问题', status: 'closed' }];
        mount({ ...issue(), permissions: { editBasics: false, manageParticipants: false }, links });
        const outer = within(screen.getByRole('region', { name: '关联对象' }));
        expect(outer.getByText('暂无访问权限')).toBeTruthy();
        expect(outer.queryByText('BUG-SECRET')).toBeNull();
        expect(outer.queryByText('保密问题')).toBeNull();
        expect(outer.queryByText('已关闭')).toBeNull();
        expect(outer.queryByRole('link')).toBeNull();
        expect(outer.queryByRole('button', { name: '关联 Bug' })).toBeNull();
        expect(outer.queryByRole('button', { name: /解除关联/ })).toBeNull();
        expect(m.search).not.toHaveBeenCalled();
    });
    it('confirms multiple existing Bugs in order using each returned version and preserves the current node draft', async () => {
        const first = { id: 'link-1', targetType: 'bug' as const, targetId: 'bug-1', source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '第一个 Bug', status: 'new' };
        const second = { ...first, id: 'link-2', targetId: 'bug-2', number: 'BUG-2', title: '第二个 Bug' };
        m.search.mockResolvedValue({ entity: 'bug', items: [{ id: 'bug-1', bugNo: 'BUG-1', title: first.title }, { id: 'bug-2', bugNo: 'BUG-2', title: second.title }], pagination: { page: 1, pageSize: 30, total: 2, hasMore: false } });
        m.link.mockResolvedValueOnce({ operationId: 'one', detail: { ...issue(), version: 4, links: [first] } }).mockResolvedValueOnce({ operationId: 'two', detail: { ...issue(), version: 5, links: [first, second] } });
        mount();
        fireEvent.change(screen.getByRole('textbox', { name: '富文本内容' }), { target: { value: '尚未提交的处理意见' } });
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择 Bug BUG-1' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择 Bug BUG-2' }));
        expect(m.link).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.link.mock.calls.map((call) => call[1])).toEqual([{ targetType: 'bug', targetId: 'bug-1', expectedVersion: 3 }, { targetType: 'bug', targetId: 'bug-2', expectedVersion: 4 }]);
        expect(screen.getByRole('link', { name: 'BUG-1 第一个 Bug' })).toBeTruthy();
        expect(screen.getByRole('link', { name: 'BUG-2 第二个 Bug' })).toBeTruthy();
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('尚未提交的处理意见');
    });
    it('removes a linked Bug only after unchecking it and confirming inside the dialog', async () => {
        const link = { id: 'link-1', targetType: 'bug' as const, targetId: 'bug-1', source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '已关联问题' };
        m.unlink.mockResolvedValue({ operationId: 'unlink', detail: { ...issue(), version: 4, links: [] } });
        mount({ ...issue(), links: [link] });
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择 Bug BUG-1' }));
        expect(m.unlink).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.unlink).toHaveBeenCalledWith('feedback-1', 'link-1', 3, expect.any(String));
        expect(screen.queryByRole('link', { name: 'BUG-1 已关联问题' })).toBeNull();
    });
    it.each(['requirement', 'bug'] as const)('allows unlinking an inaccessible or deleted %s without exposing its fields', async (targetType) => {
        const base = targetType === 'requirement' ? suggestion() : issue();
        const link = { id: 'link-deleted', targetType, targetId: 'deleted-target', source: 'existing' as const, canOpen: false };
        m.search.mockResolvedValue({ items: [{ id: link.targetId, title: '旧缓存标题' }], pagination: { hasMore: false } });
        m.unlink.mockResolvedValue({ detail: { ...base, version: 4, links: [] } });
        mount({ ...base, links: [link] });
        fireEvent.click(screen.getByRole('button', { name: targetType === 'requirement' ? '关联已有需求或新建需求' : '关联 Bug' }));
        const dialog = within(screen.getByRole('dialog'));
        const label = targetType === 'bug' ? 'Bug' : '需求';
        const saved = within(dialog.getByRole('group', { name: `已关联${label}` }));
        const checkbox = saved.getByRole('checkbox', { name: /暂无访问权限/ });
        await waitFor(() => expect(m.search).toHaveBeenCalled());
        expect(within(dialog.getByRole('group', { name: `可关联${label}列表` })).queryByRole('checkbox')).toBeNull();
        expect(dialog.queryByText('旧缓存标题')).toBeNull();
        expect(checkbox.hasAttribute('disabled')).toBe(false);
        fireEvent.click(checkbox);
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.unlink).toHaveBeenCalledWith('feedback-1', 'link-deleted', 3, expect.any(String));
        expect(m.link).not.toHaveBeenCalled();
    });
    it('retries only the failed association with the same request and key after a partial success', async () => {
        const first = { id: 'link-1', targetType: 'bug' as const, targetId: 'bug-1', source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '第一个 Bug' };
        const second = { ...first, id: 'link-2', targetId: 'bug-2', number: 'BUG-2', title: '第二个 Bug' };
        m.search.mockResolvedValue({ entity: 'bug', items: [{ id: 'bug-1', bugNo: 'BUG-1', title: first.title }, { id: 'bug-2', bugNo: 'BUG-2', title: second.title }], pagination: { page: 1, pageSize: 30, total: 2, hasMore: false } });
        m.link.mockResolvedValueOnce({ operationId: 'one', detail: { ...issue(), version: 4, links: [first] } }).mockRejectedValueOnce(new Error('关联网络中断')).mockResolvedValueOnce({ operationId: 'two', detail: { ...issue(), version: 5, links: [first, second] } });
        mount();
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择 Bug BUG-1' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择 Bug BUG-2' }));
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '关联网络中断' })));
        expect(within(screen.getByRole('dialog')).queryByText(/上次关联操作的结果尚未确认/)).toBeNull();
        const failed = m.link.mock.calls[1];
        fireEvent.click(screen.getByRole('button', { name: '重试关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.link).toHaveBeenCalledTimes(3);
        expect(m.link.mock.calls[2]).toEqual(failed);
        expect(m.link.mock.calls[2][1]).toMatchObject({ targetId: 'bug-2', expectedVersion: 4 });
    });
    it('refreshes candidates and clears a selection that lost permission before saving', async () => {
        const allowed = { id: 'bug-keep', bugNo: 'BUG-2', title: '仍可关联' };
        const first = { items: [{ id: 'bug-revoked', bugNo: 'BUG-1', title: '权限已收回' }, allowed], pagination: { hasMore: false } };
        m.search.mockResolvedValueOnce(first).mockResolvedValue({ ...first, items: [allowed] });
        m.link.mockRejectedValueOnce({ response: { status: 403 } });
        mount(issue());
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        const dialog = within(screen.getByRole('dialog'));
        fireEvent.click(await dialog.findByRole('checkbox', { name: '选择 Bug BUG-1' }));
        fireEvent.click(dialog.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(dialog.queryByRole('checkbox', { name: '选择 Bug BUG-1' })).toBeNull());
        await waitFor(() => expect(dialog.getByRole('checkbox', { name: '选择 Bug BUG-2' }).hasAttribute('disabled')).toBe(false));
        expect(dialog.getByRole('button', { name: '确认关联' }).hasAttribute('disabled')).toBe(true);
        expect(m.link).toHaveBeenCalledTimes(1);
    });
    it('allows fixing associations after a failed submission without replaying that submission', async () => {
        m.action.mockRejectedValueOnce(Object.assign(new Error('提交失败'), { status: 500 }));
        const linked = { id: 'link-1', targetType: 'bug' as const, targetId: 'bug-1', source: 'existing' as const, canOpen: true, number: 'BUG-1', title: '用于修复的 Bug' };
        m.search.mockResolvedValue({ entity: 'bug', items: [{ id: 'bug-1', bugNo: 'BUG-1', title: linked.title }], pagination: { page: 1, pageSize: 30, total: 1, hasMore: false } });
        m.link.mockResolvedValueOnce({ detail: { ...issue(), version: 4, links: [linked] } });
        mount();
        fireEvent.click(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ message: '提交失败' })));
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择 Bug BUG-1' }));
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.link).toHaveBeenCalledTimes(1);
        expect(m.action).toHaveBeenCalledTimes(1);
        expect(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ }).hasAttribute('disabled')).toBe(false);
    });
    it('keeps concurrent links when reviewing a conflict before confirming the selected Bug', async () => {
        const other = { id: 'link-other', targetType: 'bug' as const, targetId: 'bug-other', source: 'existing' as const, canOpen: true, number: 'BUG-3', title: '其他人关联的 Bug' };
        const selected = { ...other, id: 'link-1', targetId: 'bug-1', number: 'BUG-1', title: '选中的 Bug' };
        m.search.mockResolvedValue({ entity: 'bug', items: [{ id: 'bug-1', bugNo: 'BUG-1', title: selected.title }], pagination: { page: 1, pageSize: 30, total: 1, hasMore: false } });
        m.link.mockRejectedValueOnce({ response: { status: 409 } }).mockResolvedValueOnce({ operationId: 'link', detail: { ...issue(), version: 5, links: [other, selected] } });
        m.detail.mockResolvedValue({ ...issue(), version: 4, links: [other] });
        mount();
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择 Bug BUG-1' }));
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        const dialog = within(screen.getByRole('dialog'));
        fireEvent.click(await dialog.findByRole('button', { name: '核对最新版本' }));
        expect((dialog.getByRole('checkbox', { name: '选择 Bug BUG-3' }) as HTMLInputElement).checked).toBe(true);
        fireEvent.click(dialog.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.link.mock.calls[1][1]).toEqual({ targetType: 'bug', targetId: 'bug-1', expectedVersion: 4 });
        expect(m.unlink).not.toHaveBeenCalled();
    });
    it('removes a linked requirement only after unchecking it and confirming inside the dialog', async () => {
        const link = { id: 'link-1', targetType: 'requirement' as const, targetId: 'req-1', source: 'existing' as const, canOpen: true, number: 'REQ-1', title: '已关联问题' };
        m.unlink.mockResolvedValue({ operationId: 'unlink', detail: { ...suggestion(), version: 4, links: [] } });
        mount({ ...suggestion(), links: [link] });
        fireEvent.click(screen.getByRole('button', { name: '关联已有需求或新建需求' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择需求 REQ-1' }));
        expect(m.unlink).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.unlink).toHaveBeenCalledWith('feedback-1', 'link-1', 3, expect.any(String));
        expect(screen.queryByRole('link', { name: 'REQ-1 已关联问题' })).toBeNull();
    });
    it('retries only the failed association with the same request and key after a partial success', async () => {
        const first = { id: 'link-1', targetType: 'requirement' as const, targetId: 'req-1', source: 'existing' as const, canOpen: true, number: 'REQ-1', title: '第一个 requirement' };
        const second = { ...first, id: 'link-2', targetId: 'req-2', number: 'REQ-2', title: '第二个 requirement' };
        m.search.mockResolvedValue({ entity: 'requirement', items: [{ id: 'req-1', requirement_no: 'REQ-1', title: first.title }, { id: 'req-2', requirement_no: 'REQ-2', title: second.title }], pagination: { page: 1, pageSize: 30, total: 2, hasMore: false } });
        m.link.mockResolvedValueOnce({ operationId: 'one', detail: { ...suggestion(), version: 4, links: [first] } }).mockRejectedValueOnce(new Error('关联网络中断')).mockResolvedValueOnce({ operationId: 'two', detail: { ...suggestion(), version: 5, links: [first, second] } });
        mount(suggestion());
        fireEvent.click(screen.getByRole('button', { name: '关联已有需求或新建需求' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择需求 REQ-1' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择需求 REQ-2' }));
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', message: '关联网络中断' })));
        expect(within(screen.getByRole('dialog')).queryByText(/上次关联操作的结果尚未确认/)).toBeNull();
        const failed = m.link.mock.calls[1];
        fireEvent.click(screen.getByRole('button', { name: '重试关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.link).toHaveBeenCalledTimes(3);
        expect(m.link.mock.calls[2]).toEqual(failed);
        expect(m.link.mock.calls[2][1]).toMatchObject({ targetId: 'req-2', expectedVersion: 4 });
    });
    it('keeps concurrent links when reviewing a conflict before confirming the selected requirement', async () => {
        const other = { id: 'link-other', targetType: 'requirement' as const, targetId: 'req-other', source: 'existing' as const, canOpen: true, number: 'REQ-3', title: '其他人关联的 requirement' };
        const selected = { ...other, id: 'link-1', targetId: 'req-1', number: 'REQ-1', title: '选中的 requirement' };
        m.search.mockResolvedValue({ entity: 'requirement', items: [{ id: 'req-1', requirement_no: 'REQ-1', title: selected.title }], pagination: { page: 1, pageSize: 30, total: 1, hasMore: false } });
        m.link.mockRejectedValueOnce({ response: { status: 409 } }).mockResolvedValueOnce({ operationId: 'link', detail: { ...suggestion(), version: 5, links: [other, selected] } });
        m.detail.mockResolvedValue({ ...suggestion(), version: 4, links: [other] });
        mount(suggestion());
        fireEvent.click(screen.getByRole('button', { name: '关联已有需求或新建需求' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择需求 REQ-1' }));
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        const dialog = within(screen.getByRole('dialog'));
        fireEvent.click(await dialog.findByRole('button', { name: '核对最新版本' }));
        expect((dialog.getByRole('checkbox', { name: '选择需求 REQ-3' }) as HTMLInputElement).checked).toBe(true);
        fireEvent.click(dialog.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.link.mock.calls[1][1]).toEqual({ targetType: 'requirement', targetId: 'req-1', expectedVersion: 4 });
        expect(m.unlink).not.toHaveBeenCalled();
    });
    it('uses the complete Bug create module inside the association dialog and displays its linked result', async () => {
        mount();
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        fireEvent.click(screen.getByRole('tab', { name: '新建 Bug' }));
        expect(within(screen.getByRole('dialog')).getByText('原完整新建 Bug 模块')).toBeTruthy();
        const props = m.bugCreateProps.mock.calls[m.bugCreateProps.mock.calls.length - 1]?.[0];
        expect(props).toMatchObject({ open: true, embedded: true, spaceId: 'space-1', feedbackContext: { id: 'feedback-1', version: 3 } });
        act(() => props.onSubmittingChange(true));
        expect(screen.getByRole('tab', { name: '关联已有 Bug' }).hasAttribute('disabled')).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '关闭关联 Bug' }));
        expect(screen.getByRole('dialog')).toBeTruthy();
        act(() => props.onSubmittingChange(false));
        fireEvent.click(screen.getByRole('tab', { name: '关联已有 Bug' }));
        expect(screen.getByRole('textbox', { name: '搜索 Bug' })).toBeTruthy();
        // 切换模式时保留原表单实例；再次进入不会新建一张表单。
        expect(screen.getByText('原完整新建 Bug 模块').parentElement?.hasAttribute('hidden')).toBe(true);
        fireEvent.click(screen.getByRole('tab', { name: '新建 Bug' }));
        const link = { id: 'created', targetType: 'bug' as const, targetId: 'bug-new', source: 'created' as const, canOpen: true, number: 'BUG-4', title: '新建的 Bug' };
        act(() => { props.feedbackContext.onLinked({ ...issue(), version: 4, links: [link] }); props.onClose(); });
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(screen.getByRole('link', { name: 'BUG-4 新建的 Bug' })).toBeTruthy();
        expect(m.link).not.toHaveBeenCalled();
    });
    it('supports loading more and searching by title or Bug number within the current space', async () => {
        m.search.mockImplementation(async (input) => ({ entity: 'bug', items: [{ id: `bug-${input.page}`, bugNo: `BUG-${input.page}`, title: `第${input.page}条 Bug` }], pagination: { page: input.page, pageSize: 30, total: 31, hasMore: input.page === 1 } }));
        mount();
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        await screen.findByRole('checkbox', { name: '选择 Bug BUG-1' });
        fireEvent.click(screen.getByRole('button', { name: '加载更多' }));
        await screen.findByRole('checkbox', { name: '选择 Bug BUG-2' });
        expect(m.search.mock.calls[1][0]).toMatchObject({ spaceId: 'space-1', entity: 'bug', page: 2 });
        fireEvent.change(screen.getByRole('textbox', { name: '搜索 Bug' }), { target: { value: 'BUG-1' } });
        await waitFor(() => expect(m.search).toHaveBeenCalledWith(expect.objectContaining({ spaceId: 'space-1', filter: { logic: 'or', children: [{ field: 'title', operator: 'contains', value: 'BUG-1' }, { field: 'bug_no', operator: 'contains', value: 'BUG-1' }] } })));
    });
    it('continues Bug candidates with cursor only, preserves selection and resets pagination when searching', async () => {
        m.search.mockImplementation(async (input) => {
            if (input.page && input.cursor) throw new Error('page and cursor cannot be used together');
            const page = input.cursor === 'cursor-3' ? 3 : input.cursor === 'cursor-2' ? 2 : 1;
            return { entity: 'bug', items: [{ id: `bug-${page}`, bugNo: `BUG-${page}`, title: `第${page}条 Bug` }], pagination: { pageSize: 30, hasMore: page < 3, nextCursor: page < 3 ? `cursor-${page + 1}` : undefined } };
        });
        mount();
        fireEvent.click(screen.getByRole('button', { name: '关联 Bug' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择 Bug BUG-1' }));
        expect(m.search.mock.calls[0][0]).toMatchObject({ entity: 'bug', feedbackId: 'feedback-1', spaceId: 'space-1', page: 1, pageSize: 30 });
        expect(m.search.mock.calls[0][0]).not.toHaveProperty('cursor');
        for (const page of [2, 3]) {
            fireEvent.click(screen.getByRole('button', { name: '加载更多' }));
            await screen.findByRole('checkbox', { name: `选择 Bug BUG-${page}` });
            expect(m.search.mock.calls[page - 1][0]).toMatchObject({ entity: 'bug', feedbackId: 'feedback-1', spaceId: 'space-1', cursor: `cursor-${page}`, pageSize: 30 });
            expect(m.search.mock.calls[page - 1][0]).not.toHaveProperty('page');
            expect((screen.getByRole('checkbox', { name: '选择 Bug BUG-1' }) as HTMLInputElement).checked).toBe(true);
        }
        expect(screen.queryByRole('button', { name: '加载更多' })).toBeNull();
        expect(screen.queryByText('Bug候选加载失败')).toBeNull();
        fireEvent.change(screen.getByRole('textbox', { name: '搜索 Bug' }), { target: { value: 'BUG-1' } });
        await waitFor(() => expect(m.search).toHaveBeenCalledTimes(4));
        expect(m.search.mock.calls[3][0]).toMatchObject({ page: 1, filter: { logic: 'or', children: [{ field: 'title', operator: 'contains', value: 'BUG-1' }, { field: 'bug_no', operator: 'contains', value: 'BUG-1' }] } });
        expect(m.search.mock.calls[3][0]).not.toHaveProperty('cursor');
    });
    it.each(['COMPLETED', 'DONE'])('renders requirement links with readable completed status from %s and one association entry', (completedStatus) => {
        mount({ ...suggestion(), links: [
            { id: 'link-1', targetType: 'requirement', targetId: 'req-1', source: 'existing', canOpen: true, number: 'REQ-1', title: '已有需求', status: 'ACTIVE' },
            { id: 'link-2', targetType: 'requirement', targetId: 'req-2', source: 'existing', canOpen: true, number: 'REQ-2', title: '完成的需求', status: completedStatus },
            { id: 'link-3', targetType: 'requirement', targetId: 'secret', source: 'existing', canOpen: false, number: 'REQ-SECRET', title: '保密需求', status: 'ACTIVE' },
        ] });
        const outer = within(screen.getByRole('region', { name: '关联对象' }));
        const table = outer.getByRole('table');
        expect(table.className).toContain('border-separate');
        expect(within(table).queryByRole('columnheader', { name: '编号' })).toBeNull();
        for (const name of ['标题', '状态']) expect(within(table).getByRole('columnheader', { name })).toBeTruthy();
        expect(outer.getByRole('link', { name: 'REQ-1 已有需求' }).getAttribute('href')).toBe('/project-space/requirements/req-1?spaceId=space-1');
        expect(outer.getByText('进行中')).toBeTruthy();
        expect(outer.getByText('已完成')).toBeTruthy();
        expect(outer.getByText('暂无访问权限')).toBeTruthy();
        expect(outer.queryByText('ACTIVE')).toBeNull();
        expect(outer.queryByText('保密需求')).toBeNull();
        expect(outer.queryByRole('textbox')).toBeNull();
        expect(outer.queryByRole('combobox')).toBeNull();
        expect(outer.queryByRole('button', { name: '解除关联' })).toBeNull();
        expect(outer.queryByRole('button', { name: '新建需求' })).toBeNull();
        expect(m.search).not.toHaveBeenCalled();
        fireEvent.click(outer.getByRole('button', { name: '关联已有需求或新建需求' }));
        const dialog = within(screen.getByRole('dialog'));
        expect((dialog.getByRole('checkbox', { name: '选择需求 REQ-1' }) as HTMLInputElement).checked).toBe(true);
        fireEvent.click(dialog.getByRole('button', { name: '取消' }));
        expect(m.link).not.toHaveBeenCalled();
        expect(m.unlink).not.toHaveBeenCalled();
    });
    it('confirms multiple requirement candidates using the returned version for each operation', async () => {
        const first = { id: 'link-1', targetType: 'requirement' as const, targetId: 'req-1', source: 'existing' as const, canOpen: true, number: 'REQ-1', title: '第一个需求', status: 'ACTIVE' };
        const second = { ...first, id: 'link-2', targetId: 'req-2', number: 'REQ-2', title: '第二个需求' };
        m.search.mockResolvedValue({ items: [{ id: 'req-1', requirement_no: 'REQ-1', title: first.title, status: 'ACTIVE' }, { id: 'req-2', requirementNo: 'REQ-2', title: second.title, status: 'completed' }], pagination: { page: 1, hasMore: false } });
        m.link.mockResolvedValueOnce({ detail: { ...suggestion(), version: 4, links: [first] } }).mockResolvedValueOnce({ detail: { ...suggestion(), version: 5, links: [first, second] } });
        mount(suggestion());
        fireEvent.click(screen.getByRole('button', { name: '关联已有需求或新建需求' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '选择需求 REQ-1' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择需求 REQ-2' }));
        expect(m.link).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '确认关联' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(m.link.mock.calls.map((call) => call[1])).toEqual([{ targetType: 'requirement', targetId: 'req-1', expectedVersion: 3 }, { targetType: 'requirement', targetId: 'req-2', expectedVersion: 4 }]);
        expect(screen.getByRole('link', { name: 'REQ-1 第一个需求' })).toBeTruthy();
        expect(screen.getByRole('link', { name: 'REQ-2 第二个需求' })).toBeTruthy();
    });
    it('loads requirement candidates in the current space, supports pagination and searches title or number', async () => {
        m.search.mockRejectedValueOnce(new Error('加载失败')).mockImplementation(async (input) => {
            if (input.page && input.cursor) throw new Error('page and cursor cannot be used together');
            const page = input.cursor ? 2 : 1;
            return { items: [{ id: `req-${page}`, requirement_no: `REQ-${page}`, title: `第${page}条需求` }], pagination: { hasMore: page === 1, nextCursor: page === 1 ? 'next-cursor' : undefined } };
        });
        mount(suggestion());
        fireEvent.click(screen.getByRole('button', { name: '关联已有需求或新建需求' }));
        await screen.findByText('需求候选加载失败');
        fireEvent.click(screen.getByRole('button', { name: '重试加载' }));
        await screen.findByRole('checkbox', { name: '选择需求 REQ-1' });
        fireEvent.click(screen.getByRole('button', { name: '加载更多' }));
        await screen.findByRole('checkbox', { name: '选择需求 REQ-2' });
        expect(m.search.mock.calls[2][0]).toMatchObject({ entity: 'requirement', spaceId: 'space-1', cursor: 'next-cursor' });
        expect(m.search.mock.calls[2][0]).not.toHaveProperty('page');
        fireEvent.change(screen.getByRole('textbox', { name: '搜索需求' }), { target: { value: 'REQ-1' } });
        await waitFor(() => expect(m.search).toHaveBeenCalledWith(expect.objectContaining({ entity: 'requirement', feedbackId: 'feedback-1', spaceId: 'space-1', filter: { field: 'title', operator: 'contains', value: 'REQ-1' } })));
    });
    it('keeps the complete requirement form when switching modes, locks while creating and refreshes linked requirements', async () => {
        const link = { id: 'created', targetType: 'requirement' as const, targetId: 'req-new', source: 'created' as const, canOpen: true, number: 'REQ-4', title: '新建的需求', status: 'ACTIVE' };
        m.detail.mockResolvedValue({ ...suggestion(), version: 4, links: [link] });
        mount(suggestion());
        fireEvent.click(screen.getByRole('button', { name: '关联已有需求或新建需求' }));
        fireEvent.click(screen.getByRole('tab', { name: '新建需求' }));
        const props = m.createProps.mock.calls[m.createProps.mock.calls.length - 1]?.[0];
        expect(props).toMatchObject({ embedded: true, withHeader: false, feedbackId: 'feedback-1', navigateAfterCreated: false, spaceId: 'space-1' });
        act(() => props.onSubmittingChange(true));
        fireEvent.click(screen.getByRole('button', { name: '关闭关联需求' }));
        expect(screen.getByRole('dialog')).toBeTruthy();
        expect(screen.getByRole('tab', { name: '关联已有需求' }).hasAttribute('disabled')).toBe(true);
        act(() => props.onSubmittingChange(false));
        fireEvent.click(screen.getByRole('tab', { name: '关联已有需求' }));
        expect(screen.getByText('原完整新建需求模块').parentElement?.hidden).toBe(true);
        fireEvent.click(screen.getByRole('tab', { name: '新建需求' }));
        act(() => props.onCreated({ id: 'req-new' }));
        await screen.findByRole('link', { name: 'REQ-4 新建的需求' });
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(m.link).not.toHaveBeenCalled();
    });
    it('shows the shared empty requirement table and hides the association entry without edit permission', () => {
        mount({ ...suggestion(), permissions: { editBasics: false, manageParticipants: false } });
        const outer = within(screen.getByRole('region', { name: '关联对象' }));
        expect(outer.getByText('暂无数据')).toBeTruthy();
        expect(outer.queryByRole('button')).toBeNull();
    });

});

it('saves the QC evaluation, explains the wait for Bug closure and refreshes after automatic advancement', async () => {
    vi.useFakeTimers();
    try {
        const link = { id: 'link-1', targetId: 'bug-1', targetType: 'bug', source: 'existing', canOpen: true, status: 'processing' } as const;
        const detail = { ...issue(), links: [link] };
        const waiting: FeedbackDetail = { ...detail, version: 4, progression: { status: 'pending', processingGeneration: 1, retryCount: 0 } };
        const latest: FeedbackDetail = { ...waiting, stage: 'pending_confirmation', currentStep: 'ts_confirmation', version: 5,
            links: [{ ...link, status: 'closed' }], nodeData: { confirmation: { completed: true } },
            allowedActions: [{ code: 'confirm_pass', requiredFields: [] }], progression: undefined };
        m.action.mockResolvedValue({ operationId: 'saved-evaluation', detail: waiting });
        m.detail.mockResolvedValue(latest);
        const view = mount(detail);
        await act(async () => { fireEvent.click(screen.getByRole('button', { name: '提交评估' })); });
        expect(m.action).toHaveBeenCalledWith(detail.id, {
            action: 'submit_issue_evaluation', expectedVersion: 3, fields: { issueEvaluation: detail.nodeData.issueEvaluation },
        }, expect.any(String));
        const waitingMessage = 'BUG状态未关闭，请先关闭BUG再提交';
        expect(screen.getByText(waitingMessage)).toBeTruthy();
        expect(screen.queryByRole('dialog')).toBeNull();
        await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
        expect(screen.getByRole('button', { name: '通过' })).toBeTruthy();
        expect(screen.queryByText(waitingMessage)).toBeNull();
        expect(m.action).toHaveBeenCalledTimes(1);
        view.unmount();
    } finally { vi.useRealTimers(); }
});

it('preserves unsent edits when automatic advancement changes the node', async () => {
    vi.useFakeTimers();
    try {
        const detail: FeedbackDetail = { ...issue(), progression: { status: 'waiting', processingGeneration: 1, retryCount: 0 } };
        m.detail.mockResolvedValue({ ...detail, stage: 'pending_confirmation', currentStep: 'ts_confirmation', version: 4 });
        const view = mount(detail);
        const input = screen.getByRole('textbox', { name: '富文本内容' });
        fireEvent.change(input, { target: { value: '尚未提交的根因' } });
        await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
        expect(screen.getByRole('button', { name: '核对最新版本' })).toBeTruthy();
        expect((input as HTMLInputElement).value).toBe('尚未提交的根因');
        view.unmount();
    } finally { vi.useRealTimers(); }
});

it('shows a traceable association failure without pretending the stage advanced', async () => {
    mount({ ...issue(), progression: { status: 'blocked', processingGeneration: 2, retryCount: 0, lastError: '关联 Bug 已删除，请修复关联后重新提交', requestId: 'job-1' } });
    expect(await screen.findByText('关联异常，暂不能自动推进')).toBeTruthy();
    expect(screen.getByText(/关联 Bug 已删除.*job-1/)).toBeTruthy();
    expect(screen.getByRole('button', { name: /^提交处理$|^提交评估$/ })).toBeTruthy();
});

it.each(['suggestion', 'issue'] as const)('enforces read-only closed %s details even if an older API grants editing and reopen', (kind) => {
    const base = kind === 'suggestion' ? suggestion() : issue();
    const detail = { ...base, stage: 'closed', currentStep: 'closed', permissions: { editBasics: true, manageParticipants: true }, allowedActions: [{ code: 'reopen', requiredFields: [] }], participants: [{ id: 'pmo', roleCode: 'PMO', userId: 'user-2', name: '项目管理人' }] } as FeedbackDetail;
    mount(detail);
    expect(screen.getByRole('button', { name: '反馈标题' }).getAttribute('aria-disabled')).toBe('true');
    expect(screen.queryByRole('button', { name: '编辑反馈描述' })).toBeNull();
    expect(screen.queryByRole('button', { name: '选择PMO 参与人' })).toBeNull();
    const preview = screen.getByLabelText('查看已选人员');
    expect(preview.getAttribute('tabindex')).toBe('0');
    fireEvent.click(preview);
    expect(screen.queryByLabelText('PMO 参与人')).toBeNull();
    expect(screen.queryByRole('button', { name: '添加描述附件' })).toBeNull();
    expect(screen.queryByRole('button', { name: '关联 Bug' })).toBeNull();
    expect(screen.queryByRole('button', { name: '关联已有需求或新建需求' })).toBeNull();
    expect(screen.queryByRole('button', { name: '重新处理' })).toBeNull();
    expect(within(screen.getByRole('region', { name: '节点人员与操作' })).queryAllByRole('button')).toHaveLength(0);
    expect(screen.getByText('PMO')).toBeTruthy();
    expect(screen.getByRole('img', { name: '项目管理人' })).toBeTruthy();
    expect(m.save).not.toHaveBeenCalled();
});

it('reports failed assessment fields at the top center with readable labels and preserved input', async () => {
    const failure: ApiRequestError = Object.assign(new Error('请检查填写内容'), { status: 400, apiCode: 'FIELD_VALIDATION_ERROR', fieldErrors: { 'issueEvaluation.issueType': '请选择问题类型' } });
    m.action.mockRejectedValue(failure);
    mount(issue());
    fireEvent.click(screen.getByRole('button', { name: '提交评估' }));
    await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', position: 'top-center', message: '请选择问题类型' })));
    expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('原根因');
    expect(screen.queryByText('issueEvaluation.issueType')).toBeNull();
    expect(screen.getByRole('button', { name: '提交评估' }).hasAttribute('disabled')).toBe(false);
});

it('waits for pasted description images and saves the settled HTML once', async () => {
    let finish!: (html: string) => void;
    m.readHtml.mockReturnValue(new Promise<string>((resolve) => { finish = resolve; }));
    const final = '<p><img src="https://images.example.test/saved.png"></p>';
    m.save.mockResolvedValue({ operationId: 'images', detail: { ...issue(), version: 4, description: final } });
    mount();fireEvent.click(screen.getByRole('button', { name: '编辑反馈描述' }));
    const editor = within(document.querySelector<HTMLElement>('.detail-description-editor')!).getByRole('textbox');
    fireEvent.change(editor, { target: { value: '<p><img src="blob:pending"></p>' } });
    fireEvent.blur(editor);fireEvent.blur(editor);expect(m.save).not.toHaveBeenCalled();
    await act(async () => { finish(final); });
    await waitFor(() => expect(m.save).toHaveBeenCalledTimes(1));
    expect(m.save.mock.calls[0][1]).toEqual({ expectedVersion: 3, description: final });
});
it('retains failed pasted description images for retry without saving blob URLs', async () => {
    m.readHtml.mockRejectedValueOnce(new Error('图片上传失败，请重试或移除失败图片后保存'));
    mount();fireEvent.click(screen.getByRole('button', { name: '编辑反馈描述' }));
    const editor = within(document.querySelector<HTMLElement>('.detail-description-editor')!).getByRole('textbox');
    fireEvent.change(editor, { target: { value: '<p><img src="blob:pending"></p>' } });fireEvent.blur(editor);
    await screen.findByText('图片上传失败，请重试或移除失败图片后保存');expect(m.save).not.toHaveBeenCalled();
    expect((editor as HTMLTextAreaElement).value).toContain('blob:pending');
});

it('shows a rejected participant edit once as a message and keeps the form usable', async () => {
    const denied = Object.assign(new Error('您没有权限执行此操作'), { status: 403 });
    m.save.mockRejectedValueOnce(denied);
    mount({ ...issue(), permissions: { editBasics: true, manageParticipants: true } });
    fireEvent.click(screen.getByRole('button', { name: '编辑反馈标题' }));
    fireEvent.change(screen.getByLabelText('反馈标题'), { target: { value: '仍然保留的标题' } });
    fireEvent.blur(screen.getByLabelText('反馈标题'));
    await waitFor(() => expect(showNotification).toHaveBeenCalledWith(expect.objectContaining({ type: 'error', position: 'top-center', message: '您没有权限执行此操作' })));
    expect(vi.mocked(showNotification).mock.calls.filter(([options]) => options.message === '您没有权限执行此操作')).toHaveLength(1);
    expect(screen.queryByText('您没有权限执行此操作')).toBeNull();
    expect((screen.getByLabelText('反馈标题') as HTMLInputElement).value).toBe('仍然保留的标题');
    expect(screen.queryByRole('button', { name: '重试上次操作' })).toBeNull();
});

it('shows the complete complexity label in the submitted assessment', () => {
    mount({
        ...suggestion(), feedbackType: 'suggestion', stage: 'pending_confirmation', currentStep: 'ts_confirmation', nodeData: {},
        nodeResults: { suggestionEvaluation: {
            submissionId: 'assessment', submittedBy: 'user-1', submittedAt: '2026-10-19T07:00:00Z',
            data: { conclusion: '有效建议', suggestionType: '功能优化', complexity: 'L2' }, attachmentIds: [],
        } },
    });
    expect(screen.getByText('L2 功能/规则级')).toBeTruthy();
});

it('keeps close and fullscreen available while loading feedback', () => {
    m.detail.mockReturnValue(new Promise(() => {}));
    const onClose = vi.fn(); const onToggleFullscreen = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><FeedbackDetailPanel id="loading-feedback" currentUserId="user-1" onClose={onClose} onToggleFullscreen={onToggleFullscreen} /></QueryClientProvider>);
    expect(screen.getByRole('status', { name: '正在加载反馈详情' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect(onToggleFullscreen).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: '关闭反馈详情' }));
    expect(onClose).toHaveBeenCalledOnce();
});

it('keeps close and fullscreen available on feedback read failure and retries', async () => {
    m.detail.mockRejectedValueOnce(new Error('offline'));
    m.detail.mockResolvedValueOnce(issue());
    const onClose = vi.fn(); const onToggleFullscreen = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><MemoryRouter><FeedbackDetailPanel id="feedback-1" currentUserId="user-1" onClose={onClose} fullscreen onToggleFullscreen={onToggleFullscreen} /></MemoryRouter></QueryClientProvider>);
    await screen.findByText('反馈详情加载失败，请重试');
    fireEvent.click(screen.getByRole('button', { name: '取消全屏' }));
    expect(onToggleFullscreen).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByRole('button', { name: '编辑反馈标题' });
    fireEvent.click(screen.getByRole('button', { name: '关闭详情' }));
    expect(onClose).toHaveBeenCalledOnce();
});

it.each([
    { status: 403 },
    { status: 200, httpStatus: 200, apiCode: 'PERMISSION_DENIED' },
])('shows the requested permission message in feedback detail: %j', async (failure) => {
    m.detail.mockRejectedValueOnce(Object.assign(new Error('permission denied'), failure));
    const onClose = vi.fn(); const onToggleFullscreen = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><MemoryRouter><FeedbackDetailPanel id="feedback-1" currentUserId="user-1" onClose={onClose} onToggleFullscreen={onToggleFullscreen} /></MemoryRouter></QueryClientProvider>);
    await screen.findByText('暂无权限访问该页面，请联系管理员开通权限。');
    expect(screen.queryByText('反馈详情加载失败，请重试')).toBeNull();
    expect(screen.queryByRole('button', { name: '重试' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    fireEvent.click(screen.getByRole('button', { name: '关闭反馈详情' }));
    expect(onToggleFullscreen).toHaveBeenCalledOnce();
    expect(onClose).toHaveBeenCalledOnce();
});

it('copies a feedback deep link from the shared header actions', async () => {
    m.copy.mockResolvedValue(true);
    const onClose = vi.fn(); const onToggleFullscreen = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><MemoryRouter><FeedbackDetailSurface initialDetail={issue()} currentUserId="user-1" onClose={onClose} fullscreen onToggleFullscreen={onToggleFullscreen} /></MemoryRouter></QueryClientProvider>);
    fireEvent.click(screen.getByRole('button', { name: '更多' }));
        fireEvent.click(screen.getByRole('button', { name: '复制链接' }));
    await waitFor(() => expect(m.copy).toHaveBeenCalledOnce());
    const url = new URL(m.copy.mock.calls[0][0]);
    expect(url.searchParams.get('feedbackId')).toBe('feedback-1');
    expect(url.searchParams.get('spaceId')).toBe('space-1');
    fireEvent.click(screen.getByRole('button', { name: '取消全屏' }));
    expect(onToggleFullscreen).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: '关闭详情' }));
    expect(onClose).toHaveBeenCalledOnce();
});


describe('REQ-10237 lifecycle and field interactions', () => {
    it.each(['terminate', 'restart', 'rollback_node'] as const)('confirms %s and sends only the current version', async (action) => {
        const value = { ...issue(), isTerminated: action === 'restart', allowedActions: [{ code: action, requiredFields: [] }] };
        m.action.mockResolvedValue({ operationId: action, detail: { ...value, version: 4, allowedActions: [] } });
        mount(value);
        const more = action === 'rollback_node'
            ? within(screen.getByRole('group', { name: '节点操作' })).getByRole('button', { name: '节点更多操作' })
            : screen.getByRole('button', { name: '更多' });
        fireEvent.click(more);
        fireEvent.click(screen.getByRole('button', { name: { terminate: '终止反馈单', restart: '重启反馈单', rollback_node: '回滚节点' }[action] }));
        expect(m.action).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: /^确认$/ }));
        await waitFor(() => expect(m.action).toHaveBeenCalledOnce());
        expect(m.action.mock.calls[0][1]).toEqual({ action, expectedVersion: 3 });
        expect(screen.queryByRole('contentinfo')).toBeNull();
    });
    it('keeps a failed deletion open and retries with the same operation key before closing', async () => {
        const value = { ...issue(), permissions: { delete: true, editBasics: true, manageParticipants: true } };
        const onClose = vi.fn();
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        m.remove.mockRejectedValueOnce(new Error('网络中断')).mockResolvedValueOnce({ id: value.id, deleted: true, operationId: 'deleted' });
        render(<QueryClientProvider client={client}><MemoryRouter><FeedbackDetailSurface initialDetail={value} currentUserId="user-1" onClose={onClose} /></MemoryRouter></QueryClientProvider>);
        fireEvent.click(screen.getByRole('button', { name: '更多' }));
        fireEvent.click(screen.getByRole('button', { name: '删除反馈单' }));
        fireEvent.click(screen.getByRole('button', { name: /^确认$/ }));
        await waitFor(() => expect(m.remove).toHaveBeenCalledOnce());
        expect(onClose).not.toHaveBeenCalled();
        await waitFor(() => expect(screen.getByRole('button', { name: /^确认$/ }).hasAttribute('disabled')).toBe(false));
        fireEvent.click(screen.getByRole('button', { name: /^确认$/ }));
        await waitFor(() => expect(onClose).toHaveBeenCalledOnce());
        expect(m.remove.mock.calls[1]).toEqual(m.remove.mock.calls[0]);
        expect(m.remove.mock.calls[0].slice(0, 2)).toEqual([value.id, 3]);
    });
    it('opens requirement association immediately only on a user switch to valid suggestion', () => {
        mount({ ...suggestion(), fieldRules: Object.fromEntries(['conclusion', 'priority', 'reply'].map(key => [`suggestionEvaluation.${key}`, { visible: true, readOnly: false, required: false }])), nodeData: { suggestionEvaluation: { conclusion: '无法判断', reply: '原回复' } } });
        expect(screen.queryByRole('dialog')).toBeNull();
        fireEvent.change(screen.getByLabelText('建议评估 处理结论'), { target: { value: '有效建议' } });
        expect(screen.getByRole('dialog')).toBeTruthy();
        expect(m.search).toHaveBeenCalled();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取消' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        const form = within(screen.getByRole('region', { name: '建议评估当前填写' }));
        expect(form.getByRole('button', { name: '关联已有需求或新建需求' })).toBeTruthy();
        fireEvent.change(screen.getByLabelText('建议评估 优先级'), { target: { value: 'P1' } });
        expect(screen.queryByRole('dialog')).toBeNull();
        expect((screen.getByRole('textbox', { name: '富文本内容' }) as HTMLTextAreaElement).value).toBe('原回复');
    });
    it.each(['', '<p><br></p>'])('prevents submitting an issue with blank rich text %s', (comment) => {
        mount({ ...issue(), nodeData: { issueEvaluation: { engineeringConclusion: '非 Bug', comment } } });
        fireEvent.click(screen.getByRole('button', { name: '提交评估' }));
        expect(screen.getByText('请填写补充意见')).toBeTruthy();
        expect(m.action).not.toHaveBeenCalled();
    });
    it('blocks an invalid suggestion without a reply and preserves the draft', () => {
        mount({ ...suggestion(), allowedActions: [{ code: 'submit_processing', requiredFields: [] }], nodeData: { suggestionEvaluation: { conclusion: '无效建议', reply: '<p><br></p>' } } });
        fireEvent.click(screen.getByRole('button', { name: '提交处理' }));
        expect(screen.getByText('请填写回复内容')).toBeTruthy();
        expect(m.action).not.toHaveBeenCalled();
    });
    it('displays creation-bound groups and lets historical suggestions keep their source empty', () => {
        mount({ ...suggestion(), feedbackSource: null, collaborationGroups: [{ chatId: 'test', name: 'Web3支持-用户反馈', chatUrl: 'https://applink.larksuite.com/client/chat/open?openChatId=test' }], permissions: { editBasics: true, manageParticipants: false } });
        expect(screen.getByRole('link', { name: 'Web3支持-用户反馈' }).getAttribute('href')).toContain('openChatId=test');
        expect(screen.getByRole('button', { name: '选择反馈来源' }).textContent).toContain('未填写');
        expect(screen.getByRole('button', { name: '选择反馈来源' }).textContent).not.toContain('*');
        expect(m.save).not.toHaveBeenCalled();
    });
    it('marks a filled suggestion source as required in the detail panel', () => {
        mount({ ...suggestion(), feedbackSource: '咨询转建议' });
        const source = screen.getByRole('button', { name: '选择反馈来源' });
        expect(source.textContent).toContain('*');
        expect(source.textContent).toContain('咨询转建议');
    });
});
