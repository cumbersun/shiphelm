import { describe, expect, it, vi } from 'vitest';
import type { BoardCard, BoardColumnPageResponse, BoardResponse, WorkbenchGroupSortKey, WorkbenchMention } from '@/api/workbenchApi';
import { bugProgressFixture } from './bugProgressTestFixtures';
import { feedbackMentionURL, consolidateWorkbenchColumnGroups, getWorkbenchTransitionFailureMessage, mergeWorkbenchBoardColumnPage, openWorkbenchMention, optimisticallyMoveWorkbenchCard, reconcileSavedWorkbenchCardTitle, resolveWorkbenchCardOpenTarget, resolveWorkbenchDrop, scrollWorkbenchCardIntoView, updateOptimisticWorkbenchCardAssignee, updateOptimisticWorkbenchCardSchedule, updateOptimisticWorkbenchCardTitle, updateOptimisticWorkbenchCardVersion, WORKBENCH_LOCATED_CARD_HIGHLIGHT_DURATION_MS } from './workbenchInteractions';

const taskCard: BoardCard = {
    id: 'work-1', kind: 'task', title: '任务', priority: 'P1', status: 'pending', hasMaterials: false,
    updatedAt: '2026-08-24T08:00:00Z', assignee: { id: 'user-1', name: 'Abee' }, parentRequirementId: 'req-1',
};

