import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import type { BoardCard, BoardColumn } from '@/api/workbenchApi';
import { WorkbenchCalendarView } from './WorkbenchCalendarView';
import { periodWeeks, shiftDay, today } from './workbenchViewModel';

const next = shiftDay(periodWeeks(today(), false)[0][0], 14);
const card: BoardCard = { id: 'later', kind: 'task', title: '远期任务', status: 'pending', priority: 'P2', hasMaterials: false,
    assignee: { id: 'u', name: '人' }, updatedAt: 'v1', scheduleStart: next, scheduleEnd: next };
const columns: BoardColumn[] = [{ status: 'pending', count: 1, groups: [{ requirementTitle: '需求', cards: [card] }] }];
const props = { scope: 'all', busy: false, save: vi.fn(), onOpen: vi.fn() };

it('空周引导打开同一个分周浮层，跳转后展示任务、关闭浮层，今天返回当前周', async () => {
    render(<WorkbenchCalendarView {...props} columns={columns} />);
    expect(screen.getByRole('button', { name: '其他周 · 1' })).toBeTruthy();
    expect(screen.getByText('本周暂无事项')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '查看其他周' }));
    const popup = await screen.findByRole('dialog', { name: '其他周的事项 · 1 项' });
    fireEvent.click(popup.querySelector('.wbv-period-option')!);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByRole('button', { name: /远期任务 · 待处理/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '其他周 · 1' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '今天' }));
    expect(screen.getByText('本周暂无事项')).toBeTruthy();
});
it('数据未加载完整时不展示部分总数或错误空态，失败提示可重试', () => {
    const view = render(<WorkbenchCalendarView {...props} columns={[{ ...columns[0], hasMore: true }]} />);
    const loading = screen.getByRole('button', { name: '其他周，加载中' });
    expect(loading.hasAttribute('disabled')).toBe(true);
    expect(within(loading).getByRole('status', { name: '加载中' })).toBeTruthy();
    expect(screen.queryByText('正在统计其他日期的事项…')).toBeNull();
    expect(screen.queryByText('本周暂无事项')).toBeNull();
    expect(screen.queryByRole('button', { name: '其他周 · 1' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '月' }));
    expect(screen.getByRole('button', { name: '其他月份，加载中' })).toBeTruthy();
    view.rerender(<WorkbenchCalendarView {...props} columns={[{ ...columns[0], hasMore: true }]} loadFailed />);
    expect(screen.getByRole('status').textContent).toContain('请在下方重试');
    expect(screen.queryByRole('button', { name: /加载中/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '周' }));
    view.rerender(<WorkbenchCalendarView {...props} columns={columns} />);
    expect(screen.getByRole('button', { name: '其他周 · 1' })).toBeTruthy();
});
it('月模式使用其他月份，筛选结果更新后重新统计', () => {
    const far = { ...card, scheduleStart: shiftDay(today(), 100), scheduleEnd: shiftDay(today(), 100) };
    const view = render(<WorkbenchCalendarView {...props} columns={[{ ...columns[0], groups: [{ requirementTitle: '需求', cards: [far] }] }]} />);
    fireEvent.click(screen.getByRole('button', { name: '月' }));
    expect(screen.getByRole('button', { name: '其他月份 · 1' })).toBeTruthy();
    view.rerender(<WorkbenchCalendarView {...props} scope="mine" columns={[]} />);
    expect(screen.queryByRole('button', { name: '其他月份 · 1' })).toBeNull();
    expect(screen.getByText('本月暂无事项')).toBeTruthy();
});

it('未排期只包含需要排期的任务，保留只读任务，排除 BUG 和无需排期任务', async () => {
    const tasks: BoardCard[] = [
        { ...card, id: 'unscheduled', title: '需要安排日期', scheduleStart: undefined, scheduleEnd: undefined },
        { ...card, id: 'readonly', title: '只读未排期任务', canEdit: false, scheduleStart: undefined, scheduleEnd: undefined },
        { ...card, id: 'review', title: '无需排期审查', workItemType: 'review', scheduleStart: undefined, scheduleEnd: undefined },
        { ...card, id: 'bug', kind: 'bug', title: '创建日期缺失的 BUG', scheduleStart: undefined, scheduleEnd: undefined },
    ];
    render(<WorkbenchCalendarView {...props} columns={[{ ...columns[0], groups: [{ requirementTitle: '需求', cards: tasks }] }]} />);
    fireEvent.click(screen.getByRole('button', { name: '未排期 · 2' }));
    const popup = await screen.findByRole('dialog', { name: '未排期 · 2' });
    expect(within(popup).getByText('需要安排日期')).toBeTruthy();
    expect(within(popup).getByText('只读未排期任务')).toBeTruthy();
    expect(within(popup).queryByText('无需排期审查')).toBeNull();
    expect(within(popup).queryByText('创建日期缺失的 BUG')).toBeNull();
});
it('BUG 依创建日计入其他周，跳转后在周月视图显示，支持详情且不可拖拽排期', async () => {
    const bug: BoardCard = { ...card, id: 'bug', kind: 'bug', title: '按创建日显示的 BUG', createdAt: next, scheduleStart: undefined, scheduleEnd: undefined };
    const onOpen = vi.fn();
    const save = vi.fn();
    render(<WorkbenchCalendarView {...props} onOpen={onOpen} save={save} columns={[{ ...columns[0], groups: [{ requirementTitle: '需求', cards: [bug] }] }]} />);
    expect(screen.getByRole('button', { name: '未排期 · 0' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '其他周 · 1' }));
    const popup = await screen.findByRole('dialog', { name: '其他周的事项 · 1 项' });
    fireEvent.click(popup.querySelector('.wbv-period-option')!);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const bar = screen.getByRole('button', { name: /按创建日显示的 BUG.*创建于/ });
    expect(bar.getAttribute('aria-label')).toContain(`创建于 ${next}`);
    expect(bar.hasAttribute('data-draggable')).toBe(false);
    expect(bar.querySelector('.wbv-handle')).toBeNull();
    fireEvent.click(bar);
    expect(onOpen).toHaveBeenCalledWith(bug);
    expect(save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '月' }));
    expect(screen.getByRole('button', { name: /按创建日显示的 BUG.*创建于/ })).toBeTruthy();
});

