import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { WorkbenchListView } from './WorkbenchListView';
import { copyText } from '@/utils/clipboard';
import type { BoardCard } from '@/api/workbenchApi';

vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn().mockResolvedValue(true) }));
afterEach(() => { vi.clearAllMocks(); localStorage.clear(); });
const card: BoardCard = { id: 'task1', kind: 'task', title: '核对排期', status: 'pending', priority: 'P1',
    assignee: { id: 'me', name: '我' }, hasMaterials: false, updatedAt: 'v1', workItemNo: 'TASK-1081',
    parentRequirementId: 'req1', parentRequirementNo: 'REQ-123', recommendationRank: 3 };
function mount() {
    const open = vi.fn();
    const openRequirement = vi.fn();
    render(<WorkbenchListView columns={[{ status: 'pending', count: 1,
        groups: [{ requirementId: 'req1', requirementTitle: '多视图', cards: [card] }] }]}
        users={[]} busy={false} onOpen={open} onOpenRequirement={openRequirement}
        saveSchedule={vi.fn()} saveOwners={vi.fn()} />);
    return { open, openRequirement };
}
it('编号位于最后一列，复制有反馈且不打开工作项，推荐序号仍在标题旁', async () => {
    const { open } = mount();
    const button = screen.getByRole('button', { name: '复制工作项编号：TASK-1081' });
    expect(button.closest('.wbv-row')?.children[5]).toBe(button.parentElement);
    expect(screen.getByLabelText('推荐处理顺序 3').closest('.wbv-title')).toBeTruthy();
    fireEvent.click(button);
    await waitFor(() => expect(button.querySelector('[role="status"]')?.textContent).toBe('已复制工作项编号'));
    expect(copyText).toHaveBeenCalledExactlyOnceWith('TASK-1081');
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('核对排期'));
    expect(open).toHaveBeenCalledWith(card);
});
it('需求编号使用可复制文字、数量使用标签，复制不打开详情或折叠', async () => {
    const { open, openRequirement } = mount();
    const title = screen.getByRole('button', { name: '多视图' });
    const copy = screen.getByRole('button', { name: '复制需求编号：REQ-123' });
    expect(title.nextElementSibling).toBe(copy.closest('.wbv-requirement-number'));
    expect(copy.closest('.wbv-group-tag')).toBeNull();
    expect(title.nextElementSibling?.nextElementSibling?.textContent).toBe('1');
    fireEvent.click(copy);
    await waitFor(() => expect(copy.querySelector('[role="status"]')?.textContent).toBe('已复制需求编号'));
    expect(copyText).toHaveBeenCalledExactlyOnceWith('REQ-123');
    expect(openRequirement).not.toHaveBeenCalled();
    expect(open).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '收起多视图' }).getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(title);
    expect(openRequirement).toHaveBeenCalledExactlyOnceWith('req1', '多视图', 'pending');
    fireEvent.click(screen.getByRole('button', { name: '收起多视图' }));
    expect(screen.getByRole('button', { name: '展开多视图' }).getAttribute('aria-expanded')).toBe('false');
    expect(openRequirement).toHaveBeenCalledTimes(1);
});

it('六列按标题、优先级、负责人、排期、AI 建议、编号排列，排期操作不误开详情', async () => {
    const { open } = mount();
    const list = screen.getByLabelText('事项列表');
    expect(Array.from(list.querySelector('.wbv-head')!.children).map(el => el.textContent))
        .toEqual(['标题', '优先级', '负责人', '排期 / 阶段', 'AI 建议', '编号']);
    const schedule = screen.getByRole('button', { name: '编辑排期：核对排期' });
    const cells = schedule.closest('.wbv-row')!.children;
    expect(cells).toHaveLength(6);
    expect(cells[0].textContent).toContain('核对排期');
    expect(cells[1].textContent).toBe('P1');
    expect(cells[2].textContent).toContain('我');
    expect(cells[3]).toBe(schedule);
    expect(cells[4].classList.contains('wbv-wide-ai')).toBe(true);
    expect(cells[5].textContent).toContain('TASK-1081');
    expect(screen.getByRole('button', { name: '编辑负责人：核对排期' })).toBeTruthy();
    fireEvent.click(schedule);
    expect(await screen.findByRole('dialog', { name: '编辑排期' })).toBeTruthy();
    expect(open).not.toHaveBeenCalled();
});

it('一键收起和展开同时控制状态及需求分组，并保留逐组开关', () => {
    mount();
    fireEvent.click(screen.getByRole('button', { name: '一键收起' }));
    expect(Array.from(screen.getByLabelText('事项列表').querySelectorAll('.wbv-fold')).every(el => el.getAttribute('data-open') === 'false')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '一键展开' }));
    expect(Array.from(screen.getByLabelText('事项列表').querySelectorAll('.wbv-fold')).every(el => el.getAttribute('data-open') === 'true')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '收起多视图' }));
    expect(screen.getByRole('button', { name: '展开多视图' }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByRole('button', { name: '一键收起' })).toBeTruthy();
});


it('记住当前用户的状态和需求折叠，切换视图或刷新后恢复，并隔离其他用户和看板', () => {
    const props = { columns: [{ status: 'pending' as const, count: 1, groups: [{ requirementId: 'req1', requirementTitle: '多视图', cards: [card] }] }], users: [], busy: false,
        onOpen: vi.fn(), onOpenRequirement: vi.fn(), saveSchedule: vi.fn(), saveOwners: vi.fn() };
    localStorage.setItem('workbench-board-collapsed-groups', '["board-original"]');
    const view = render(<WorkbenchListView {...props} userId="one" />);
    fireEvent.click(screen.getByRole('button', { name: '收起多视图' }));
    fireEvent.click(screen.getByRole('button', { name: /待处理\s*1/ }));
    view.unmount();
    const remount = render(<WorkbenchListView {...props} userId="one" />);
    expect(screen.getByRole('button', { name: /待处理\s*1/ }).getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: /待处理\s*1/ }));
    expect(screen.getByRole('button', { name: '展开多视图' }).getAttribute('aria-expanded')).toBe('false');
    remount.rerender(<WorkbenchListView {...props} userId="two" />);
    expect(screen.getByRole('button', { name: '收起多视图' }).getAttribute('aria-expanded')).toBe('true');
    remount.rerender(<WorkbenchListView {...props} userId="one" />);
    expect(screen.getByRole('button', { name: '展开多视图' }).getAttribute('aria-expanded')).toBe('false');
    expect(localStorage.getItem('workbench-board-collapsed-groups')).toBe('["board-original"]');
});

it.each(['not JSON', '{}', '[1,null]'])('损坏的折叠配置 %s 默认展开', value => {
    localStorage.setItem('workbench-list-collapsed-groups:one', value);
    render(<WorkbenchListView userId="one" columns={[{ status: 'pending', count: 0, groups: [] }]} users={[]}
        busy={false} onOpen={vi.fn()} onOpenRequirement={vi.fn()} saveSchedule={vi.fn()} saveOwners={vi.fn()} />);
    expect(screen.getByRole('button', { name: /待处理\s*0/ }).getAttribute('aria-expanded')).toBe('true');
});