describe('workbench interactions', () => {
    it('keeps server group/card order when joining pages and rejects either changed snapshot version', () => {
        const bug: BoardCard = { ...taskCard, id: 'bug', kind: 'bug', recommendationRank: 1, displayOrder: 0 };
        const board: BoardResponse = { generatedAt: 'now', boardVersion: 'board-1', recommendationVersion: 'r-1', columns: [{ status: 'pending', count: 3, groups: [
            { requirementId: 'req-a', requirementTitle: 'A', displayOrder: 0, cards: [bug] },
        ] }] };
        const page: BoardColumnPageResponse = { generatedAt: 'later', boardVersion: 'board-1', recommendationVersion: 'r-1', column: { status: 'pending', count: 3, groups: [
            { requirementId: 'req-a', requirementTitle: 'A', displayOrder: 0, cards: [{ ...taskCard, displayOrder: 1, recommendationRank: null }] },
            { requirementId: 'req-b', requirementTitle: 'B', displayOrder: 1, cards: [{ ...taskCard, id: 'other-group', recommendationRank: 2, displayOrder: 0 }] },
        ] } };
        const merged = mergeWorkbenchBoardColumnPage(board, page);
        expect(merged.columns[0].groups.map(group => group.requirementId)).toEqual(['req-a', 'req-b']);
        expect(merged.columns[0].groups[0].cards.map(card => card.id)).toEqual(['bug', 'work-1']);
        expect(mergeWorkbenchBoardColumnPage(board, { ...page, boardVersion: 'board-2' })).toBe(board);
        expect(mergeWorkbenchBoardColumnPage(board, { ...page, recommendationVersion: 'r-2' })).toBe(board);
    });

    it('locates the latest available Bug comment and falls back to detail when unavailable or stale', () => {
        const card: BoardCard = { ...taskCard, kind: 'bug', bug: { id: 'bug-1' }, bugProgress: bugProgressFixture };
        expect(resolveWorkbenchCardOpenTarget(card)).toEqual({ kind: 'bug', bugId: 'bug-1', commentId: 'bug-abee-comment' });
        for (const patch of [{ abeeLocatable: false }, { calculationState: 'UPDATING' }, { abeeCommentId: '' }]) {
            expect(resolveWorkbenchCardOpenTarget({ ...card, bugProgress: { ...bugProgressFixture, ...patch } })).toEqual({ kind: 'bug', bugId: 'bug-1' });
        }
    });
    it('opens feedback mentions in their authorized space and locates nested comments', () => {
        const mention = { id: 'reply-1', objectType: 'feedback', objectId: 'feedback/1', spaceId: 'space-1', parentCommentId: 'comment-1', read: false } as WorkbenchMention;
        const url = feedbackMentionURL(mention)!;
        expect(url.split('?')[0]).toBe('/project-space/feedbacks/feedback%2F1');
        const params = new URLSearchParams(url.split('?')[1]);
        expect(Object.fromEntries(params)).toEqual({ spaceId: 'space-1', comment: 'reply-1', parentComment: 'comment-1' });
        expect(feedbackMentionURL({ ...mention, spaceId: undefined })).toBeNull();
        expect(feedbackMentionURL({ ...mention, objectType: 'requirement' })).toBeNull();
    });
    it('keeps the moved-card location highlight visible long enough to notice', () => {
        expect(WORKBENCH_LOCATED_CARD_HIGHLIGHT_DURATION_MS).toBe(2400);
    });

    it('resolves task and bug cards to workbench drawer targets', () => {
        const linkedTaskProgress: NonNullable<BoardCard['taskProgress']> = {
            resultId: 'result-1', resultType: 'BLOCKED', urgency: 'RED', actionRequired: true,
            actionCode: 'RESOLVE_BLOCKER', actionText: '解除阻塞', reasonText: '存在阻塞',
            calculationState: 'VALID', evaluatedAt: '2026-09-14T00:00:00Z',
            abeeProjectionStatus: 'CREATED', abeeCommentId: ' abee-comment-1 ', abeeLocatable: true,
        };
        expect(resolveWorkbenchCardOpenTarget(taskCard)).toEqual({
            kind: 'requirement', requirementId: 'req-1', workItemId: 'work-1',
        });
        expect(resolveWorkbenchCardOpenTarget({
            ...taskCard,
            taskProgress: linkedTaskProgress,
        })).toEqual({
            kind: 'requirement', requirementId: 'req-1', workItemId: 'work-1', commentId: 'abee-comment-1',
        });
        expect(resolveWorkbenchCardOpenTarget({
            ...taskCard,
            taskProgress: { ...linkedTaskProgress, abeeLocatable: false },
        })).toEqual({
            kind: 'requirement', requirementId: 'req-1', workItemId: 'work-1',
        });
        expect(resolveWorkbenchCardOpenTarget({ ...taskCard, kind: 'bug', bug: { id: 'bug-1' } })).toEqual({
            kind: 'bug', bugId: 'bug-1',
        });
        expect(resolveWorkbenchCardOpenTarget({ ...taskCard, kind: 'bug', bug: undefined })).toBeNull();
    });

    it('opens detail before marking an unread mention and keeps it open on read failure', async () => {
        const order: string[] = [];
        const mention = { id: 'mention-1', read: false } as WorkbenchMention;
        const notifyReadFailure = vi.fn();
        await openWorkbenchMention(mention, {
            openDetail: () => { order.push('open'); return true; },
            markRead: async () => { order.push('read'); throw new Error('failed'); },
            refreshMentions: async () => order.push('refresh'),
            notifyReadFailure,
        });
        expect(order).toEqual(['open', 'read']);
        expect(notifyReadFailure).toHaveBeenCalledOnce();
    });

    it('does not mark a mention read when its entity cannot be opened', async () => {
        const markRead = vi.fn();
        await openWorkbenchMention({ id: 'bug-mention', read: false } as WorkbenchMention, {
            openDetail: () => false,
            markRead,
            refreshMentions: vi.fn(),
            notifyReadFailure: vi.fn(),
        });
        expect(markRead).not.toHaveBeenCalled();
    });

    it('submits only legal cross-column drops', () => {
        expect(resolveWorkbenchDrop(taskCard, 'in_progress')).toEqual({
            cardId: 'work-1', sourceStatus: 'pending', targetStatus: 'in_progress', expectedUpdatedAt: taskCard.updatedAt,
        });
        expect(resolveWorkbenchDrop(taskCard, 'pending')).toBeNull();
        expect(resolveWorkbenchDrop(taskCard, 'pending_review')).toBeNull();
    });

    it('rejects intermediate columns for operation tasks', () => {
        expect(resolveWorkbenchDrop({ ...taskCard, taskKind: 'operation' }, 'in_progress')).toBeNull();
        expect(resolveWorkbenchDrop({ ...taskCard, taskKind: 'operation' }, 'pending_review')).toBeNull();
        expect(resolveWorkbenchDrop({ ...taskCard, taskKind: 'operation' }, 'completed')).toEqual({
            cardId: 'work-1', sourceStatus: 'pending', targetStatus: 'completed', expectedUpdatedAt: taskCard.updatedAt,
        });
    });

    it('translates transition failures into one friendly recovery message', () => {
        expect(getWorkbenchTransitionFailureMessage(
            new Error('acceptance operation invalid in current task state: 请先选择验收结果，再将任务标记为已完成'), '待处理', '已完成',
        )).toBe('请先打开任务详情选择验收结果，再将任务标记为已完成；卡片已恢复至「待处理」');
        expect(getWorkbenchTransitionFailureMessage(
            new Error('review work items are system-managed; this field cannot be changed'),
            '待处理',
            '已完成',
        )).toBe('该卡片状态由系统自动管理，暂时不能手动移动；已恢复至「待处理」');
        expect(getWorkbenchTransitionFailureMessage(new Error('Network Error'), '处理中', '已完成'))
            .toBe('网络开小差了，卡片已恢复至「处理中」，请稍后重试');
        expect(getWorkbenchTransitionFailureMessage(new Error('unknown internal detail'), '待处理', '处理中'))
            .toBe('暂时无法移至「处理中」，卡片已恢复至「待处理」，请稍后重试');
    });

    it('centers a moved card inside its target lane', () => {
        const lane = document.createElement('div');
        const card = document.createElement('div');
        card.dataset.workbenchCardId = 'work-1';
        lane.append(card);
        Object.defineProperty(lane, 'clientHeight', { value: 400 });
        Object.defineProperty(lane, 'scrollTop', { value: 120, writable: true });
        lane.getBoundingClientRect = () => ({ top: 100, height: 400 } as DOMRect);
        card.getBoundingClientRect = () => ({ top: 500, height: 72 } as DOMRect);
        const scrollTo = vi.fn();
        Object.defineProperty(lane, 'scrollTo', { value: scrollTo });

        expect(scrollWorkbenchCardIntoView(lane, 'work-1')).toBe(true);
        expect(scrollTo).toHaveBeenCalledWith({ top: 356, behavior: 'smooth' });
        expect(scrollWorkbenchCardIntoView(lane, 'missing')).toBe(false);
    });

    it('moves a card in the board cache immediately and keeps the original snapshot immutable', () => {
        const existingTargetCard: BoardCard = { ...taskCard, id: 'work-0', status: 'in_progress' };
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [
                { status: 'pending', count: 1, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard] }] },
                { status: 'in_progress', count: 1, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [existingTargetCard] }] },
                { status: 'pending_review', count: 0, groups: [] },
                { status: 'completed', count: 0, groups: [] },
            ],
        };
        const request = resolveWorkbenchDrop(taskCard, 'in_progress')!;
        const optimistic = optimisticallyMoveWorkbenchCard(board, request);

        expect(board.columns[0].count).toBe(1);
        expect(optimistic.columns[0]).toMatchObject({ status: 'pending', count: 0, groups: [] });
        expect(optimistic.columns[1].count).toBe(2);
        expect(optimistic.columns[1].groups[0].cards.map((card) => card.id)).toEqual(['work-0', 'work-1']);
        expect(optimistic.columns[1].groups[0].cards[1]).toMatchObject({ id: 'work-1', status: 'in_progress' });

        const reconciled = updateOptimisticWorkbenchCardVersion(optimistic, 'work-1', '2026-08-24T09:00:00Z');
        expect(reconciled.columns[1].groups[0].cards[1].updatedAt).toBe('2026-08-24T09:00:00Z');
    });

    it('updates a card title in the board cache without mutating the server snapshot', () => {
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [
                { status: 'pending', count: 1, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard] }] },
                { status: 'in_progress', count: 0, groups: [] },
                { status: 'pending_review', count: 0, groups: [] },
                { status: 'completed', count: 0, groups: [] },
            ],
        };

        const optimistic = updateOptimisticWorkbenchCardTitle(board, taskCard.id, '异步新标题');

        expect(board.columns[0].groups[0].cards[0].title).toBe('任务');
        expect(optimistic.columns[0].groups[0].cards[0].title).toBe('异步新标题');
    });

    it('updates the assignee and optimistic-lock version together after saving', () => {
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [
                { status: 'pending', count: 1, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard] }] },
                { status: 'in_progress', count: 0, groups: [] },
                { status: 'pending_review', count: 0, groups: [] },
                { status: 'completed', count: 0, groups: [] },
            ],
        };

        const optimistic = updateOptimisticWorkbenchCardAssignee(
            board,
            taskCard.id,
            { id: 'user-2', name: 'Mikin UI', avatarUrl: '/avatar.png' },
            '2026-08-24T09:00:00Z',
        );

        expect(board.columns[0].groups[0].cards[0].assignee.name).toBe('Abee');
        expect(optimistic.columns[0].groups[0].cards[0]).toMatchObject({
            assignee: { id: 'user-2', name: 'Mikin UI', avatarUrl: '/avatar.png' },
            updatedAt: '2026-08-24T09:00:00Z',
        });
    });

    it('updates a card schedule in the board cache immediately without changing server order', () => {
        const laterCard: BoardCard = { ...taskCard, id: 'work-2', scheduleEnd: '2026-08-30T23:59:59Z' };
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [
                { status: 'pending', count: 2, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard, laterCard] }] },
                { status: 'in_progress', count: 0, groups: [] },
                { status: 'pending_review', count: 0, groups: [] },
                { status: 'completed', count: 0, groups: [] },
            ],
        };

        const optimistic = updateOptimisticWorkbenchCardSchedule(
            board,
            taskCard.id,
            '2026-08-25T00:00:00Z',
            '2026-08-25T23:59:59Z',
        );

        expect(board.columns[0].groups[0].cards[0].scheduleEnd).toBeUndefined();
        expect(optimistic.columns[0].groups[0].cards.map((card) => card.id)).toEqual([taskCard.id, laterCard.id]);
        expect(optimistic.columns[0].groups[0].cards[0]).toMatchObject({
            scheduleStart: '2026-08-25T00:00:00Z',
            scheduleEnd: '2026-08-25T23:59:59Z',
            updatedAt: taskCard.updatedAt,
        });
    });

    it('preserves backend card and group order during an optimistic schedule update', () => {
        const firstServerCard: BoardCard = {
            ...taskCard,
            id: 'server-first',
            parentRequirementId: 'req-b',
            scheduleEnd: '2026-09-30T23:59:59Z',
        };
        const secondServerCard: BoardCard = {
            ...taskCard,
            id: 'server-second',
            parentRequirementId: 'req-a',
            scheduleEnd: '2026-08-01T23:59:59Z',
        };
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [{
                status: 'pending',
                count: 2,
                groups: [
                    { requirementId: 'req-b', requirementTitle: '需求 B', cards: [firstServerCard] },
                    { requirementId: 'req-a', requirementTitle: '需求 A', cards: [secondServerCard] },
                ],
            }],
        };

        const optimistic = updateOptimisticWorkbenchCardSchedule(
            board,
            firstServerCard.id,
            '2026-10-01T00:00:00Z',
            '2026-10-02T23:59:59Z',
        );

        expect(optimistic.columns[0].groups.map((group) => group.requirementId)).toEqual(['req-b', 'req-a']);
        expect(optimistic.columns[0].groups.flatMap((group) => group.cards.map((card) => card.id)))
            .toEqual(['server-first', 'server-second']);
    });

    it('keeps scheduled and unscheduled tasks from the same requirement in one rendered group', () => {
        const scheduledCard: BoardCard = {
            ...taskCard,
            id: 'work-scheduled',
            scheduleStart: '2026-08-25T00:00:00Z',
            scheduleEnd: '2026-08-25T23:59:59Z',
        };
        const unscheduledCard: BoardCard = { ...taskCard, id: 'work-unscheduled' };
        const otherCard: BoardCard = {
            ...taskCard,
            id: 'work-other',
            parentRequirementId: 'req-2',
            parentRequirementTitle: '需求 B',
        };

        const consolidated = consolidateWorkbenchColumnGroups({
            status: 'pending',
            count: 3,
            groups: [
                { requirementId: 'req-1', requirementTitle: '需求 A', cards: [scheduledCard] },
                { requirementId: 'req-2', requirementTitle: '需求 B', cards: [otherCard] },
                { requirementId: 'req-1', requirementTitle: '需求 A', cards: [unscheduledCard] },
            ],
        });

        expect(consolidated.groups.map((group) => group.cards.map((card) => card.id))).toEqual([
            ['work-scheduled', 'work-unscheduled'],
            ['work-other'],
        ]);
    });

    it('treats the requirement group as the aggregate when one of its tasks gets scheduled', () => {
        const firstTask = { ...taskCard, id: 'work-a-1', parentRequirementId: undefined, parentRequirementTitle: undefined };
        const secondTask = { ...taskCard, id: 'work-a-2', parentRequirementId: undefined, parentRequirementTitle: undefined };
        const otherTask = { ...taskCard, id: 'work-b-1', parentRequirementId: undefined, parentRequirementTitle: undefined };
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [{
                status: 'pending',
                count: 3,
                groups: [
                    { requirementId: 'req-a', requirementTitle: '需求 A', cards: [firstTask, secondTask] },
                    { requirementId: 'req-b', requirementTitle: '需求 B', cards: [otherTask] },
                ],
            }],
        };

        const optimistic = updateOptimisticWorkbenchCardSchedule(
            board,
            firstTask.id,
            '2026-08-25T00:00:00Z',
            '2026-08-25T23:59:59Z',
        );

        expect(optimistic.columns[0].groups).toHaveLength(2);
        expect(optimistic.columns[0].groups.find((group) => group.requirementId === 'req-a')?.cards.map((card) => card.id))
            .toEqual(['work-a-1', 'work-a-2']);
        expect(optimistic.columns[0].groups.find((group) => group.requirementId === 'req-b')?.cards.map((card) => card.id))
            .toEqual(['work-b-1']);
    });

    it('uses the saved Bug aggregate version after a Bug title save', () => {
        const bugCard: BoardCard = { ...taskCard, kind: 'bug', bug: { id: 'bug-1' } };
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [
                { status: 'pending', count: 1, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [bugCard] }] },
                { status: 'in_progress', count: 0, groups: [] },
                { status: 'pending_review', count: 0, groups: [] },
                { status: 'completed', count: 0, groups: [] },
            ],
        };

        const reconciled = reconcileSavedWorkbenchCardTitle(board, bugCard, '新 Bug 标题', '2026-08-24T09:00:00Z');

        expect(reconciled.columns[0].groups[0].cards[0]).toMatchObject({
            title: '新 Bug 标题',
            updatedAt: '2026-08-24T09:00:00Z',
        });
    });

    it('keeps already loaded pages and their cursor when a card title changes', () => {
        const laterCard: BoardCard = {
            ...taskCard,
            id: 'work-page-2',
            title: '第二页任务',
        };
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [
                {
                    status: 'pending',
                    count: 80,
                    hasMore: true,
                    nextCursor: 'page-3',
                    groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard, laterCard] }],
                },
                { status: 'in_progress', count: 0, groups: [] },
                { status: 'pending_review', count: 0, groups: [] },
                { status: 'completed', count: 0, groups: [] },
            ],
        };

        const reconciled = updateOptimisticWorkbenchCardTitle(board, laterCard.id, '第二页新标题', '2026-08-24T09:00:00Z');

        expect(reconciled.columns[0]).toMatchObject({ count: 80, hasMore: true, nextCursor: 'page-3' });
        expect(reconciled.columns[0].groups[0].cards).toHaveLength(2);
        expect(reconciled.columns[0].groups[0].cards.map((card) => card.id)).toEqual([taskCard.id, laterCard.id]);
        expect(reconciled.columns[0].groups[0].cards.find((card) => card.id === laterCard.id)).toMatchObject({
            title: '第二页新标题',
            updatedAt: '2026-08-24T09:00:00Z',
        });
    });

    it('keeps an optimistic completed card stable after server reconciliation', () => {
        const existingCompletedCard: BoardCard = {
            ...taskCard, id: 'completed-1', status: 'completed', completedAt: '2026-08-24T08:30:00Z',
        };
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:30:00Z',
            columns: [
                { status: 'pending', count: 1, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard] }] },
                { status: 'in_progress', count: 0, groups: [] },
                { status: 'pending_review', count: 0, groups: [] },
                { status: 'completed', count: 1, groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [existingCompletedCard] }] },
            ],
        };
        const request = resolveWorkbenchDrop(taskCard, 'completed')!;
        const optimistic = optimisticallyMoveWorkbenchCard(board, request, '2026-08-24T09:00:00Z');

        expect(optimistic.columns[3].groups[0].cards.map((card) => card.id)).toEqual(['completed-1', 'work-1']);
        const reconciled = updateOptimisticWorkbenchCardVersion(optimistic, 'work-1', '2026-08-24T09:01:00Z');
        expect(reconciled.columns[3].groups[0].cards.find((card) => card.id === 'work-1'))
            .toMatchObject({ id: 'work-1', completedAt: '2026-08-24T09:01:00Z' });
    });

    it('merges a paginated column into an existing requirement group without duplicates', () => {
        const board: BoardResponse = {
            generatedAt: '2026-08-24T08:00:00Z',
            columns: [
                { status: 'pending', count: 3, hasMore: true, nextCursor: 'page-2', groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard] }] },
                { status: 'in_progress', count: 0, hasMore: false, groups: [] },
                { status: 'pending_review', count: 0, hasMore: false, groups: [] },
                { status: 'completed', count: 0, hasMore: false, groups: [] },
            ],
        };
        const nextCard: BoardCard = { ...taskCard, id: 'work-2' };
        const merged = mergeWorkbenchBoardColumnPage(board, {
            generatedAt: '2026-08-24T08:01:00Z',
            column: {
                status: 'pending', count: 3, hasMore: false,
                groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard, nextCard] }],
            },
        });

        expect(merged.columns[0].groups[0].cards.map((card) => card.id)).toEqual(['work-1', 'work-2']);
        expect(merged.columns[0]).toMatchObject({ count: 3, hasMore: false, nextCursor: undefined });
        expect(board.columns[0].groups[0].cards).toHaveLength(1);
    });

    it('merges a later page into an existing non-adjacent requirement group', () => {
        const requirementBCard: BoardCard = { ...taskCard, id: 'work-b', parentRequirementId: 'req-b', parentRequirementTitle: '需求 B' };
        const laterRequirementACard: BoardCard = { ...taskCard, id: 'work-a-2', parentRequirementId: 'req-1', parentRequirementTitle: '需求 A' };
        const board: BoardResponse = {
            generatedAt: '2026-08-10T08:00:00Z',
            columns: [{
                status: 'pending', count: 3, hasMore: true, nextCursor: 'page-2',
                groups: [
                    { requirementId: 'req-1', requirementTitle: '需求 A', cards: [taskCard] },
                    { requirementId: 'req-b', requirementTitle: '需求 B', cards: [requirementBCard] },
                ],
            }],
        };

        const merged = mergeWorkbenchBoardColumnPage(board, {
            generatedAt: board.generatedAt,
            column: {
                status: 'pending', count: 3, hasMore: false,
                groups: [{ requirementId: 'req-1', requirementTitle: '需求 A', cards: [laterRequirementACard] }],
            },
        });

        expect(merged.columns[0].groups.map((group) => group.cards.map((card) => card.id))).toEqual([
            ['work-1', 'work-a-2'], ['work-b'],
        ]);
    });
});