it('未排期列表显示所属需求而非编号和用户名，详情和排期入口独立', async () => {
    const task: BoardCard = { ...card, title: '产品方案设计', parentRequirementTitle: '优化工作台日历体验', workItemNo: 'WI-123',
        assignee: { id: 'owner', name: '测试负责人' }, scheduleStart: undefined, scheduleEnd: undefined };
    const onOpen = vi.fn();
    const save = vi.fn();
    render(<WorkbenchCalendarView {...props} onOpen={onOpen} save={save} columns={[{ ...columns[0], groups: [{ requirementTitle: '分组需求', cards: [task] }] }]} />);
    fireEvent.click(screen.getByRole('button', { name: '未排期 · 1' }));
    const popup = await screen.findByRole('dialog', { name: '未排期 · 1' });
    expect(within(popup).getByTitle(task.parentRequirementTitle!)).toBeTruthy();
    expect(within(popup).getByText('待处理')).toBeTruthy();
    expect(within(popup).getByText('P2')).toBeTruthy();
    expect(popup.textContent).not.toContain('WI-123');
    expect(popup.textContent).not.toContain('测试负责人');
    fireEvent.click(within(popup).getByRole('button', { name: '编辑排期：产品方案设计' }));
    expect(await screen.findByLabelText('开始日期')).toBeTruthy();
    expect(onOpen).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
});

it('未排期需求名称回退到分组标题，独立任务和未关联任务显示对应说明', async () => {
    const tasks: BoardCard[] = [
        { ...card, id: 'grouped', title: '分组中的任务', scheduleStart: undefined, scheduleEnd: undefined },
        { ...card, id: 'independent', title: '独立任务', source: 'independent', scheduleStart: undefined, scheduleEnd: undefined },
        { ...card, id: 'unlinked', title: '未关联任务', scheduleStart: undefined, scheduleEnd: undefined },
    ];
    const onOpen = vi.fn();
    render(<WorkbenchCalendarView {...props} onOpen={onOpen} columns={[{ ...columns[0], groups: [
        { requirementTitle: '分组需求名称', cards: tasks.slice(0, 2) }, { requirementTitle: '', cards: tasks.slice(2) },
    ] }]} />);
    fireEvent.click(screen.getByRole('button', { name: '未排期 · 3' }));
    const popup = await screen.findByRole('dialog', { name: '未排期 · 3' });
    expect(within(popup).getByText('分组需求名称')).toBeTruthy();
    expect(within(popup).getByText('临时任务')).toBeTruthy();
    expect(within(popup).getByText('未关联需求')).toBeTruthy();
    fireEvent.click(within(popup).getByText('分组中的任务'));
    expect(onOpen).toHaveBeenCalledWith(tasks[0]);
});

it('周月卡片顶部展示需求标题、保留推荐排名和打开详情行为', () => {
    const task = { ...card, title: '日历中的开发任务', parentRequirementTitle: '这是一个用于验证窄列截断的完整需求标题', workItemNo: 'WI-123', recommendationRank: 3, scheduleStart: today(), scheduleEnd: today() };
    const onOpen = vi.fn();
    render(<WorkbenchCalendarView {...props} onOpen={onOpen} columns={[{ ...columns[0], groups: [{ requirementTitle: task.parentRequirementTitle, cards: [task] }] }]} />);
    for (const mode of ['周', '月']) {
        fireEvent.click(screen.getByRole('button', { name: mode }));
        const bar = screen.getByRole('button', { name: /日历中的开发任务.*推荐处理顺序 3/ });
        const meta = bar.querySelector('.wbv-bar-meta')!;
        expect(meta.textContent).toBe(task.parentRequirementTitle + '#3');
        expect(within(meta as HTMLElement).getByTitle(task.parentRequirementTitle)).toBeTruthy();
        expect(meta.textContent).not.toContain('WI-123');
        fireEvent.click(bar);
        expect(onOpen).toHaveBeenLastCalledWith(task);
    }
});
it('无关联需求时日历顶部不显示空标题或任务编号', () => {
    const tasks = [
        { ...card, id: 'standalone', source: 'independent' as const, title: '独立任务示例', scheduleStart: today(), scheduleEnd: today() },
        { ...card, id: 'unlinked', title: '无关联任务示例', scheduleStart: today(), scheduleEnd: today() },
    ];
    render(<WorkbenchCalendarView {...props} columns={[{ ...columns[0], groups: [{ requirementTitle: '', cards: tasks }] }]} />);
    expect(screen.getByRole('button', { name: /独立任务示例/ }).querySelector('.wbv-bar-meta')?.textContent).toBe('临时任务');
    expect(screen.getByRole('button', { name: /无关联任务示例/ }).querySelector('.wbv-bar-meta')?.textContent).toBe('未关联需求');
});
