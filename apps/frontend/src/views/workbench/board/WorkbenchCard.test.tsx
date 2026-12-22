import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BoardCard } from '@/api/workbenchApi';
import { WorkbenchCard, WorkbenchCardDragPreview } from './WorkbenchCard';
import { bugProgressFixture } from './bugProgressTestFixtures';

const mocks = vi.hoisted(() => ({
    useUsersQuery: vi.fn(),
}));

vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: mocks.useUsersQuery,
}));

describe('WorkbenchCard', () => {
    beforeEach(() => {
        mocks.useUsersQuery.mockReset();
        mocks.useUsersQuery.mockReturnValue({ data: undefined, isFetching: false, isError: false });
    });

    it.each(['task', 'bug'] as const)('shows %s actions without a rank for a visible non-assignee', (kind) => {
        const card: BoardCard = {
            id: 'watched', kind, title: '关注的工作项', priority: 'P1', status: 'pending_review', hasMaterials: false,
            updatedAt: 'now', assignee: { id: 'other', name: '执行人' }, assignees: [{ id: 'other', name: '执行人' }],
            recommendationRank: null, canEdit: false,
            ...(kind === 'bug' ? { bugProgress: bugProgressFixture } : { taskProgress: { ...bugProgressFixture, resultId: 'task-result' } }),
        };
        const onOpen = vi.fn();
        const { rerender, container } = render(<WorkbenchCard card={card} users={[]} onOpen={onOpen} onTitleChange={vi.fn()} onScheduleChange={vi.fn()} onAssigneeChange={vi.fn()} />);
        fireEvent.click(screen.getByText('立即回归验证'));
        expect(onOpen).toHaveBeenCalledWith(card);
        expect(screen.queryByLabelText(/推荐处理顺序/)).toBeNull();
        expect(container.querySelectorAll('[data-executor-id]')).toHaveLength(1);
        rerender(<WorkbenchCard card={{ ...card, recommendationRank: 2 }} users={[]} onOpen={onOpen} onTitleChange={vi.fn()} onScheduleChange={vi.fn()} onAssigneeChange={vi.fn()} />);
        expect(screen.getByLabelText('推荐处理顺序 2').textContent).toBe('#2');
    });

    it.each(['task', 'bug'] as const)('places the %s type beside its title and AI above properties, including drag preview', (kind) => {
        const card: BoardCard = { id: 'layout', kind, title: '卡片信息层级', priority: 'P1', status: 'pending_review', hasMaterials: false,
            updatedAt: 'now', assignee: { id: 'u', name: '执行人' },
            ...(kind === 'bug' ? { bugProgress: bugProgressFixture } : { taskProgress: { ...bugProgressFixture, resultId: 'task' } }),
        };
        const props = { users: [], onOpen: vi.fn(), onTitleChange: vi.fn(), onScheduleChange: vi.fn(), onAssigneeChange: vi.fn() };
        const { container, rerender } = render(<WorkbenchCard card={card} {...props} />);
        function check() {
            const type = container.querySelector(`[role="img"][aria-label="${kind === 'bug' ? '缺陷' : '任务'}"]`)!;
            expect(type.parentElement?.textContent).toContain(card.title);
            expect(type.textContent).toBe('');
            const advice = screen.getByTestId('task-progress-recommendation');
            const priority = container.querySelector('[aria-label="优先级 P1"]')!;
            expect(type.compareDocumentPosition(advice) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
            expect(advice.compareDocumentPosition(priority) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        }
        check();
        rerender(<WorkbenchCardDragPreview card={card} />);
        check();
    });

    it('shows only canonical executors, deduplicates and truncates at three without an empty-array fallback', () => {
        const users = Array.from({ length: 5 }, (_, index) => ({ id: `executor-${index}`, name: `执行人${index}` }));
        const card: BoardCard = { id: 'bug', kind: 'bug', title: 'Bug', priority: 'P1', status: 'pending', hasMaterials: false, updatedAt: 'now', assignee: { id: 'watcher', name: '关注人' }, assignees: [...users, users[0]] };
        const { container, rerender } = render(<WorkbenchCardDragPreview card={card} />);
        expect([...container.querySelectorAll('[data-executor-id]')].map(node => node.getAttribute('data-executor-id'))).toEqual(users.slice(0, 3).map(user => user.id));
        expect(screen.getByText('+2')).toBeTruthy();
        expect(screen.queryByText('关注人')).toBeNull();
        rerender(<WorkbenchCardDragPreview card={{ ...card, assignees: [] }} />);
        expect(container.querySelectorAll('[data-executor-id]')).toHaveLength(0);
        expect(screen.getByLabelText('暂无执行人')).toBeTruthy();
    });

    it.each(['UPDATING', 'DATA_ERROR', 'REMOVED'])('does not present an old Bug action in %s', (calculationState) => {
        const card: BoardCard = { id: 'bug', kind: 'bug', title: 'Bug', priority: 'P1', status: 'pending_review', hasMaterials: false, updatedAt: 'now', assignee: { id: 'user', name: '执行人' }, bugProgress: { ...bugProgressFixture, calculationState } };
        render(<WorkbenchCard card={card} users={[]} onOpen={vi.fn()} onTitleChange={vi.fn()} onScheduleChange={vi.fn()} onAssigneeChange={vi.fn()} />);
        expect(screen.queryByText('立即回归验证')).toBeNull();
        if (calculationState === 'REMOVED') expect(screen.queryByTestId('task-progress-recommendation')).toBeNull();
        else expect(screen.getByText(calculationState === 'UPDATING' ? '正在更新判断' : '判断信息异常')).toBeTruthy();
    });

    it('shows a green Bug result without inventing a task schedule action', () => {
        const card: BoardCard = { id: 'green', kind: 'bug', title: '挂起 Bug', priority: 'P1', status: 'pending', hasMaterials: false, updatedAt: 'now', assignee: { id: '', name: '' }, assignees: [], bugProgress: { ...bugProgressFixture, urgency: 'GREEN', actionRequired: false, actionText: '' } };
        render(<WorkbenchCard card={card} users={[]} onOpen={vi.fn()} onTitleChange={vi.fn()} onScheduleChange={vi.fn()} onAssigneeChange={vi.fn()} />);
        expect(screen.getByText('暂不需要行动')).toBeTruthy();
        expect(screen.queryByText('按计划推进')).toBeNull();
        expect(screen.getByRole('button', { name: '负责人' }).getAttribute('title')).toBe('暂无执行人');
    });

    it.each(['default', 'review', 'release', undefined])('uses the same deadline label for operation subtype %s in card and drag preview', (taskSubType) => {
        const card: BoardCard = {
            id: 'operation', kind: 'task', taskKind: 'operation', taskSubType,
            title: '操作任务', priority: 'P2', status: 'pending', hasMaterials: false,
            scheduleStart: '2026-10-12T00:00:00Z', scheduleEnd: '2026-10-18T15:59:59Z',
            updatedAt: '2026-10-12T00:00:00Z', assignee: { id: 'user', name: '经办人' },
        };
        const props = { users: [], onOpen: vi.fn(), onTitleChange: vi.fn(), onScheduleChange: vi.fn(), onAssigneeChange: vi.fn() };
        const { rerender } = render(<><WorkbenchCard card={card} {...props} /><WorkbenchCardDragPreview card={card} /></>);
        expect(screen.getAllByText('10-18 完成')).toHaveLength(2);
        expect(screen.queryByText('10/12-10/18')).toBeNull();

        const noDeadline = { ...card, scheduleEnd: '' };
        rerender(<><WorkbenchCard card={noDeadline} {...props} /><WorkbenchCardDragPreview card={noDeadline} /></>);
        expect(screen.getAllByText('未排期')).toHaveLength(2);
        expect(screen.queryByText('10/12')).toBeNull();
        expect(screen.getAllByText('未排期')[0].closest('button')?.className).toContain('text-[var(--color-icon-icon-tertiary,#A0A3A7)]');

        const independent = { ...card, source: 'independent' as const };
        rerender(<><WorkbenchCard card={independent} {...props} /><WorkbenchCardDragPreview card={independent} /></>);
        expect(screen.getAllByText('10/12-10/18')).toHaveLength(2);
    });

    it.each([false, true])('preserves operation schedule save and rollback behavior (failure=%s)', async (fails) => {
        const card: BoardCard = {
            id: 'operation-save', kind: 'task', taskKind: 'operation', title: '操作任务',
            priority: 'P2', status: 'pending', hasMaterials: false,
            scheduleStart: '2026-10-12', scheduleEnd: '2026-10-18',
            updatedAt: '2026-10-12', assignee: { id: 'user', name: '经办人' },
        };
        const onScheduleChange = vi.fn(async () => { if (fails) throw new Error('save failed'); });
        render(<WorkbenchCard card={card} users={[]} onOpen={vi.fn()} onTitleChange={vi.fn()} onAssigneeChange={vi.fn()} onScheduleChange={onScheduleChange} />);
        fireEvent.click(screen.getByText('10-18 完成'));
        fireEvent.click(await screen.findByRole('button', { name: '未排期' }));
        await waitFor(() => expect(onScheduleChange).toHaveBeenCalledWith(card, card.scheduleStart, undefined));
        await waitFor(() => expect(screen.getByText(fails ? '10-18 完成' : '未排期')).toBeTruthy());
    });

    it('renders a lightweight, non-interactive drag preview', () => {
        const card: BoardCard = {
            id: 'preview-1', kind: 'task', title: '拖拽预览', priority: 'P1', status: 'pending', hasMaterials: false,
            overdueHint: true,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };

        const { container } = render(<WorkbenchCardDragPreview card={card} />);

        expect(screen.getByText('拖拽预览')).toBeTruthy();
        expect(screen.getByLabelText('优先级 P1')).toBeTruthy();
        expect(screen.getByLabelText('任务')).toBeTruthy();
        expect(screen.queryByRole('button')).toBeNull();
        expect(container.querySelector('svg[viewBox="0 0 12 12"]')).toBeNull();
        expect(document.querySelector('.ant-picker')).toBeNull();
        expect(container.querySelector('article')?.className).toContain('border-[var(--color-text-text-brand,var(--app-accent))]');
        expect(container.querySelector('article')?.className).toContain('bg-[var(--color-cmpt-bluefunct-bg,#ebf6ff)]');
        expect(container.querySelector('article')?.className).toContain('rounded-[8px]');
        expect(container.querySelector('article')?.className).toContain('shadow-[0_4px_14px_rgba(0,0,0,0.08)]');
        expect(container.querySelector('article')?.className).not.toContain('rotate-');
        expect(container.querySelector('article')?.className).not.toContain('app-shadow-floating');
        const scheduleIcon = container.querySelector('svg[viewBox="0 0 14 14"]');
        expect(scheduleIcon?.getAttribute('class')).toContain('h-[14px]');
        expect(scheduleIcon?.getAttribute('class')).toContain('w-[14px]');
        const overdueTag = screen.getByText('已超期').parentElement;
        expect(overdueTag?.className).toContain('!h-[14px]');
        expect(overdueTag?.className).toContain('!w-[38px]');
        expect(overdueTag?.className).toContain('!rounded-[2px]');
        expect(overdueTag?.className).toContain('!text-[10px]');
        expect(overdueTag?.className).toContain('!font-normal');
        expect(overdueTag?.className).toContain('!leading-[1.3]');
    });

    it('renders the compact Figma card and opens the shared schedule range picker', async () => {
        const card: BoardCard = {
            id: 'work-1',
            kind: 'task',
            title: '完整卡片拖动预览',
            priority: 'P1',
            status: 'in_progress',
            hasMaterials: true,
            scheduleStart: '2026-08-24T00:00:00Z',
            scheduleEnd: '2026-08-28T15:59:59Z',
            updatedAt: '2026-08-24T00:00:00Z',
            assignee: { id: 'user-1', name: 'Hankin' },
        };

        const { container } = render(
            <WorkbenchCard
                card={card}
                users={[]}
                onOpen={() => undefined}
                onTitleChange={() => undefined}
                onScheduleChange={async () => undefined}
                onAssigneeChange={async () => undefined}
            />,
        );

        expect(screen.getByText('完整卡片拖动预览')).toBeTruthy();
        expect(screen.getByRole('img', { name: '任务' })).toBeTruthy();
        expect(screen.queryByText('任务')).toBeNull();
        expect(screen.getByRole('img', { name: '优先级 P1' })).toBeTruthy();
        expect(screen.getByText('P1')).toBeTruthy();
        for (const label of ['任务', '优先级 P1']) {
            const icon = screen.getByRole('img', { name: label });
            fireEvent.mouseEnter(icon);
            expect(screen.getByRole('tooltip').textContent).toBe(label);
            fireEvent.mouseLeave(icon);
            expect(screen.queryByRole('tooltip')).toBeNull();
        }
        expect(screen.getByText('08/24-08/28')).toBeTruthy();
        expect(screen.getByText('08/24-08/28').closest('button')?.className).toContain('workbench-card-chip');
        expect(screen.getByText('08/24-08/28').closest('button')?.closest('.shrink-0')).toBeTruthy();
        expect(screen.getByText('08/24-08/28').className).toContain('whitespace-nowrap');
        expect(screen.getByText('08/24-08/28').className).not.toContain('truncate');
        expect(screen.queryByRole('button', { name: /状态：/ })).toBeNull();
        expect(screen.queryByText('处理中')).toBeNull();
        expect(container.querySelector('article')?.className).toContain('min-h-[74px]');
        expect(container.querySelector('article')?.className).toContain('px-2');
        expect(container.querySelector('article')?.className).toContain('bg-[var(--workbench-card-background)]');
        expect(container.querySelector('article')?.className).toContain('hover:outline-[var(--color-icon-icon-secondary)]');
        expect(container.querySelector('article')?.className).not.toContain('hover:border-');
        expect(container.querySelector('article')?.className).not.toContain('hover:shadow-sm');
        expect(container.querySelector('article')?.hasAttribute('draggable')).toBe(false);
        expect(screen.getByRole('button', { name: '负责人' })).toBeTruthy();
        expect(container.innerHTML).not.toContain('--color-brand-primary');
        expect(container.innerHTML).toContain('--app-accent');

        const scheduleButton = screen.getByText('08/24-08/28').closest('button');
        expect(scheduleButton?.className).toContain('gap-0.5');
        expect(scheduleButton?.className).toContain('text-[var(--color-icon-icon-secondary,#484B51)]');
        expect(scheduleButton?.className).toContain('border-0');
        const scheduleIcon = scheduleButton?.querySelector('svg');
        expect(scheduleIcon?.getAttribute('class')).toContain('h-[14px]');
        expect(scheduleIcon?.getAttribute('class')).toContain('w-[14px]');
        expect(scheduleIcon?.getAttribute('class')).toContain('text-[var(--color-icon-icon-tertiary,#A0A3A7)]');
        expect(scheduleButton?.closest('.gap-1')).not.toBeNull();
        expect(screen.getByRole('button', { name: '负责人' }).parentElement?.className).toContain('ml-auto');
        expect(scheduleButton?.getAttribute('aria-expanded')).toBe('false');
        fireEvent.click(screen.getByText('08/24-08/28'));
        await waitFor(() => expect(scheduleButton?.getAttribute('aria-expanded')).toBe('true'));
        expect(screen.getByRole('button', { name: '未排期' })).toBeTruthy();

        fireEvent.mouseDown(document.body);
        await waitFor(() => expect(container.querySelector('article')).toBeTruthy());
    });

    it('shows the deadline for a task without a start date without changing its schedule', () => {
        const card: BoardCard = {
            id: 'deadline-only', kind: 'task', title: '线上验收', priority: 'P2', status: 'pending', hasMaterials: false,
            scheduleEnd: '2026-10-14T15:59:59Z',
            updatedAt: '2026-10-14T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };
        const onScheduleChange = vi.fn(async () => undefined);

        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={onScheduleChange} onAssigneeChange={async () => undefined} />,
        );

        expect(screen.getByText('10/14').closest('button')).toBeTruthy();
        expect(screen.queryByText('未排期')).toBeNull();
        expect(onScheduleChange).not.toHaveBeenCalled();
    });

    it('uses the tertiary icon color for an unscheduled label and calendar icon', () => {
        const card: BoardCard = {
            id: 'work-unscheduled', kind: 'task', title: '未排期任务', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };

        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );

        const scheduleButton = screen.getByText('未排期').closest('button');
        expect(scheduleButton?.className).toContain('text-[var(--color-icon-icon-tertiary,#A0A3A7)]');
        expect(scheduleButton?.querySelector('svg')?.getAttribute('class')).toContain('text-[var(--color-icon-icon-tertiary,#A0A3A7)]');
    });

    it('renders the backend task progress recommendation without adding an action interaction', () => {
        const card: BoardCard = {
            id: 'work-progress', kind: 'task', title: '推进任务', priority: 'P0', status: 'in_progress', hasMaterials: false,
            updatedAt: '2026-09-04T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
            taskProgress: {
                resultId: 'result-1', resultType: 'BLOCKED', urgency: 'RED', actionRequired: true,
                actionCode: 'RESOLVE_BLOCKER', actionText: '跟进回调接口', reasonText: '依赖尚未提供',
                calculationState: 'VALID', evaluatedAt: '2026-09-04T00:00:00Z', abeeProjectionStatus: 'CREATED', abeeLocatable: true,
            },
        };
        render(<WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />);

        expect(screen.getByText('需要行动')).toBeTruthy();
        expect(screen.getByText('跟进回调接口')).toBeTruthy();
        expect(screen.queryByRole('button', { name: '跟进回调接口' })).toBeNull();
        expect(screen.getByTestId('task-progress-recommendation').title).toContain('阻塞待解');
    });

    it('hides the task progress recommendation for completed cards', () => {
        const card: BoardCard = {
            id: 'work-progress-completed', kind: 'task', title: '已完成任务', priority: 'P0', status: 'completed', hasMaterials: false,
            updatedAt: '2026-09-04T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
            taskProgress: {
                resultId: 'result-1', resultType: 'BLOCKED', urgency: 'RED', actionRequired: true,
                actionCode: 'RESOLVE_BLOCKER', actionText: '跟进回调接口', reasonText: '依赖尚未提供',
                calculationState: 'VALID', evaluatedAt: '2026-09-04T00:00:00Z', abeeProjectionStatus: 'CREATED', abeeLocatable: true,
            },
        };

        render(<WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />);

        expect(screen.queryByTestId('task-progress-recommendation')).toBeNull();
        expect(screen.queryByText('跟进回调接口')).toBeNull();
    });

    it.each([
        ['SCHEDULE_MISSING', 'YELLOW', true, '信息不完整'],
        ['ON_TRACK', 'GREEN', false, '暂不需要行动'],
    ] as const)('keeps the last %s recommendation visible while recalculating', (resultType, urgency, actionRequired, label) => {
        const card: BoardCard = {
            id: 'work-updating', kind: 'task', title: '推进任务', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-09-04T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
            taskProgress: {
                resultId: 'result-1', resultType, urgency, actionRequired,
                actionCode: 'WAIT', actionText: '上次有效行动建议', reasonText: '判断依据',
                calculationState: 'WAITING_AI_RESULT', evaluatedAt: '2026-09-04T00:00:00Z', abeeProjectionStatus: 'CREATED', abeeLocatable: true,
            },
        };
        const props = { users: [], onOpen: () => undefined, onTitleChange: () => undefined, onScheduleChange: async () => undefined, onAssigneeChange: async () => undefined };
        const { rerender } = render(<WorkbenchCard card={card} {...props} />);
        expect(screen.getByText(label)).toBeTruthy();
        expect(screen.getByText('上次有效行动建议')).toBeTruthy();
        expect(screen.getByText('更新中')).toBeTruthy();
        rerender(<WorkbenchCard card={{ ...card, taskProgress: undefined }} {...props} />);
        expect(screen.queryByTestId('task-progress-recommendation')).toBeNull();
    });

    it('shows the overdue tag in the title row using semantic error colors', () => {
        const card: BoardCard = {
            id: 'work-overdue', kind: 'task', title: '库存扣减接口实现', priority: 'P1', status: 'pending', hasMaterials: false,
            overdueHint: true, updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };

        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );

        const overdueTag = screen.getByText('已超期').parentElement;
        expect(overdueTag?.className).toContain('!h-[14px]');
        expect(overdueTag?.className).toContain('!w-[38px]');
        expect(overdueTag?.className).toContain('!rounded-[2px]');
        expect(overdueTag?.className).toContain('!text-[10px]');
        expect(overdueTag?.className).toContain('bg-tag-priority-p0-bg');
        expect(overdueTag?.className).toContain('text-tag-priority-p0-fg');
        expect(overdueTag?.nextElementSibling).toBeNull();
    });

    it('does not mark completed tasks as overdue', () => {
        const baseCard: BoardCard = {
            id: 'work-not-overdue', kind: 'task', title: '无需超期标签', priority: 'P1', status: 'completed', hasMaterials: false,
            overdueHint: true, updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };
        const props = {
            users: [], onOpen: () => undefined, onTitleChange: () => undefined,
            onScheduleChange: async () => undefined, onAssigneeChange: async () => undefined,
        };
        const { rerender } = render(<WorkbenchCard card={baseCard} {...props} />);
        expect(screen.queryByText('已超期')).toBeNull();

        rerender(<WorkbenchCard card={{ ...baseCard, id: 'bug-overdue', kind: 'bug', status: 'pending' }} {...props} />);
        expect(screen.getByText('已超期')).toBeTruthy();
    });

    it('searches assignees through the users API instead of filtering the first page locally', async () => {
        const card: BoardCard = {
            id: 'work-assignee-search', kind: 'task', title: '搜索负责人', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };
        mocks.useUsersQuery.mockImplementation((query: { keyword?: string }) => ({
            data: query.keyword === 'sally' ? {
                list: [{
                    id: 'user-sally', userKey: 'sally', username: 'Sally', status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0,
                }],
                total: 1,
            } : undefined,
            isFetching: false,
            isError: false,
        }));

        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );

        fireEvent.click(screen.getByRole('button', { name: '负责人' }));
        fireEvent.change(screen.getByPlaceholderText('搜索负责人'), { target: { value: 'sally' } });

        await waitFor(() => expect(mocks.useUsersQuery).toHaveBeenLastCalledWith(
            { status: 'ACTIVE', keyword: 'sally', page: 1, pageSize: 20 },
            { enabled: true, staleTime: 5 * 60_000 },
        ));
        expect(await screen.findByText('Sally')).toBeTruthy();
    });

    it('uses a loading indicator without rendering searching copy', () => {
        const card: BoardCard = {
            id: 'work-assignee-searching', kind: 'task', title: '搜索负责人', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };
        mocks.useUsersQuery.mockReturnValue({ data: undefined, isFetching: true, isError: false });

        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );

        fireEvent.click(screen.getByRole('button', { name: '负责人' }));
        fireEvent.change(screen.getByPlaceholderText('搜索负责人'), { target: { value: 'sa' } });

        expect(screen.queryByText('搜索中…')).toBeNull();
    });

    it('uses 40px assignee options, shows selection, and can reopen after changing assignee', async () => {
        const card: BoardCard = {
            id: 'work-assignee-edit', kind: 'task', title: '连续修改负责人', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Mikin UI' },
        };
        const users = [
            { id: 'user-1', userKey: 'mikin-ui', username: 'Mikin UI', status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0 },
            { id: 'user-2', userKey: 'witta', username: 'Witta SEO', status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0 },
        ];
        const onAssigneeChange = vi.fn().mockResolvedValue(undefined);
        const { container } = render(
            <WorkbenchCard
                card={card}
                users={users}
                onOpen={() => undefined}
                onTitleChange={() => undefined}
                onScheduleChange={async () => undefined}
                onAssigneeChange={onAssigneeChange}
            />,
        );

        const assigneeButton = screen.getByRole('button', { name: '负责人' });
        expect(assigneeButton.className).toContain('hover:shadow');
        expect(assigneeButton.className).toContain('aria-expanded:shadow');
        fireEvent.click(assigneeButton);

        expect(screen.getByRole('listbox').className).toContain('!pl-2');
        expect(screen.getByRole('listbox').className).toContain('!pr-0');
        expect(screen.getByRole('listbox').className).toContain('!py-0');
        expect(screen.getByRole('listbox').className).not.toContain('!p-2');
        const selectedOption = screen.getByRole('option', { name: /Mikin UI/ });
        expect(selectedOption.getAttribute('aria-selected')).toBe('true');
        expect(selectedOption.className).toContain('!h-10');
        expect(selectedOption.className).toContain('data-[combobox-selected]');
        expect(screen.getByPlaceholderText('搜索负责人').parentElement?.parentElement?.className).not.toContain('border-b');

        fireEvent.click(screen.getByRole('option', { name: /Witta SEO/ }));
        await waitFor(() => expect(onAssigneeChange).toHaveBeenCalledWith(card, {
            id: 'user-2', name: 'Witta SEO', avatarUrl: undefined,
        }));
        await waitFor(() => expect(screen.getByRole('button', { name: '负责人' }).hasAttribute('disabled')).toBe(false));
        expect(container.querySelector('article > .animate-pulse')).toBeNull();

        fireEvent.click(screen.getByRole('button', { name: '负责人' }));
        expect(screen.getByPlaceholderText('搜索负责人')).toBeTruthy();
    });

    it('keeps the card content visible with lightweight transition feedback and locks actions', () => {
        const card: BoardCard = {
            id: 'work-2', kind: 'task', title: '正在流转的卡片', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };

        const { container } = render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} transitioning transitionLabel="正在移至处理中" />,
        );

        expect(container.querySelector('article')?.getAttribute('aria-busy')).toBe('true');
        expect(screen.getByRole('status').textContent).toContain('正在移至处理中');
        expect(screen.getByRole('status').classList.contains('sr-only')).toBe(true);
        expect(screen.getByText('正在流转的卡片')).toBeTruthy();
        expect(screen.getByRole('button', { name: '负责人' }).hasAttribute('disabled')).toBe(true);
        expect(container.querySelector('.animate-pulse')).toBeTruthy();
        expect(container.querySelector('article')?.className).toContain('!outline-[var(--color-line-border-strong,#dfe0e2)]');
        expect(container.querySelector('article')?.className).toContain('!bg-[var(--color-bg-secondary,#fafafa)]');
        expect(container.querySelector('article')?.className).not.toContain('shadow-sm');
    });

    it('highlights the card after it is located in the target lane', () => {
        const card: BoardCard = {
            id: 'work-located', kind: 'task', title: '已定位卡片', priority: 'P1', status: 'in_progress', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };

        const { container } = render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} located />,
        );

        expect(container.querySelector('article')?.className).toContain('!outline-[var(--color-line-border-strong,#dfe0e2)]');
        expect(container.querySelector('article')?.className).toContain('!bg-[var(--color-bg-secondary,#fafafa)]');
        expect(container.querySelector('article')?.className).not.toContain('shadow-[0_0_0_3px');
    });

    it('does not render a status control on cards', () => {
        const card: BoardCard = {
            id: 'work-status', kind: 'task', title: '可修改状态', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };
        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );

        expect(screen.queryByRole('button', { name: /状态：/ })).toBeNull();
    });

    it('does not render a status control for completed cards', () => {
        const card: BoardCard = {
            id: 'work-completed', kind: 'task', title: '已完成卡片', priority: 'P1', status: 'completed', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };

        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );

        expect(screen.queryByRole('combobox')).toBeNull();
        expect(screen.queryByRole('button', { name: /状态：/ })).toBeNull();
    });

    it('only enters title editing when the title text itself is clicked', () => {
        const card: BoardCard = {
            id: 'work-3', kind: 'task', title: '需求验收', priority: 'P1', status: 'pending', hasMaterials: false,
            updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };
        const onOpen = vi.fn();
        const { container } = render(
            <WorkbenchCard card={card} users={[]} onOpen={onOpen} onTitleChange={() => undefined} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );
        const titleButton = screen.getByRole('button', { name: '需求验收' });
        const dragHint = container.querySelector('[title="拖动卡片"]');
        expect(titleButton.getAttribute('title')).toBe(card.title);

        expect(titleButton.className).toContain('box-border');
        expect(titleButton.className).toContain('h-[28px]');
        expect(titleButton.className).toContain('min-h-[28px]');
        expect(titleButton.className).toContain('max-h-[28px]');
        expect(titleButton.parentElement?.className).toContain('h-[28px]');
        expect(titleButton.parentElement?.className).toContain('min-h-[28px]');
        expect(titleButton.parentElement?.className).toContain('max-h-[28px]');
        expect(titleButton.className).toContain('w-fit');
        expect(titleButton.className).toContain('max-w-full');
        expect(titleButton.className).not.toContain('flex-1');
        expect(titleButton.firstElementChild?.className).not.toContain('flex-1');
        expect(titleButton.firstElementChild?.className).toContain('truncate');
        expect(titleButton.className).toContain('hover:bg-[var(--color-cmpt-input,#f5f6f7)]');
        expect(container.querySelector('article')?.className).not.toContain('hover:border-');
        expect(titleButton.parentElement?.className).not.toContain('hover:bg-');
        expect(dragHint).toBeNull();
        expect(screen.queryByRole('button', { name: '拖动「需求验收」' })).toBeNull();

        fireEvent.click(titleButton.parentElement as HTMLElement);
        expect(screen.queryByRole('textbox', { name: '编辑工作项名称' })).toBeNull();
        expect(onOpen).toHaveBeenCalledTimes(1);

        fireEvent.click(titleButton);
        expect(screen.getByRole('textbox', { name: '编辑工作项名称' })).toBeTruthy();
        expect(onOpen).toHaveBeenCalledTimes(1);
        expect(container.querySelector('article')).toBeTruthy();
    });

    it('closes title editing immediately and delegates persistence to the board', () => {
        const card: BoardCard = {
            id: 'work-title', kind: 'task', title: '旧标题', priority: 'P1', status: 'pending', hasMaterials: false,
            overdueHint: true, updatedAt: '2026-08-24T00:00:00Z', assignee: { id: 'user-1', name: 'Hankin' },
        };
        const onTitleChange = vi.fn();
        render(
            <WorkbenchCard card={card} users={[]} onOpen={() => undefined} onTitleChange={onTitleChange} onScheduleChange={async () => undefined} onAssigneeChange={async () => undefined} />,
        );

        expect(screen.getByText('已超期')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '旧标题' }));
        const input = screen.getByRole('textbox', { name: '编辑工作项名称' });
        expect(screen.queryByText('已超期')).toBeNull();
        expect(input.className).toContain('box-border');
        expect(input.className).toContain('h-[28px]');
        expect(input.className).toContain('min-h-[28px]');
        expect(input.className).toContain('max-h-[28px]');
        expect(input.className).toContain('px-1.5');
        expect(input.className).toContain('py-[5px]');
        expect(input.className).toContain('leading-[16px]');
        expect(input.className).toContain('rounded-[4px]');
        expect(input.className).toContain('border-[var(--color-text-text-primary,#070808)]');
        expect(input.className).toContain('bg-[var(--color-cmpt-input,#f5f6f7)]');
        expect(input.className).toContain('text-[12px]');
        expect(input.parentElement?.className).toContain('h-[28px]');
        expect(input.parentElement?.className).toContain('min-h-[28px]');
        expect(input.parentElement?.className).toContain('max-h-[28px]');
        expect(input.parentElement?.querySelector('svg')).toBeNull();
        fireEvent.change(input, { target: { value: ' 新标题 ' } });
        fireEvent.keyDown(input, { key: 'Enter' });

        expect(screen.queryByRole('textbox', { name: '编辑工作项名称' })).toBeNull();
        expect(screen.getByRole('button', { name: '新标题' })).toBeTruthy();
        expect(onTitleChange).toHaveBeenCalledOnce();
        expect(onTitleChange).toHaveBeenCalledWith(card, '新标题');
    });
});