it('keeps independent source on drag requests instead of falling back to a node API', () => {
    const card: BoardCard = { id: 'independent', source: 'independent', kind: 'task', title: '独立任务', priority: 'P2', status: 'in_progress', updatedAt: 'v1', hasMaterials: false, assignee: { id: 'me', name: '我' } };
    expect(resolveWorkbenchDrop(card, 'pending_review')).toBeNull();
    expect(resolveWorkbenchDrop({ ...card, status: 'completed' }, 'pending')).toBeNull();
});

it('临时任务与未关联需求分开，拖动后仍位于目标列末尾', () => {
    const mission: BoardCard = { ...taskCard, id: 'mission', source: 'independent', parentRequirementId: undefined };
    const unlinked = { ...taskCard, id: 'unlinked', parentRequirementId: undefined };
    const board: BoardResponse = { generatedAt: 'now', columns: [
        { status: 'pending', count: 1, groups: [{ source: 'independent', requirementTitle: '临时任务', cards: [mission] }] },
        { status: 'in_progress', count: 1, groups: [{ requirementTitle: '未关联需求', cards: [unlinked] }] },
    ] };
    const moved = optimisticallyMoveWorkbenchCard(board, { source: 'independent', cardId: 'mission', sourceStatus: 'pending', targetStatus: 'in_progress', expectedUpdatedAt: mission.updatedAt });
    const column = consolidateWorkbenchColumnGroups(moved.columns[1]);
    expect(column.groups.map(group => group.cards[0].id)).toEqual(['unlinked', 'mission']);
    expect(column.groups[1].source).toBe('independent');
    expect(column.count).toBe(2);
    expect(updateOptimisticWorkbenchCardTitle(moved, 'mission', '新标题').columns[1].groups[1].cards[0].title).toBe('新标题');
});


