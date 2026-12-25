import { MemoryRouter } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render as renderUI, screen, within, waitFor } from '@testing-library/react';
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';
import dayjs from 'dayjs';
import { RequirementScheduleFlow } from './RequirementScheduleFlow';
import { RequirementDocumentCard } from './RequirementDocumentCard';
import type { WorkItemDocumentEntry } from './taskManagementDocuments';

beforeEach(() => {
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', { configurable: true, value: vi.fn() });
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
});
afterEach(() => { Reflect.deleteProperty(HTMLElement.prototype, 'scrollTo'); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

function render(ui: React.ReactElement) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return renderUI(ui, { wrapper: ({ children }) => <MemoryRouter><QueryClientProvider client={client}>{children}</QueryClientProvider></MemoryRouter> });
}

const phases: any = [['design', { title: '设计', cards: [{ id: 'design', title: '方案设计' }], phaseOrder: 1 }],
    ['dev', { title: '开发', cards: [{ id: 'fe', title: '前端开发' }, { id: 'be', title: '后端开发' }], phaseOrder: 2 }]];
const cardStates: any = { design: { status: 'done' }, fe: { status: 'active' }, be: { status: 'pending' } };

describe('排期流程', () => {
    it('renders terminated regional requirements with the ordinary endpoint, completed history and a neutral selected node', () => {
        render(<RequirementScheduleFlow phases={phases} cardStates={cardStates}
            regionalStatus="terminated" selectedCardId="fe" onCardClick={vi.fn()} />);
        expect(screen.getByRole('img', { name: '结束' })).toBeTruthy();
        expect(screen.queryByRole('img', { name: /流程终点/ })).toBeNull();
        expect(screen.getByRole('button', { name: '方案设计' }).getAttribute('data-node-tone')).toBe('done');
        const selected = screen.getByRole('button', { name: '前端开发' });
        expect(selected.getAttribute('aria-pressed')).toBe('true');
        expect(selected.getAttribute('data-node-tone')).toBe('pending');
    });

    it.each(['ltr', 'rtl'])('only shows arrows for clipped sides across scroll boundaries and resizing in %s', (direction) => {
        let width = 900;
        const resizeCallbacks: Array<() => void> = [];
        vi.stubGlobal('ResizeObserver', class {
            constructor(callback: () => void) { resizeCallbacks.push(callback); }
            observe() {}
            unobserve() {}
            disconnect() {}
        });
        vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(() => width);
        vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(900);
        const computed = window.getComputedStyle;
        vi.spyOn(window, 'getComputedStyle').mockImplementation(element => Object.assign(computed(element), { direction }));
        render(<RequirementScheduleFlow phases={phases} cardStates={cardStates} onCardClick={vi.fn()} />);
        expect(screen.queryByRole('button', { name: '向前浏览流程' })).toBeNull();
        expect(screen.queryByRole('button', { name: '向后浏览流程' })).toBeNull();
        expect(screen.getByRole('img', { name: '开始' })).toBeTruthy();
        expect(screen.getByRole('img', { name: '结束' })).toBeTruthy();
        width = 300;
        act(() => resizeCallbacks.forEach(callback => callback()));
        expect(screen.queryByRole('button', { name: '向前浏览流程' })).toBeNull();
        expect((screen.getByRole('button', { name: '向后浏览流程' }) as HTMLButtonElement).disabled).toBe(false);
        const viewport = screen.getByRole('region');
        const scrollTo = (offset: number) => {
            Object.defineProperty(viewport, 'scrollLeft', { value: direction === 'rtl' ? -offset : offset, configurable: true });
            fireEvent.scroll(viewport);
        };
        scrollTo(300);
        expect(screen.getByRole('button', { name: '向前浏览流程' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '向后浏览流程' })).toBeTruthy();
        scrollTo(600);
        expect(screen.getByRole('button', { name: '向前浏览流程' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '向后浏览流程' })).toBeNull();
        scrollTo(0);
        expect(screen.queryByRole('button', { name: '向前浏览流程' })).toBeNull();
        expect(screen.getByRole('button', { name: '向后浏览流程' })).toBeTruthy();
        width = 900;
        act(() => resizeCallbacks.forEach(callback => callback()));
        expect(screen.queryByRole('button', { name: '向前浏览流程' })).toBeNull();
        expect(screen.queryByRole('button', { name: '向后浏览流程' })).toBeNull();
    });

    it('tracks selected-node position and color, hides the pointer in all mode, and exposes overflow navigation', () => {
        const rect = (left: number, width: number) => ({ left, right: left + width, top: 0, bottom: 28, width, height: 28, x: left, y: 0, toJSON() {} });
        vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
            if (this.classList.contains('requirement-schedule-flow')) return rect(20, 400);
            if (this.classList.contains('requirement-flow-viewport')) return rect(54, 300);
            if (this.getAttribute('aria-pressed') === 'true') return rect(104, 100);
            return rect(0, 0);
        });
        vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(300);
        vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(900);
        const computed = window.getComputedStyle;
        vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => element.hasAttribute('data-flow-status-dot')
            ? Object.assign(computed(element), { backgroundColor: 'rgb(28, 66, 158)' }) : computed(element));
        const { container, rerender } = render(<RequirementScheduleFlow phases={phases} cardStates={cardStates} selectedCardId="fe" onCardClick={vi.fn()} />);
        const pointer = container.querySelector<SVGElement>('.requirement-flow-pointer')!;
        expect(pointer.style.left).toBe('134px');
        expect(pointer.style.color).toBe('rgb(28, 66, 158)');
        expect(pointer.style.opacity).toBe('1');
        expect(screen.getByRole('button', { name: '向后浏览流程' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '向前浏览流程' })).toBeNull();
        const viewport = screen.getByRole('region');
        Object.defineProperty(viewport, 'scrollLeft', { value: 120, configurable: true });
        fireEvent.scroll(viewport);
        expect(screen.getByRole('button', { name: '向前浏览流程' })).toBeTruthy();
        rerender(<RequirementScheduleFlow phases={phases} cardStates={cardStates} selectedCardId="fe" showAll onCardClick={vi.fn()} />);
        expect(pointer.style.opacity).toBe('0');
    });

    it.each(['ltr', 'rtl'])('aligns arrow navigation to node boundaries in %s and honors reduced motion', (direction) => {
        const rect = (left: number, width: number) => ({ left, right: left + width, top: 0, bottom: 28, width, height: 28, x: left, y: 0, toJSON() {} });
        vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(300);
        vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(900);
        vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
            if (this.classList.contains('requirement-flow-viewport')) return rect(0, 300);
            const offset = this.dataset.flowNodeId === 'design' ? 0 : 200;
            return rect(direction === 'rtl' ? 300 - offset - 100 : offset, 100);
        });
        const computed = window.getComputedStyle;
        vi.spyOn(window, 'getComputedStyle').mockImplementation(element => Object.assign(computed(element), { direction }));
        vi.stubGlobal('matchMedia', () => ({ matches: true }));
        render(<RequirementScheduleFlow phases={phases} cardStates={cardStates} onCardClick={vi.fn()} />);
        fireEvent.click(screen.getByRole('button', { name: '向后浏览流程' }));
        expect(HTMLElement.prototype.scrollTo).toHaveBeenLastCalledWith({ left: direction === 'rtl' ? -200 : 200, behavior: 'auto' });
    });

    it('preserves ordinary state tones and lets rollbackDependencyChanged fall back to its lifecycle color', () => {
        const cards = ['pending', 'active', 'done', 'skipped', 'terminated', 'rolled-back'].map(id => ({ id, title: id }));
        const states = Object.fromEntries(cards.map(({ id }) => [id, id === 'rolled-back'
            ? { status: 'active', rollbackMarkType: 'DEPENDENCY_CHANGED' } : { status: id }]));
        const props = { phases: [['states', { title: '状态', cards, phaseOrder: 1 }]] as any, cardStates: states as any, onCardClick: vi.fn() };
        const { rerender } = render(<RequirementScheduleFlow {...props} selectedCardId="active" />);
        for (const { id } of cards) {
            const expectedTone = id === 'rolled-back' ? 'active' : id;
            rerender(<RequirementScheduleFlow {...props} selectedCardId={id} />);
            const node = screen.getByRole('button', { name: new RegExp(`${id}$`) });
            expect(node.getAttribute('data-node-tone')).toBe(expectedTone);
            expect(node.getAttribute('aria-pressed')).toBe('true');
        }
        expect(screen.getByRole('img', { name: '已终止' })).toBeTruthy();
    });

    it('uses the reference status icons only for supported ordinary schedule nodes', () => {
        const cards = [
            { id: 'pending', title: '未启动节点' },
            { id: 'done', title: '完成节点' },
            { id: 'active', title: '进行中节点' },
            { id: 'ai', title: 'AI 审查', isReview: true },
        ];
        const states: any = { pending: { status: 'pending' }, done: { status: 'done' }, active: { status: 'active' }, ai: { status: 'done' } };
        const select = vi.fn();
        render(<RequirementScheduleFlow phases={[["states", { title: '状态', cards, phaseOrder: 1 }]]} cardStates={states} onCardClick={select} />);
        const pending = screen.getByRole('button', { name: '未启动节点' });
        const done = screen.getByRole('button', { name: '完成节点' });
        expect(pending.querySelector('svg circle[fill="none"]')).not.toBeNull();
        expect(done.querySelector('svg circle[fill="currentColor"]')).not.toBeNull();
        expect(done.querySelector('svg path')).not.toBeNull();
        expect(screen.getByRole('button', { name: '进行中节点' }).querySelector('svg circle[fill="none"][stroke-dasharray]')).not.toBeNull();
        expect(screen.getByRole('button', { name: 'AI 审查' }).querySelector('linearGradient')).not.toBeNull();
        fireEvent.click(done.querySelector('svg')!);
        expect(select).toHaveBeenLastCalledWith(cards[1]);
    });

    it('selects with Space or Enter without triggering page scrolling', () => {
        const select = vi.fn();
        render(<RequirementScheduleFlow phases={phases} cardStates={cardStates} onCardClick={select} />);
        const node = screen.getByRole('button', { name: '后端开发' });
        expect(fireEvent.keyDown(node, { key: ' ', cancelable: true })).toBe(false);
        expect(fireEvent.keyDown(node, { key: 'Enter', cancelable: true })).toBe(false);
        expect(select).toHaveBeenCalledTimes(2);
        expect(select).toHaveBeenLastCalledWith(expect.objectContaining({ id: 'be' }));
    });

    it('keeps parallel nodes selectable and endpoints noninteractive', () => {
        const select = vi.fn();
        const { rerender } = render(<RequirementScheduleFlow phases={phases} cardStates={cardStates} selectedCardId="fe" onCardClick={select} />);
        expect(screen.getByRole('img', { name: '开始' })).toBeTruthy();
        expect(screen.getByRole('img', { name: '结束' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '开始' })).toBeNull();
        expect(screen.queryByRole('button', { name: '完成' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '后端开发' }));
        expect(select).toHaveBeenCalledWith(expect.objectContaining({ id: 'be' }));
        rerender(<RequirementScheduleFlow phases={phases} cardStates={cardStates} selectedCardId="be" onCardClick={select} />);
        expect(screen.getByRole('button', { name: '后端开发' }).getAttribute('aria-pressed')).toBe('true');
        expect(screen.queryByRole('button', { name: '向后浏览流程' })).toBeNull();
    });
});

