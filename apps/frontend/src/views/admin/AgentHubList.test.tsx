import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { AgentHubList } from './AgentHubList';

const personal = {
    id: 'mine', name: '需求检查', description: '检查业务规则', instruction: '', owner: '本人',
    scopeType: 'PRIVATE' as const, skills: ['分析', 'PRD', '评审'], scene: '需求设计', version: '0.0.1',
    callCount: 0, favoriteCount: 1, isFavorited: true,
    createdAt: '2026-09-01 10:00:00', updatedAt: '2026-09-08 10:00:00',
};
const platform = {
    id: 'public', name: 'Code Review', description: '审查代码', owner: '平台', scopeType: 'PUBLIC' as const,
    scene: '开发', version: '0.0.1', callCount: 3, favoriteCount: 1, isFavorited: false,
    createdAt: '2026-09-01 10:00:00', updatedAt: '2026-09-02 10:00:00',
};
const reference = { ...personal, id: 'reference', name: '已有引用', readOnly: true, isFavorited: false };

function setup(options: { loading?: boolean; error?: boolean; empty?: boolean } = {}) {
    const onOpen = vi.fn();
    const onCreate = vi.fn();
    const onFavorite = vi.fn();
    const refetch = vi.fn();
    render(<AgentHubList
        myQuery={{ data: options.empty ? [] : [personal, reference], isPending: !!options.loading, isError: false, refetch }}
        platformQuery={{ data: options.empty ? [] : [platform], isPending: !!options.loading, isError: !!options.error, refetch }}
        onOpen={onOpen}
        onCreate={onCreate}
        onFavorite={onFavorite}
        favoritePendingIds={new Set()}
    />);
    return { onOpen, onCreate, onFavorite, refetch };
}

describe('AgentHub list user outcomes', () => {
    it('shows real agents in a table and opens the correct existing detail', () => {
        const { onOpen, onCreate } = setup();
        expect(screen.getAllByRole('table').length).toBeGreaterThan(0);
        expect(screen.getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual([
            '名称', '描述', '使用场景', '级别', 'Skills', '所有者', '版本', '调用次数', '收藏人数', '最近更新时间',
        ]);
        fireEvent.click(screen.getByRole('button', { name: '查看 Code Review' }));
        expect(onOpen).toHaveBeenLastCalledWith({ kind: 'platform', agentId: 'public' });
        fireEvent.click(screen.getByRole('button', { name: '查看 已有引用' }));
        expect(onOpen).toHaveBeenLastCalledWith({ kind: 'detail', agentId: 'reference' });
        fireEvent.click(screen.getByRole('button', { name: '新建Agent' }));
        expect(onCreate).toHaveBeenCalledOnce();
        expect(within(screen.getByRole('button', { name: '查看 需求检查' }).closest('tr')!).getAllByText('分析').length).toBeGreaterThan(0);
    });

    it('filters my creations without treating linked agents as creations', () => {
        setup();
        fireEvent.click(screen.getByRole('tab', { name: '我创建的' }));
        expect(screen.getByRole('button', { name: '查看 需求检查' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '查看 已有引用' })).toBeNull();
        expect(screen.queryByRole('button', { name: '查看 Code Review' })).toBeNull();
    });

    it('shows only the current user favorites in the favorites tab', () => {
        setup();
        fireEvent.click(screen.getByRole('tab', { name: '我收藏的' }));
        expect(screen.getByRole('button', { name: '查看 需求检查' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '查看 已有引用' })).toBeNull();
        expect(screen.queryByRole('button', { name: '查看 Code Review' })).toBeNull();
    });

    it('toggles favorite from a row without opening the detail', () => {
        const { onFavorite, onOpen } = setup();
        fireEvent.click(screen.getByRole('button', { name: '收藏 Code Review' }));
        expect(onFavorite).toHaveBeenCalledWith(expect.objectContaining({ id: 'public', isFavorited: false }));
        expect(onOpen).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole('button', { name: '取消收藏 需求检查' }));
        expect(onFavorite).toHaveBeenCalledWith(expect.objectContaining({ id: 'mine', isFavorited: true }));
        expect(onOpen).not.toHaveBeenCalled();
    });

    it('combines search with scene and scope filtering and allows clearing a no-result search', () => {
        setup();
        const search = screen.getByPlaceholderText('搜索Agent');
        fireEvent.change(search, { target: { value: '  code REVIEW  ' } });
        expect(screen.getAllByRole('row')).toHaveLength(2);
        fireEvent.change(screen.getByRole('combobox', { name: '级别' }), { target: { value: 'PRIVATE' } });
        expect(screen.getByText('暂无数据')).toBeTruthy();
        fireEvent.change(search, { target: { value: '业务规则' } });
        expect(screen.getByRole('button', { name: '查看 需求检查' })).toBeTruthy();
        fireEvent.change(screen.getByRole('combobox', { name: '使用场景' }), { target: { value: '开发' } });
        expect(screen.getByText('暂无数据')).toBeTruthy();
    });

    it('keeps the default recent-update order without an extra sort control', () => {
        setup();
        expect(within(screen.getAllByRole('row')[1]).getByText('需求检查')).toBeTruthy();
        expect(screen.queryByRole('combobox', { name: '排序' })).toBeNull();
    });

    it('shows complete persisted metadata including actual zero counts', () => {
        setup();
        const row = screen.getByRole('button', { name: '查看 需求检查' }).closest('tr')!;
        expect(within(row).getByText('需求设计')).toBeTruthy();
        expect(within(row).getByText('v0.0.1')).toBeTruthy();
        expect(within(row).getAllByRole('cell')[7].textContent).toBe('0');
        expect(within(row).queryByText(/次调用/)).toBeNull();
        expect(within(row).getByText('1')).toBeTruthy();
        expect((screen.getByRole('tab', { name: '我收藏的' }) as HTMLButtonElement).disabled).toBe(false);
        expect((screen.getByRole('combobox', { name: '使用场景' }) as HTMLSelectElement).disabled).toBe(false);
    });

    it('shows skeletons during initial loading without flashing an empty state', () => {
        setup({ loading: true, empty: true });
        expect(screen.queryByText('暂无数据')).toBeNull();
        expect(screen.getAllByTestId('gate-skeleton').length).toBeGreaterThan(0);
    });

    it('keeps returned rows visible on a partial failure and offers retry', () => {
        const { refetch } = setup({ error: true });
        expect(screen.getByRole('alert')).toBeTruthy();
        expect(screen.getByRole('button', { name: '查看 需求检查' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '重试' }));
        expect(refetch).toHaveBeenCalled();
        fireEvent.click(screen.getByRole('tab', { name: '我创建的' }));
        expect(screen.queryByRole('alert')).toBeNull();
    });

    it('shows the shared empty state and keeps the creation entry available', () => {
        const { onCreate } = setup({ empty: true });
        expect(screen.getByText('还没有 Agent')).toBeTruthy();
        expect(screen.queryByRole('table')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '立即创建' }));
        expect(onCreate).toHaveBeenCalledOnce();
    });
});