describe('FEAT-d230 Bug 状态机与组身份', () => {
    const columns = { new: 'pending', reopened: 'pending', suspended: 'pending', handling: 'in_progress', resolved: 'pending_review', closed: 'completed' } as const;
    const allowedTargets = {
        new: ['in_progress', 'pending_review'], reopened: ['pending_review'], suspended: ['in_progress', 'pending_review'],
        handling: ['pending_review'], resolved: ['pending', 'completed'], closed: ['pending'],
    };
    for (const state of Object.keys(columns) as Array<keyof typeof columns>) {
        for (const target of ['pending', 'in_progress', 'pending_review', 'completed'] as const) {
            it(`${state} → ${target} respects Bug FSM including same-column no-op`, () => {
                const bug: BoardCard = { ...taskCard, id: 'bug:b1', kind: 'bug', status: columns[state], bug: { id: 'b1', status: state } };
                const result = resolveWorkbenchDrop(bug, target);
                if (allowedTargets[state].includes(target)) expect(result).toMatchObject({ cardId: 'bug:b1', targetStatus: target });
                else expect(result).toBeNull();
            });
        }
    }
    it('does not merge production, unlinked Bug, unlinked task and independent groups', () => {
        const kinds = ['production_bug', 'unlinked_bug', 'requirement', 'independent'] as const;
        const result = consolidateWorkbenchColumnGroups({ status: 'pending', count: 4, groups: kinds.map((kind, index) => ({
            kind, ...(kind === 'independent' ? { source: 'independent' as const } : {}), requirementTitle: kind,
            cards: [{ ...taskCard, id: String(index), parentRequirementId: undefined }],
        })) });
        expect(result.groups.map(group => group.kind)).toEqual(kinds);
        expect(result.groups.map(group => group.cards.length)).toEqual([1, 1, 1, 1]);
    });
    it('keeps fixed groups separate after merging the next page and deduplicates Bug IDs', () => {
        const prod: BoardCard = { ...taskCard, id: 'bug:p', kind: 'bug', parentRequirementId: undefined, parentRequirementTitle: undefined, bug: { id: 'p', status: 'new', discoveryPhase: 'prod' } };
        const other: BoardCard = { ...prod, id: 'bug:u', bug: { id: 'u', status: 'new', discoveryPhase: 'test' } };
        const value: BoardResponse = { generatedAt: 'now', columns: [{ status: 'pending', count: 2, groups: [{ kind: 'production_bug', requirementTitle: '生产Bug', cards: [prod] }] }] };
        const merged = mergeWorkbenchBoardColumnPage(value, { generatedAt: 'now', column: { status: 'pending', count: 2, groups: [
            { kind: 'production_bug', requirementTitle: '生产Bug', cards: [prod] },
            { kind: 'unlinked_bug', requirementTitle: '未关联需求的Bug', cards: [other] },
        ] } });
        expect(merged.columns[0].groups.map(group => group.kind)).toEqual(['production_bug', 'unlinked_bug']);
        expect(merged.columns[0].groups.flatMap(group => group.cards).map(card => card.id)).toEqual(['bug:p', 'bug:u']);
    });
});


