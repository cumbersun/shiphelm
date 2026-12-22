import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { useCardDetailQuery } from '@/api/requirementApi';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CardDetail, WorkItem, WorkflowCardState } from '@/types/requirementWorkflow';
import { request } from '@/utils/request';
import { RequirementScheduleFlow } from './RequirementScheduleFlow';
import { usePostCompletionTaskWarnings } from './usePostCompletionTaskWarnings';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));

const completedAt = Date.parse('2026-09-22T12:00:00Z');
const states: Record<string, WorkflowCardState> = {
    design: { title: '方案设计', series: 'P', status: 'done', requirementNodeId: 'node-design', nodeCode: 'design' },
    dev: { title: '开发', series: 'D', status: 'active', requirementNodeId: 'node-dev', nodeCode: 'dev' },
};
const phases = [['phase', { title: '流程', phaseOrder: 1, cards: [{ id: 'design', title: '方案设计' }, { id: 'dev', title: '开发' }] }]] as Parameters<typeof RequirementScheduleFlow>[0]['phases'];
const detail: CardDetail = {
    id: 'node-design', requirementId: 'req1', requirementNo: 'REQ-1', cardId: 'design', title: '方案设计',
    description: '', series: 'P', nodeType: 'human', status: 'done', statusText: '已完成', sortOrder: 1,
    canSkip: false, promptTemplate: '', inputContext: {}, outputSummary: {}, phase: null, role: null,
    assignee: null, skills: [], documents: [], tasks: [], startedAt: null, completedAt: completedAt / 1000,
    createdAt: completedAt / 1000 - 100, updatedAt: completedAt / 1000,
};
function task(patch: Partial<WorkItem> = {}): WorkItem {
    return { id: 'task1', requirementId: 'req1', requirementNodeId: 'node-design', nodeCode: 'design',
        nodeTitle: '方案设计', workItemType: 'requirement', title: '补充任务', assigneeName: '', status: 'pending',
        createdAt: '2026-09-22T12:01:00Z', ...patch };
}
function Flow({ items, cards = states, onClick = () => {} }: {
    items: WorkItem[]; cards?: Record<string, WorkflowCardState>; onClick?: () => void;
}) {
    const cardStates = usePostCompletionTaskWarnings('req1', cards, items);
    return <RequirementScheduleFlow phases={phases} cardStates={cardStates} selectedCardId="design" onCardClick={onClick} />;
}
function setup(items: WorkItem[], cards = states, onClick = vi.fn()) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    const view = render(<QueryClientProvider client={client}><Flow items={items} cards={cards} onClick={onClick} /></QueryClientProvider>);
    return { client, onClick, ...view, update: (next: WorkItem[], nextCards = cards) => view.rerender(
        <QueryClientProvider client={client}><Flow items={next} cards={nextCards} onClick={onClick} /></QueryClientProvider>,
    ) };
}
const designNode = () => screen.getByRole('button', { name: '方案设计' });
const hasMarker = () => designNode().getAttribute('data-post-completion-tasks') === 'true';

beforeEach(() => {
    vi.mocked(request.get).mockReset().mockResolvedValue({ data: detail });
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
});
afterEach(() => vi.restoreAllMocks());