const entry = { artifact: { id: 'doc1', name: '接口设计.md', format: 'markdown' },
    workItem: { id: 'task1', title: '设计接口' }, cardId: 'design', cardTitle: '方案设计' } as WorkItemDocumentEntry;

describe('文档卡片', () => {
    it('keeps node, avatar and time in one metadata row and reveals the full author on hover', async () => {
        const document = {
            ...entry,
            artifact: { ...entry.artifact, updatedAt: '2026-09-16T14:30:45' },
            workItem: { ...entry.workItem, assigneeName: 'Beckham-Codrive/Web3-BE（贝克）' },
        };
        const props = { entry: document, loading: false, canDelete: false, deleting: false, onOpenPreview: vi.fn(), onDelete: vi.fn() };
        const { rerender } = render(<RequirementDocumentCard {...props} showCardMeta />);
        expect(screen.getByText('09-16 14:30').getAttribute('title')).toBe('2026-09-16 14:30:45');
        expect(screen.queryByText(document.workItem.assigneeName)).toBeNull();
        const avatar = screen.getByRole('img', { name: document.workItem.assigneeName });
        const footer = avatar.closest('.requirement-document-footer')!;
        expect(within(footer as HTMLElement).getByText('方案设计')).toBeTruthy();
        expect(within(footer as HTMLElement).getByText('09-16 14:30')).toBeTruthy();
        expect(footer.textContent).not.toContain(document.workItem.assigneeName);
        fireEvent.mouseEnter(avatar);
        expect(await screen.findByText(document.workItem.assigneeName)).toBeTruthy();
        fireEvent.mouseLeave(avatar);
        expect(screen.getByText('方案设计').getAttribute('title')).toBe('方案设计');
        rerender(<RequirementDocumentCard {...props} showCardMeta={false} />);
        expect(screen.queryByText('方案设计')).toBeNull();
        expect(screen.getByText('09-16 14:30')).toBeTruthy();
        expect(screen.getByRole('img', { name: document.workItem.assigneeName })).toBeTruthy();
    });
    it('retains the task timestamp fallback and omits unavailable time', () => {
        const document = { ...entry, workItem: { ...entry.workItem, completedAt: '2026-09-15T08:09:10' } };
        const props = { showCardMeta: true, loading: false, canDelete: false, deleting: false, onOpenPreview: vi.fn(), onDelete: vi.fn() };
        const { rerender } = render(<RequirementDocumentCard {...props} entry={document} />);
        expect(screen.getByText('09-15 08:09').getAttribute('title')).toBe('2026-09-15 08:09:10');
        rerender(<RequirementDocumentCard {...props} entry={{ ...entry, artifact: { ...entry.artifact, updatedAt: 'invalid' } }} />);
        expect(screen.queryByText('09-15 08:09')).toBeNull();
        expect(screen.queryByText(/Invalid Date/)).toBeNull();
    });
    it('previews from the card and keeps the more menu separate from preview', () => {
        const preview = vi.fn();
        const remove = vi.fn();
        render(<RequirementDocumentCard entry={entry} showCardMeta loading={false} canDelete deleting={false} onOpenPreview={preview} onDelete={remove} />);
        fireEvent.click(screen.getByRole('button', { name: '预览 接口设计.md' }));
        expect(preview).toHaveBeenCalledWith(entry);
        preview.mockClear();
        fireEvent.click(screen.getByRole('button', { name: '更多操作：接口设计.md' }));
        expect(preview).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '删除' }));
        expect(remove).toHaveBeenCalledWith(entry);
        expect(preview).not.toHaveBeenCalled();
    });
    it('does not expose delete when permission is absent; supports keyboard preview', () => {
        const preview = vi.fn();
        render(<RequirementDocumentCard entry={entry} showCardMeta loading={false} canDelete={false} deleting={false} onOpenPreview={preview} onDelete={vi.fn()} />);
        fireEvent.keyDown(screen.getByRole('button', { name: '预览 接口设计.md' }), { key: 'Enter' });
        expect(preview).toHaveBeenCalledOnce();
        fireEvent.click(screen.getByRole('button', { name: '更多操作：接口设计.md' }));
        expect(screen.queryByRole('button', { name: '删除' })).toBeNull();
        expect(within(screen.getByRole('dialog')).getByText('预览')).toBeTruthy();
    });
});