it('offers the fixed scene filters even without matching data', () => {
    setup({ empty: true });
    const select = screen.getByRole('combobox', { name: '使用场景' }) as HTMLSelectElement;
    expect(Array.from(select.options, (option) => option.text).filter(Boolean)).toEqual(['所有使用场景', '产品', '开发', '测试', '项目管理', '设计', '数据', '其他']);
});

it('sorts usage and favorites numerically and restores the default order', () => {
    render(<AgentHubList
        myQuery={{ data: [{ ...personal, callCount: 10, favoriteCount: 2 }, { ...reference, callCount: 0, favoriteCount: 0 }], isPending: false, isError: false, refetch: vi.fn() }}
        platformQuery={{ data: [{ ...platform, callCount: 2, favoriteCount: 10 }], isPending: false, isError: false, refetch: vi.fn() }}
        onOpen={vi.fn()} onCreate={vi.fn()} onFavorite={vi.fn()} favoritePendingIds={new Set()}
    />);
    const order = () => screen.getAllByRole('button', { name: /^查看 / }).map((button) => button.getAttribute('aria-label'));
    const initial = order();
    fireEvent.click(screen.getByRole('button', { name: /^调用次数/ }));
    expect(order()).toEqual(['查看 需求检查', '查看 Code Review', '查看 已有引用']);
    fireEvent.click(screen.getByRole('button', { name: /^调用次数/ }));
    expect(order()).toEqual(['查看 已有引用', '查看 Code Review', '查看 需求检查']);
    fireEvent.click(screen.getByRole('button', { name: /^调用次数/ }));
    expect(order()).toEqual(initial);
    fireEvent.click(screen.getByRole('button', { name: /^收藏人数/ }));
    expect(order()).toEqual(['查看 Code Review', '查看 需求检查', '查看 已有引用']);
});

it('sorts by updated time in both directions and restores the default', () => {
    setup();
    const order = () => screen.getAllByRole('button', { name: /^查看 / }).map((button) => button.getAttribute('aria-label'));
    const initial = order();
    fireEvent.click(screen.getByRole('button', { name: /^最近更新时间/ }));
    expect(order()).toEqual(initial);
    expect(screen.getByRole('button', { name: /^最近更新时间/ }).getAttribute('aria-sort')).toBe('descending');
    fireEvent.click(screen.getByRole('button', { name: /^最近更新时间/ }));
    expect(order()[0]).toBe('查看 Code Review');
    fireEvent.click(screen.getByRole('button', { name: /^最近更新时间/ }));
    expect(order()).toEqual(initial);
});

it('shows other users private Agents in All but excludes them from Mine', () => {
    const refetch = vi.fn();
    render(<AgentHubList
        myQuery={{ data: [{ ...personal, isOwned: true }, { ...personal, id: 'other', name: '他人创建的 Agent', owner: '其他用户', isOwned: false }], isPending: false, isError: false, refetch }}
        platformQuery={{ data: [], isPending: false, isError: false, refetch }}
        onOpen={vi.fn()} onCreate={vi.fn()} onFavorite={vi.fn()} favoritePendingIds={new Set()}
    />);
    expect(screen.getByText('他人创建的 Agent')).toBeTruthy();
    fireEvent.click(screen.getByText('我创建的'));
    expect(screen.queryByText('他人创建的 Agent')).toBeNull();
    expect(screen.getByText('需求检查')).toBeTruthy();
});