it('keeps completed independent task attributes editable while state stays final', () => {
    mocks.useUsersQuery.mockReturnValue({ data: undefined, isFetching: false, isError: false });
    const card: BoardCard = { id: 'done-independent', source: 'independent', kind: 'task', title: '已完成独立任务', priority: 'P2', status: 'completed', updatedAt: 'v1', hasMaterials: false, assignee: { id: 'me', name: '我' } };
    render(<WorkbenchCard card={card} users={[]} onOpen={() => {}} onTitleChange={() => {}} onScheduleChange={async () => {}} onAssigneeChange={async () => {}} />);
    fireEvent.click(screen.getByText('已完成独立任务'));
    expect(screen.getByRole('textbox', { name: '编辑工作项名称' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /状态：/ })).toBeNull();
});


describe('FEAT-d230 Bug 卡片字段', () => {
    const bug: BoardCard = { id: 'bug:b1', kind: 'bug', title: '生产缺陷', status: 'pending', priority: 'P4', hasMaterials: false,
        updatedAt: '2026-09-29T00:00:00Z', assignee: { id: 'u1', name: '经办人' }, parentRequirementId: 'r1', parentRequirementTitle: '关联需求标题',
        bug: { id: 'b1', status: 'new', severity: 'trivial', discoveryPhase: 'prod' } };
    const props = { users: [], onOpen: vi.fn(), onTitleChange: vi.fn(), onScheduleChange: async () => undefined, onAssigneeChange: async () => undefined };
    it('shows stage, linked requirement, defect badge and P4 instead of task schedule', () => {
        render(<WorkbenchCard card={bug} {...props} />);
        expect(screen.getByRole('img', { name: '优先级 P4' })).toBeTruthy();
        expect(screen.getByText('P4')).toBeTruthy();
        expect(screen.getByRole('img', { name: '缺陷' })).toBeTruthy();
        expect(screen.queryByText('缺陷')).toBeNull();
        const phaseTag = screen.getByText('生产');
        expect(phaseTag.parentElement?.querySelector('svg')?.getAttribute('class')).toContain('text-[var(--color-text-text-error)]');
        expect(screen.getByText('关联需求标题')).toBeTruthy();
        expect(screen.queryByText('未排期')).toBeNull();
        expect(screen.getByRole('button', { name: '负责人' })).toBeTruthy();
    });
    it.each([
        ['test', '测试'],
        ['custom_phase', 'custom_phase'],
        [undefined, '未设置'],
    ])('renders Bug phase %s as %s', (discoveryPhase, label) => {
        render(<WorkbenchCard card={{ ...bug, bug: { ...bug.bug!, discoveryPhase } }} {...props} />);
        const phaseTag = screen.getByText(label!);
        expect(screen.getByRole('img', { name: `发现阶段：${label}` }).querySelector('svg')).toBeTruthy();
        fireEvent.mouseOver(phaseTag);
        expect(screen.getByRole('tooltip').textContent).toBe(`发现阶段：${label}`);
    });
    it('does not invent a requirement title for an unlinked Bug', () => {
        render(<WorkbenchCard card={{ ...bug, parentRequirementId: undefined, parentRequirementTitle: undefined }} {...props} />);
        expect(screen.getByText('生产缺陷')).toBeTruthy();
        expect(screen.queryByText('关联需求标题')).toBeNull();
        expect(screen.queryByText('未关联需求')).toBeNull();
    });
});