import { TaskManagementPanelV5 } from './TaskManagementPanelV5';
import { RequirementTaskTransition } from './RequirementTaskTransition';

const api = vi.hoisted(() => ({
    workflow: vi.fn().mockResolvedValue({ data: { publication: null, instance: null } }),
    cardDetail: { id: 'fe', nodeId: 'node-fe', status: 'active', title: '' },
    create: vi.fn().mockResolvedValue({ id: 'new-task' }),
    patch: vi.fn().mockResolvedValue({}),
    remove: vi.fn().mockResolvedValue({}),
    refetch: vi.fn().mockResolvedValue({}),
    finalize: vi.fn().mockResolvedValue({}),
    artifacts: [] as Array<{ id: string; artifact_type: string; name: string }>,
    items: [
        { id: 'task-fe', title: '前端页面', nodeCode: 'fe', requirementNodeId: 'node-fe', status: 'pending', assigneeUserId: 'user', assigneeName: '测试人员', workItemType: 'requirement' },
        { id: 'task-be', title: '后端接口', nodeCode: 'be', requirementNodeId: 'node-be', status: 'pending', assigneeUserId: 'user', assigneeName: '测试人员', workItemType: 'requirement' },
    ],
}));
vi.mock('@/utils/request', () => ({ request: { get: api.workflow } }));
vi.mock('@/api/taskUrgeApi', () => ({ useTaskUrges: () => ({ ids: new Set<string>(), pendingId: undefined, urge: vi.fn() }) }));
vi.mock('@/ui', async () => ({
    ...await import('@/ui/SectionHeaderTitle'),
    ...await import('@/ui/SectionLoading'),
    ...await import('@/ui/InlineLoading'),
    RightDrawer: () => null,
}));
vi.mock('@/api/workItemsApi', () => ({
    useWorkItemsQuery: (args: any) => ({ data: { items: args.workItemType === 'review' ? [] : api.items }, isLoading: false, refetch: api.refetch }),
    useCreateWorkItemMutation: () => ({ mutateAsync: api.create }),
    usePatchWorkItemMutation: () => ({ mutateAsync: api.patch }),
    useDeleteWorkItemMutation: () => ({ mutateAsync: api.remove }),
}));
vi.mock('@/api/requirementApi', () => ({
    useCardDetailQuery: () => ({ data: api.cardDetail, refetch: api.refetch }),
    useUsersQuery: () => ({ data: { list: [{ id: 'user', username: '测试人员' }] } }),
    useFinalizeRequirementArtifactMutation: () => ({ mutateAsync: api.finalize }),
    fetchRequirementArtifacts: async () => ({ artifacts: api.artifacts }),
}));
vi.mock('./RequirementConfirmDialogV5', () => ({
    RequirementConfirmDialogV5: ({ open, title, description, confirmText, onConfirm }: any) => open
        ? <div role="dialog" aria-label={title}><p>{description}</p><button onClick={onConfirm}>{confirmText}</button></div>
        : null,
}));
vi.mock('@/api/assigneeScheduleApi', () => ({ fetchAssigneeSchedule: vi.fn().mockResolvedValue({ items: [] }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: any) => select({ user: { userId: 'user' } }) }));