describe('production and canary Bug retrospective drops', () => {
    it.each(['prod', 'canary'])('blocks both completion columns for %s', (phase) => {
        const card: BoardCard = { ...taskCard, kind: 'bug', status: 'in_progress', bug: { id: 'b', status: 'handling', discoveryPhase: phase } };
        expect(resolveWorkbenchDrop(card, 'pending_review')).toBeNull();
        expect(resolveWorkbenchDrop(card, 'completed')).toBeNull();
        expect(resolveWorkbenchDrop({ ...card, status: 'pending_review', bug: { ...card.bug!, status: 'resolved' } }, 'completed')).toBeNull();
        expect(resolveWorkbenchDrop({ ...card, status: 'pending', bug: { ...card.bug!, status: 'new' } }, 'in_progress')).toMatchObject({ bugStatus: 'handling' });
    });
});


describe('Bug-only requirement group ordering across pages', () => {
    const key = (id: string): WorkbenchGroupSortKey => ({ referenceDay: '2026-10-08', actionRank: 1, urgencyRank: 9, taskPriorityRank: 9, overdueRank: 1, unscheduledRank: 1, distanceDays: 0, id });
    const bug = (id: string, priority: string): BoardCard => ({ ...taskCard, id: `bug:${id}`, kind: 'bug', priority, bug: { id, status: 'handling', discoveryPhase: 'prod' } });
    it('interleaves later task groups with Bug-only groups without using Bug priority for group order', () => {
        const board: BoardResponse = { generatedAt: '2026-10-08', columns: [{ status: 'pending', count: 4, groups: [
            { requirementId: 'completed-a', requirementTitle: '已完成需求 A', sortKey: key('a-bug'), cards: [bug('b-bug', 'P0'), bug('a-bug', 'P4')] },
            { requirementId: 'completed-z', requirementTitle: '已完成需求 Z', sortKey: key('z-bug'), cards: [bug('z-bug', 'P0')] },
        ] }] };
        const merged = mergeWorkbenchBoardColumnPage(board, { generatedAt: '2026-10-08', column: { status: 'pending', count: 4, groups: [
            { requirementId: 'task-req', requirementTitle: '任务需求', sortKey: key('m-task'), cards: [{ ...taskCard, id: 'm-task' }] },
        ] } });
        expect(merged.columns[0].groups.map(group => group.requirementId)).toEqual(['completed-a', 'task-req', 'completed-z']);
        expect(merged.columns[0].groups[0].cards.map(card => card.id)).toEqual(['bug:b-bug', 'bug:a-bug']);
    });
    it('uses the task anchor when a later page supplies tasks for a Bug-only group', () => {
        const board: BoardResponse = { generatedAt: '2026-10-08', columns: [{ status: 'pending', count: 3, groups: [
            { requirementId: 'a', requirementTitle: 'A', sortKey: key('a-bug'), cards: [bug('a-bug', 'P0')] },
            { requirementId: 'b', requirementTitle: 'B', sortKey: key('m-task'), cards: [{ ...taskCard, id: 'm-task' }] },
        ] }] };
        const merged = mergeWorkbenchBoardColumnPage(board, { generatedAt: '2026-10-08', column: { status: 'pending', count: 3, groups: [
            { requirementId: 'a', requirementTitle: 'A', sortKey: key('z-task'), cards: [{ ...taskCard, id: 'z-task' }] },
        ] } });
        expect(merged.columns[0].groups.map(group => group.requirementId)).toEqual(['b', 'a']);
        expect(merged.columns[0].groups[1].cards.map(card => card.id)).toEqual(['z-task', 'bug:a-bug']);
    });
});