describe('AI review schedule', () => {
    const card: BoardCard = { id: 'ai-review', kind: 'task', workItemType: 'review', title: '需求信息审查', status: 'pending', priority: 'P1', hasMaterials: false, updatedAt: '2026-09-29T00:00:00Z', assignee: { id: 'u1', name: '经办人' } };
    it.each(['需求信息审查', '需求质量审查', '自定义审查标题'])('uses the AI type rather than title for %s and prevents schedule editing', (title) => {
        const onScheduleChange = vi.fn();
        const onOpen = vi.fn();
        render(<WorkbenchCard card={{ ...card, title, scheduleStart: '2020-01-01', scheduleEnd: '2020-01-02' }} users={[]} onOpen={onOpen} onTitleChange={vi.fn()} onScheduleChange={onScheduleChange} onAssigneeChange={vi.fn()} />);
        const indicator = screen.getByLabelText('AI节点无需排期');
        fireEvent.click(indicator);
        expect(indicator.closest('article')?.querySelector('svg[viewBox="0 0 14 14"]')).toBeNull();
        expect(screen.queryByText('已超期')).toBeNull();
        expect(screen.queryByText('未排期')).toBeNull();
        expect(screen.getByText('无需排期')).toBeTruthy();
        expect(onScheduleChange).not.toHaveBeenCalled();
        expect(onOpen).not.toHaveBeenCalled();
    });
    it('keeps ordinary tasks with the same title schedulable', () => {
        render(<WorkbenchCard card={{ ...card, workItemType: 'task' }} users={[]} onOpen={vi.fn()} onTitleChange={vi.fn()} onScheduleChange={vi.fn()} onAssigneeChange={vi.fn()} />);
        expect(screen.queryByLabelText('AI节点无需排期')).toBeNull();
        expect(screen.getByText('未排期')).toBeTruthy();
    });
    it('uses the same AI indicator in drag previews', () => {
        render(<WorkbenchCardDragPreview card={card} />);
        expect(screen.getByLabelText('AI节点无需排期')).toBeTruthy();
        expect(screen.queryByText('未排期')).toBeNull();
    });
});