const taskProps = { req: { id: 'req1' } as any, reqId: 'req1', selectedCardId: 'fe', selectedNodeId: 'node-fe', onOpenCard: vi.fn(), flow: (all: boolean) => <div>流程范围：{all ? '全部' : '当前'}</div> };
describe('任务功能保留', () => {
    it('allows cancellation and explicit rollback for a completed regional node after the flow advances', async () => {
        const previousItems = api.items;
        const previousDetail = api.cardDetail;
        const onRollbackNode = vi.fn();
        api.items = [{ ...previousItems[0], status: 'completed' }];
        api.cardDetail = { ...previousDetail, status: 'done' };
        try {
            render(<TaskManagementPanelV5 {...taskProps} req={{ id: 'req1', regionalInfo: {}, regionalCurrentNodeCode: 'be', cards: {} } as any}
                requirementStatus="in_progress" onRollbackNode={onRollbackNode} />);
            fireEvent.click(screen.getByRole('button', { name: '取消完成：前端页面' }));
            await waitFor(() => expect(api.patch).toHaveBeenCalledWith({ id: 'task-fe', patch: { status: 'pending' } }));
            fireEvent.click(screen.getByRole('button', { name: '更多操作' }));
            fireEvent.click(await screen.findByText('回滚节点'));
            expect(onRollbackNode).toHaveBeenCalledWith('fe');
        } finally {
            api.items = previousItems;
            api.cardDetail = previousDetail;
        }
    });
    it('opens Workflow from the completion control before artifact finalization or ordinary confirmation', async () => {
        api.workflow.mockResolvedValueOnce({ data: { publication: { id: 'workflow' }, instance: null } });
        const onOpenCard = vi.fn();
        render(<TaskManagementPanelV5 {...taskProps} onOpenCard={onOpenCard} />);
        fireEvent.click(screen.getByRole('button', { name: '完成任务：前端页面' }));
        await waitFor(() => expect(onOpenCard).toHaveBeenCalledWith('fe', 'task-fe', { workflowCompletion: true }));
        expect(api.patch).not.toHaveBeenCalled();
        expect(api.finalize).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog', { name: '确认完成任务' })).toBeNull();
    });
    it('does not complete the task if its Workflow lookup fails', async () => {
        api.workflow.mockRejectedValueOnce(new Error('offline'));
        const onOpenCard = vi.fn();
        render(<TaskManagementPanelV5 {...taskProps} onOpenCard={onOpenCard} />);
        fireEvent.click(screen.getByRole('button', { name: '完成任务：前端页面' }));
        await waitFor(() => expect(api.workflow).toHaveBeenCalled());
        expect(api.patch).not.toHaveBeenCalled();
        expect(onOpenCard).not.toHaveBeenCalled();
        expect(screen.queryByRole('dialog', { name: '确认完成任务' })).toBeNull();
    });

    beforeEach(() => {
        localStorage.clear();
        sessionStorage.clear();
        vi.clearAllMocks();
        api.workflow.mockReset().mockResolvedValue({ data: { publication: null, instance: null } });
    });
    it('opens schedule actions from the shared menu', async () => {
        const onCompleteNode = vi.fn().mockResolvedValue(undefined);
        render(<TaskManagementPanelV5 {...taskProps} onCompleteNode={onCompleteNode} />);
        fireEvent.click(screen.getByRole('button', { name: '更多操作' }));
        expect(screen.getByRole('button', { name: '需求排期甘特图' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '回滚节点' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '完成节点' }));
        await waitFor(() => expect(onCompleteNode).toHaveBeenCalledWith('fe'));
    });
    it.each(['operation', 'delivery'])('finishes a leftover %s task without mutating completed requirement nodes or documents', async (taskKind) => {
        const saved = api.items;
        const onCompleteNode = vi.fn();
        api.items = [{ ...saved[0], taskKind } as any];
        api.artifacts = [{ id: 'draft-1', artifact_type: 'DRAFT', name: '补充文档' }];
        try {
            render(<TaskManagementPanelV5 {...taskProps} requirementStatus="completed" onCompleteNode={onCompleteNode} />);
            fireEvent.click(screen.getByRole('button', { name: '完成任务：前端页面' }));
            if (taskKind === 'delivery') fireEvent.click(await screen.findByRole('button', { name: '确认完成' }));
            await waitFor(() => expect(api.patch).toHaveBeenCalledWith({ id: 'task-fe', patch: { status: 'completed' } }));
            expect(api.finalize).not.toHaveBeenCalled();
            expect(onCompleteNode).not.toHaveBeenCalled();
            await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        } finally {
            api.items = saved;
            api.artifacts = [];
        }
    });
    it.each(['default', 'review', 'release'])('completes operation %s without artifact confirmation', async (taskSubType) => {
        const saved = api.items;
        api.items = [{ ...saved[0], taskKind: 'operation', taskSubType } as any];
        try {
            render(<TaskManagementPanelV5 {...taskProps} />);
            fireEvent.click(screen.getByRole('button', { name: '完成任务：前端页面' }));
            await waitFor(() => expect(api.patch).toHaveBeenCalledWith({ id: 'task-fe', patch: { status: 'completed' } }));
            expect(screen.queryByText('当前任务无任何产物，是否确认直接完成？')).toBeNull();
        } finally { api.items = saved; }
    });
    it('retains artifact confirmation for delivery tasks even on release nodes', async () => {
        const saved = api.items;
        api.items = [{ ...saved[0], taskKind: 'delivery', nodeTitle: '需求发布' } as any];
        try {
            render(<TaskManagementPanelV5 {...taskProps} />);
            fireEvent.click(screen.getByRole('button', { name: '完成任务：前端页面' }));
            await screen.findByText('当前任务无任何产物，是否确认直接完成？');
            expect(api.patch).not.toHaveBeenCalled();
            fireEvent.click(screen.getByRole('button', { name: '确认完成' }));
            await waitFor(() => expect(api.patch).toHaveBeenCalledWith({ id: 'task-fe', patch: { status: 'completed' } }));
        } finally { api.items = saved; }
    });
    it.each(['default', 'review', 'release', null])('keeps non-acceptance operation %s tasks in the list', (taskSubType) => {
        const saved = api.items;
        api.items = [{ ...saved[0], taskKind: 'operation', taskSubType } as any];
        try {
            const { container } = render(<TaskManagementPanelV5 {...taskProps} />);
            expect(screen.queryByRole('button', { name: '前端页面' })).toBeNull();
            fireEvent.click(screen.getByLabelText('操作任务：前端页面'));
            fireEvent.keyDown(screen.getByLabelText('操作任务：前端页面'), { key: 'Enter' });
            expect(taskProps.onOpenCard).not.toHaveBeenCalled();
            expect(screen.getByLabelText('操作任务：前端页面').getAttribute('tabindex')).toBe('-1');
            taskProps.onOpenCard.mockClear();
            fireEvent.click(screen.getByRole('button', { name: '编辑任务名称' }));
            expect(container.querySelector('input[value="前端页面"]')).toBeTruthy();
            expect(taskProps.onOpenCard).not.toHaveBeenCalled();
        } finally {
            api.items = saved;
        }
    });
    it('opens PD acceptance operation tasks from the row', () => {
        const saved = api.items;
        api.items = [{ ...saved[0], title: 'PD验收', taskKind: 'operation' } as any];
        try {
            render(<TaskManagementPanelV5 {...taskProps} />);
            fireEvent.click(screen.getByRole('button', { name: 'PD验收' }));
            fireEvent.click(screen.getByLabelText('打开任务：PD验收'));
            fireEvent.keyDown(screen.getByLabelText('打开任务：PD验收'), { key: 'Enter' });
            expect(taskProps.onOpenCard).toHaveBeenCalledTimes(3);
            expect(taskProps.onOpenCard).toHaveBeenLastCalledWith('fe', 'task-fe');
        } finally {
            api.items = saved;
        }
    });
    it('disables deleting a task that opens the acceptance report', () => {
        const saved = api.items;
        api.items = [{ ...saved[0], title: 'PD验收', taskKind: 'operation' } as any];
        try {
            render(<TaskManagementPanelV5 {...taskProps} canDeleteAnyTask />);
            const button = screen.getByRole('button', { name: '删除任务' }) as HTMLButtonElement;
            expect(button.disabled).toBe(true);
            fireEvent.click(button);
            expect(api.remove).not.toHaveBeenCalled();
            expect(screen.queryByRole('dialog', { name: '确认删除任务' })).toBeNull();
        } finally {
            api.items = saved;
        }
    });
    it('disables deleting a PD member task on an acceptance node', () => {
        const saved = api.items;
        api.items = [{ ...saved[0], title: '测试执行', nodeTitle: '测试验证', assigneeUserId: 'pd-user', taskKind: 'operation' } as any];
        try {
            render(<TaskManagementPanelV5
                {...taskProps}
                canDeleteAnyTask
                req={{ id: 'req1', members: [{ roleKey: 'PD', memberType: 'PARTICIPANT', users: [{ userId: 'pd-user' }] }] } as any}
            />);
            expect((screen.getByRole('button', { name: '删除任务' }) as HTMLButtonElement).disabled).toBe(true);
        } finally {
            api.items = saved;
        }
    });
    it('keeps UI验收 deletable', () => {
        const saved = api.items;
        api.items = [{ ...saved[0], title: 'UI验收', taskKind: 'operation' } as any];
        try {
            render(<TaskManagementPanelV5 {...taskProps} canDeleteAnyTask />);
            expect((screen.getByRole('button', { name: '删除任务' }) as HTMLButtonElement).disabled).toBe(false);
        } finally {
            api.items = saved;
        }
    });
    it('keeps delivery task title, row and keyboard detail navigation', () => {
        const saved = api.items;
        api.items = [{ ...saved[0], taskKind: 'delivery' } as any];
        try {
            render(<TaskManagementPanelV5 {...taskProps} />);
            fireEvent.click(screen.getByRole('button', { name: '前端页面' }));
            fireEvent.click(screen.getByLabelText('打开任务：前端页面'));
            fireEvent.keyDown(screen.getByLabelText('打开任务：前端页面'), { key: 'Enter' });
            expect(taskProps.onOpenCard).toHaveBeenCalledTimes(3);
            expect(taskProps.onOpenCard).toHaveBeenLastCalledWith('fe', 'task-fe');
        } finally {
            api.items = saved;
        }
    });
    it('merges the header and opens/cancels the existing inline draft from the footer', () => {
        render(<TaskManagementPanelV5 {...taskProps} />);
        expect(screen.getByText('排期')).toBeTruthy();
        expect(screen.queryByText('任务', { exact: true })).toBeNull();
        const add = screen.getByRole('button', { name: '新建任务' });
        const row = screen.getByLabelText('打开任务：前端页面');
        expect(Boolean(row.compareDocumentPosition(add) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
        fireEvent.click(add);
        expect(screen.getByPlaceholderText('任务名称')).toBeTruthy();
        expect(screen.queryByRole('dialog')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '取消新增任务' }));
        expect(screen.queryByPlaceholderText('任务名称')).toBeNull();
        expect(api.create).not.toHaveBeenCalled();
    });
    it('shows compact empty copy by scope and replaces it with the existing inline draft', () => {
        const items = api.items;
        api.items = [];
        try {
            const { container, rerender } = render(<TaskManagementPanelV5 {...taskProps} />);
            expect(screen.getByText('当前节点暂无任务')).toBeTruthy();
            expect(container.querySelector('img')).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: '新建任务' }));
            expect(screen.queryByText('当前节点暂无任务')).toBeNull();
            expect(screen.getByPlaceholderText('任务名称')).toBeTruthy();
            expect(screen.queryByRole('dialog')).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: '取消新增任务' }));
            expect(screen.getByText('当前节点暂无任务')).toBeTruthy();
            rerender(<TaskManagementPanelV5 {...taskProps} selectedCardId={undefined} selectedNodeId={undefined} />);
            expect(screen.getByText('暂无任务', { exact: true })).toBeTruthy();
            expect(screen.queryByText('当前节点暂无任务')).toBeNull();
        } finally {
            api.items = items;
        }
    });
    it('switches between node tasks and all tasks, retaining row navigation', () => {
        const { rerender } = render(<TaskManagementPanelV5 {...taskProps} />);
        expect(screen.queryByLabelText('打开任务：后端接口')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '切换到全部任务' }));
        expect(screen.getByLabelText('打开任务：后端接口')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '新建任务' })).toBeNull();
        expect(screen.getByText('流程范围：全部')).toBeTruthy();
        rerender(<TaskManagementPanelV5 {...taskProps} selectedCardId="be" selectedNodeId="node-be" />);
        expect(screen.queryByLabelText('打开任务：前端页面')).toBeNull();
        fireEvent.click(screen.getByLabelText('打开任务：后端接口'));
        expect(taskProps.onOpenCard).toHaveBeenCalledWith('be', 'task-be');
    });
    it('shows collapsible node groups only in all-task mode', async () => {
        render(<TaskManagementPanelV5 {...taskProps} flowNodes={[{ id: 'be', title: '后端节点' }, { id: 'fe', title: '前端节点' }]} />);
        expect(screen.queryByRole('button', { name: /后端节点 已完成/ })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '切换到全部任务' }));
        const headers = screen.getAllByRole('button', { name: /节点 已完成/ });
        expect(headers.map(header => header.getAttribute('aria-label'))).toEqual(['后端节点 已完成 0/1', '前端节点 已完成 0/1']);
        fireEvent.click(headers[0]);
        await waitFor(() => expect(screen.queryByRole('region', { name: '后端节点任务' })).toBeNull());
        expect(screen.getByLabelText('打开任务：前端页面')).toBeTruthy();
        fireEvent.click(headers[0]);
        fireEvent.click(screen.getByLabelText('打开任务：后端接口'));
        expect(taskProps.onOpenCard).toHaveBeenCalledWith('be', 'task-be');
        fireEvent.click(screen.getByRole('button', { name: '切换到当前节点' }));
        expect(screen.queryByRole('button', { name: /节点 已完成/ })).toBeNull();
        expect(screen.getByRole('button', { name: '新建任务' })).toBeTruthy();
    });
    it('does not expose Workflow tests for the current node or all task groups', () => {
        render(<TaskManagementPanelV5 {...taskProps} flowNodes={[
            { id: 'be', title: '后端节点', requirementNodeId: 'node-be' },
            { id: 'fe', title: '前端节点', requirementNodeId: 'node-fe' },
        ]} />);
        expect(screen.queryByRole('button', { name: /Workflow/ })).toBeNull();
        expect(screen.queryByRole('dialog', { name: /Workflow/ })).toBeNull();
        expect(screen.getByRole('button', { name: '新建任务' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '切换到全部任务' }));
        expect(screen.queryByRole('button', { name: /Workflow/ })).toBeNull();
        expect(screen.getAllByRole('button', { name: /节点 已完成/ }).map(button => button.getAttribute('aria-label'))).toEqual([
            '后端节点 已完成 0/1', '前端节点 已完成 0/1',
        ]);
        fireEvent.click(screen.getByLabelText('打开任务：后端接口'));
        expect(taskProps.onOpenCard).toHaveBeenCalledExactlyOnceWith('be', 'task-be');
        expect(api.patch).not.toHaveBeenCalled();
    });
    it('keeps empty-node task creation without a Workflow test entry', () => {
        const saved = api.items;
        api.items = [];
        try {
            render(<TaskManagementPanelV5 {...taskProps} flowNodes={[{ id: 'fe', title: '前端节点', requirementNodeId: 'node-fe' }]} />);
            expect(screen.queryByRole('button', { name: /Workflow/ })).toBeNull();
            expect(screen.getByText('当前节点暂无任务')).toBeTruthy();
            fireEvent.click(screen.getByRole('button', { name: '新建任务' }));
            expect(screen.getByPlaceholderText('任务名称')).toBeTruthy();
            expect(screen.queryByRole('dialog')).toBeNull();
            fireEvent.click(screen.getByRole('button', { name: '取消新增任务' }));
            expect(api.create).not.toHaveBeenCalled();
        } finally { api.items = saved; }
    });

    it('submits the original node-scoped create payload and keeps the draft on API failure', async () => {
        render(<TaskManagementPanelV5 {...taskProps} />);
        fireEvent.click(screen.getByRole('button', { name: '新建任务' }));
        fireEvent.click(screen.getByRole('button', { name: '确认新增任务' }));
        expect(api.create).not.toHaveBeenCalled();
        fireEvent.change(screen.getByPlaceholderText('任务名称'), { target: { value: '新增验证任务' } });
        fireEvent.change(screen.getByLabelText('负责人（必填）'), { target: { value: 'user' } });
        api.create.mockRejectedValueOnce(new Error('保存失败'));
        fireEvent.click(screen.getByRole('button', { name: '确认新增任务' }));
        await waitFor(() => expect(api.create).toHaveBeenCalledOnce());
        expect(screen.getByPlaceholderText('任务名称')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '确认新增任务' }));
        await waitFor(() => expect(screen.queryByPlaceholderText('任务名称')).toBeNull());
        expect(api.create).toHaveBeenLastCalledWith(expect.objectContaining({ requirement_id: 'req1', requirement_node_id: 'node-fe', title: '新增验证任务', assignee_user_id: 'user' }));
    });
    it('keeps terminated and review-node creation disabled', () => {
        const { rerender } = render(<TaskManagementPanelV5 {...taskProps} requirementStatus="terminated" />);
        expect((screen.getByRole('button', { name: '新建任务' }) as HTMLButtonElement).disabled).toBe(true);
        rerender(<TaskManagementPanelV5 {...taskProps} selectedReviewType={'information' as any} />);
        expect((screen.getByRole('button', { name: '新建任务' }) as HTMLButtonElement).disabled).toBe(true);
    });
    it('animates selection changes without remounting fields and respects reduced motion', () => {
        const animate = vi.fn(() => ({ cancel: vi.fn() }));
        vi.stubGlobal('matchMedia', () => ({ matches: false }));
        const { rerender, container } = render(<RequirementTaskTransition selectionKey="a"><input aria-label="草稿" defaultValue="保留" /></RequirementTaskTransition>);
        Object.defineProperty(container.firstChild, 'animate', { value: animate });
        const input = screen.getByLabelText('草稿');
        rerender(<RequirementTaskTransition selectionKey="b"><input aria-label="草稿" defaultValue="保留" /></RequirementTaskTransition>);
        expect(screen.getByLabelText('草稿')).toBe(input);
        expect(animate).toHaveBeenCalledOnce();
        vi.stubGlobal('matchMedia', () => ({ matches: true }));
        rerender(<RequirementTaskTransition selectionKey="c"><input aria-label="草稿" defaultValue="保留" /></RequirementTaskTransition>);
        expect(animate).toHaveBeenCalledOnce();
        vi.unstubAllGlobals();
    });
});