describe('完成节点的新增任务提醒', () => {
    it('keeps the red marker after member-generated tasks and owner schedule synchronization', async () => {
        const view = setup([]);
        expect(hasMarker()).toBe(false);
        expect(request.get).not.toHaveBeenCalled();

        // Saving participants refreshes the generated tasks before synchronizing schedules.
        view.update([task({ id: 'member-task', assigneeUserId: 'new-member' })]);
        await waitFor(() => expect(hasMarker()).toBe(true));

        // The schedule PATCH must retain the original completion timestamp.
        vi.mocked(request.get).mockResolvedValue({ data: {
            ...detail,
            updatedAt: completedAt / 1000 + 120,
            schedules: [{ assigneeUserId: 'new-member' }],
        } });
        await act(async () => {
            await view.client.invalidateQueries({ queryKey: ['requirement', 'req1'] });
        });
        expect(request.get).toHaveBeenCalledTimes(2);
        expect(hasMarker()).toBe(true);
        expect(designNode().getAttribute('data-node-tone')).toBe('done');
        expect(designNode().getAttribute('aria-description')).toContain('节点完成后新增任务');

        view.update([task({ id: 'member-task', assigneeUserId: 'new-member', status: 'completed' })]);
        expect(hasMarker()).toBe(false);
    });

    it.each(['success', 'error'])('keeps the marker while selecting the node refreshes its details: %s', async (result) => {
        let resolveRefresh!: (value: { data: CardDetail }) => void;
        let rejectRefresh!: (reason: Error) => void;
        const refresh = new Promise<{ data: CardDetail }>((resolve, reject) => {
            resolveRefresh = resolve;
            rejectRefresh = reject;
        });
        vi.mocked(request.get).mockResolvedValueOnce({ data: detail }).mockImplementationOnce(() => refresh);
        function SelectedDetail() {
            useCardDetailQuery('req1', 'design');
            return null;
        }
        function SelectableFlow() {
            const [selected, setSelected] = useState(false);
            return <><Flow items={[task()]} onClick={() => setSelected(true)} />{selected && <SelectedDetail />}</>;
        }
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
        render(<QueryClientProvider client={client}><SelectableFlow /></QueryClientProvider>);
        await waitFor(() => expect(hasMarker()).toBe(true));
        fireEvent.click(designNode());
        await waitFor(() => expect(request.get).toHaveBeenCalledTimes(2));
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
        const visibleDuringRefresh = hasMarker();
        await act(async () => {
            if (result === 'success') resolveRefresh({ data: detail });
            else rejectRefresh(new Error('offline'));
            await new Promise(resolve => setTimeout(resolve, 10));
        });
        expect(visibleDuringRefresh).toBe(true);
        expect(hasMarker()).toBe(true);
    });

    it('shows a red marker from existing API data while retaining completed styling and selection', async () => {
        const view = setup([task(), task({ id: 'task2' })]);
        expect(hasMarker()).toBe(false);
        await waitFor(() => expect(hasMarker()).toBe(true));
        expect(request.get).toHaveBeenCalledTimes(1);
        expect(request.get).toHaveBeenCalledWith('/api/requirements/req1/cards/design', { skipErrorToast: true });
        expect(designNode().getAttribute('data-node-tone')).toBe('done');
        expect(designNode().getAttribute('aria-pressed')).toBe('true');
        expect(designNode().getAttribute('aria-description')).toContain('节点完成后新增任务');
        fireEvent.click(designNode());
        fireEvent.keyDown(designNode(), { key: 'Enter' });
        expect(view.onClick).toHaveBeenCalledTimes(2);
        view.unmount();
        setup([task()]);
        await waitFor(() => expect(hasMarker()).toBe(true));
    });

    it.each([completedAt - 1000, completedAt, '2026-09-22T11:00:00Z', null, 'invalid'])('does not mark old, equal or invalid task times: %s', async (createdAt) => {
        const { client } = setup([task({ createdAt })]);
        await waitFor(() => expect(client.getQueryState(['requirement', 'req1', 'card', 'design'])?.status).toBe('success'));
        expect(hasMarker()).toBe(false);
    });

    it.each([completedAt + 1000, completedAt / 1000 + 1, String(completedAt / 1000 + 1), '2026-09-22T20:01:00+08:00'])('normalizes supported task timestamps: %s', async (createdAt) => {
        setup([task({ createdAt })]);
        await waitFor(() => expect(hasMarker()).toBe(true));
    });

    it('clears when tasks complete, are skipped, disappear or the node reopens', async () => {
        const view = setup([task()]);
        await waitFor(() => expect(hasMarker()).toBe(true));
        view.update([task({ status: 'completed' })]);
        expect(hasMarker()).toBe(false);
        view.update([task({ status: 'skipped' })]);
        expect(hasMarker()).toBe(false);
        view.update([task({ status: 'in_progress' })]);
        await waitFor(() => expect(hasMarker()).toBe(true));
        view.update([]);
        expect(hasMarker()).toBe(false);
        view.update([task()], { ...states, design: { ...states.design, status: 'active' } });
        expect(hasMarker()).toBe(false);
    });

    it('ignores other requirements/nodes, review tasks and non-completed nodes without fetching details', () => {
        setup([
            task({ requirementId: 'req2' }), task({ requirementNodeId: 'another-node' }),
            task({ workItemType: 'review' }), task({ requirementNodeId: 'node-dev' }), task({ status: 'completed' }),
        ]);
        expect(hasMarker()).toBe(false);
        expect(request.get).not.toHaveBeenCalled();
    });

    it.each([{ completedAt: null }, { status: 'active' }, { id: 'another-node' }, { requirementId: 'req2' }])('does not guess when node details cannot confirm completion: %s', async (patch) => {
        vi.mocked(request.get).mockResolvedValue({ data: { ...detail, ...patch } });
        const { client } = setup([task()]);
        await waitFor(() => expect(client.getQueryState(['requirement', 'req1', 'card', 'design'])?.status).toBe('success'));
        expect(hasMarker()).toBe(false);
    });

    it('fails quietly on detail errors and updates through existing requirement invalidation', async () => {
        vi.mocked(request.get).mockRejectedValueOnce(new Error('offline'));
        const { client } = setup([task()]);
        await waitFor(() => expect(client.getQueryState(['requirement', 'req1', 'card', 'design'])?.status).toBe('error'));
        expect(hasMarker()).toBe(false);
        await client.invalidateQueries({ queryKey: ['requirement', 'req1'] });
        await waitFor(() => expect(hasMarker()).toBe(true));
        vi.mocked(request.get).mockResolvedValue({ data: { ...detail, completedAt: completedAt / 1000 + 120 } });
        await client.invalidateQueries({ queryKey: ['requirement', 'req1'] });
        await waitFor(() => expect(hasMarker()).toBe(false));
    });
});