describe('验收复核上海逾期边界', () => {
    it.each([
        ['2026-11-09T15:59:59.999Z', false],
        ['2026-11-09T16:00:00.000Z', true],
    ])('卡片及拖动预览在 %s 使用上海日期', (instant, overdue) => {
        vi.useFakeTimers({ toFake: ['Date'] });
        vi.setSystemTime(new Date(instant));
        const card: BoardCard = {
            id: 'acceptance-deadline', kind: 'task', source: 'independent', taskType: 'acceptance',
            title: '验收复核时区边界', priority: 'P2', status: 'pending', hasMaterials: false,
            scheduleStart: '2026-11-02', scheduleEnd: '2026-11-09', updatedAt: '2026-11-02T00:00:00Z',
            assignee: { id: 'reviewer', name: '复核人' },
        };
        const props = { users: [], onOpen: () => undefined, onTitleChange: () => undefined,
            onScheduleChange: async () => undefined, onAssigneeChange: async () => undefined };
        try {
            const { rerender } = render(<><WorkbenchCard card={card} {...props} /><WorkbenchCardDragPreview card={card} /></>);
            expect(screen.queryAllByText('已超期')).toHaveLength(overdue ? 2 : 0);
            const completed = { ...card, status: 'completed' as const };
            rerender(<><WorkbenchCard card={completed} {...props} /><WorkbenchCardDragPreview card={completed} /></>);
            expect(screen.queryByText('已超期')).toBeNull();
        } finally { vi.useRealTimers(); }
    });
});