vi.mock('@/ui/DatePicker', () => ({ DatePickerDesktop: (p: any) => <input aria-label="截止时间" value={p.value ? p.value.toLocaleDateString('sv-SE') : ''} disabled={p.disabled} onChange={e => p.onChange(e.target.value ? new Date(`${e.target.value}T00:00:00`) : null)} /> }));
vi.mock('antd', async importOriginal => {
    const original = await importOriginal<typeof import('antd')>();
    return {
        ...original,
        DatePicker: Object.assign((props: any) => <input aria-label="截止时间" value={props.value?.format('YYYY-MM-DD') ?? ''}
            disabled={props.disabled} onChange={event => props.onChange(event.target.value ? dayjs(event.target.value) : null)} />,
        { RangePicker: original.DatePicker.RangePicker }),
    };
});
describe('发布任务行接入', () => {
    it('发布行和新建行展示发布端与截止时间，普通行仍保留估时', async () => {
        const saved = api.items;
        const savedCardDetail = api.cardDetail;
        api.cardDetail = { ...savedCardDetail, title: '生产发布' };
        api.items = [{ ...saved[0], nodeTitle: '生产发布', releaseTag: 'SERVER' } as any];
        try {
            render(<TaskManagementPanelV5 {...taskProps} />);
            expect(screen.getByRole('combobox', { name: '发布端' })).toBeTruthy();
            expect(screen.getByLabelText('截止时间')).toBeTruthy();
            expect(screen.queryByLabelText('估时（人天）')).toBeNull();
            fireEvent.change(screen.getByRole('combobox', { name: '发布端' }), { target: { value: 'FE' } });
            await waitFor(() => expect(api.patch).toHaveBeenCalledWith({ id: 'task-fe', patch: { release_tag: 'FE' } }));
            fireEvent.change(screen.getByLabelText('截止时间'), { target: { value: '2026-10-13' } });
            await waitFor(() => expect(api.patch).toHaveBeenCalledWith({ id: 'task-fe', patch: { planned_start_at: '2026-10-13T00:00:00+08:00', planned_end_at: '2026-10-13T23:59:59+08:00' } }));
            fireEvent.click(screen.getByRole('button', { name: '新建任务' }));
            fireEvent.change(screen.getByPlaceholderText('任务名称'), { target: { value: '服务端发布' } });
            fireEvent.change(screen.getByRole('combobox', { name: '负责人（必填）' }), { target: { value: 'user' } });
            fireEvent.change(screen.getAllByRole('combobox', { name: '发布端' })[1], { target: { value: 'SERVER' } });
            fireEvent.change(screen.getAllByLabelText('截止时间')[1], { target: { value: '2026-09-25' } });
            fireEvent.click(screen.getByRole('button', { name: '确认新增任务' }));
            await waitFor(() => expect(api.create).toHaveBeenCalledWith(expect.objectContaining({ release_tag: 'SERVER', planned_start_at: '2026-09-25T00:00:00+08:00', planned_end_at: '2026-09-25T23:59:59+08:00' })));
        } finally { api.items = saved; api.cardDetail = savedCardDetail; }
    });
});
