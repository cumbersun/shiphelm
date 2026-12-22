import { renderHook, act, cleanup } from '@testing-library/react';
import { QueryClient, QueryClientProvider, focusManager } from '@tanstack/react-query';
import { createElement, type ReactNode } from 'react';
import { expect, it, vi } from 'vitest';
const post = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ request: { post } }));
import { fetchAllWorkItems, fetchWorkbenchBoard, fetchWorkbenchBoardColumnPage, useWorkbenchBoardQuery, type WorkItemsQuery } from './workbenchApi';
const query: WorkItemsQuery = { conditions: [], page: 1, pageSize: 200 };

it('keeps the stage scope on pagination without sending a test-space preference', async () => {
    post.mockReset().mockResolvedValue({ data: { generatedAt: 'now', column: { status: 'pending', count: 0, groups: [] } } });
    await fetchWorkbenchBoardColumnPage('pending', 'scoped-cursor', 'task', true);
    expect(post).toHaveBeenLastCalledWith('/api/workbench/board/query', expect.objectContaining({
        status: 'pending', cursor: 'scoped-cursor', quickFilter: 'task', currentStageOnly: true,
    }), { skipErrorToast: true });
    expect(post.mock.calls[0][1]).not.toHaveProperty('excludeTestSpace');
    await fetchWorkbenchBoardColumnPage('pending', 'default-cursor');
    expect(post.mock.calls[1][1]).not.toHaveProperty('excludeTestSpace');
    expect(post.mock.calls[1][1]).not.toHaveProperty('currentStageOnly');
});

it('preserves both recommendation snapshot versions without recomputing order', async () => {
    const data = { boardVersion: 'board', recommendationVersion: 'rank', generatedAt: 'now', columns: [{ status: 'pending', count: 2, groups: [{ displayOrder: 0, requirementTitle: 'A', cards: [{ id: 'bug', kind: 'bug', recommendationRank: 1, displayOrder: 0 }, { id: 'task', kind: 'task', recommendationRank: null, displayOrder: 1 }] }] }] };
    post.mockReset().mockResolvedValue({ data });
    expect(await fetchWorkbenchBoard()).toEqual(data);
});

it('loads every page using the server page size', async () => {
    post.mockReset();
    post.mockResolvedValueOnce({ data: { list: [{ id: 'a' }, { id: 'b' }], total: 3, page: 1, pageSize: 2 } });
    post.mockResolvedValueOnce({ data: { list: [{ id: 'c' }], total: 3, page: 2, pageSize: 2 } });
    const result = await fetchAllWorkItems(query);
    expect(result.list.map(item => item.id)).toEqual(['a', 'b', 'c']);
    expect(post).toHaveBeenLastCalledWith('/api/workbench/work-items/query', { ...query, page: 2, pageSize: 2 });
});

it('does not return a partial list if a later page fails', async () => {
    post.mockReset();
    post.mockResolvedValueOnce({ data: { list: [{ id: 'a' }], total: 2, page: 1, pageSize: 1 } });
    post.mockRejectedValueOnce(new Error('network failure'));
    await expect(fetchAllWorkItems(query)).rejects.toThrow('network failure');
});

it('stops after an empty complete result', async () => {
    post.mockReset();
    post.mockResolvedValueOnce({ data: { list: [], total: 0, page: 1, pageSize: 200 } });
    expect((await fetchAllWorkItems(query)).list).toEqual([]);
    expect(post).toHaveBeenCalledTimes(1);
});

it('rejects an incomplete empty page instead of returning partial tasks', async () => {
    post.mockReset();
    post.mockResolvedValueOnce({ data: { list: [], total: 201, page: 1, pageSize: 200 } });
    await expect(fetchAllWorkItems(query)).rejects.toThrow('任务列表未完整加载');
});

it('工作台首次加载和手动刷新正常，不再每 15 秒轮询', async () => {
    post.mockReset().mockResolvedValue({ data: { columns: [], generatedAt: 'now' } });
    vi.useFakeTimers();
    focusManager.setFocused(true);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result, unmount } = renderHook(() => useWorkbenchBoardQuery(), {
        wrapper: ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client }, children),
    });
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(result.current.isSuccess).toBe(true);
    expect(post).toHaveBeenCalledTimes(1);
    try {
        await act(async () => { await vi.advanceTimersByTimeAsync(45_000); });
        expect(post).toHaveBeenCalledTimes(1);
        await act(async () => { await result.current.refetch(); });
        expect(post).toHaveBeenCalledTimes(2);
    } finally {
        unmount(); client.clear(); cleanup(); focusManager.setFocused(undefined); vi.useRealTimers();
    }
});

it('新看板将 missions 映射为列尾临时任务，合并计数并停用分页', async () => {
    post.mockReset().mockResolvedValue({ data: { generatedAt: 'now', columns: [{
        status: 'pending', count: 1, groups: [{ requirementTitle: '未关联需求', cards: [{ id: 'node' }] }],
        missionCount: 1, missions: [{ id: 'mission', kind: 'mission', title: '临时任务', status: 'pending', updatedAt: 'now', assignee: { id: 'me', name: '我' } }],
        hasMore: true, nextCursor: 'ignored',
    }] } });
    const result = await fetchWorkbenchBoard('overdue');
    expect(post).toHaveBeenCalledWith('/api/workbench/board/query', { quickFilter: 'overdue' });
    const column = result.columns[0];
    expect(column.count).toBe(2);
    expect(column.groups.map(group => group.cards[0].id)).toEqual(['node', 'mission']);
    expect(column.groups[1]).toMatchObject({ source: 'independent', cards: [{ source: 'independent', kind: 'task' }] });
    expect(column.hasMore).toBe(false); expect(column.nextCursor).toBeUndefined();
});


it('验收任务保留后端类型与只读卡片能力，不生成第二份卡片',async()=>{
 post.mockReset().mockResolvedValue({data:{generatedAt:'now',columns:[{status:'pending',count:0,groups:[],missionCount:1,missions:[{id:'review',kind:'mission',taskType:'acceptance',canEdit:false,title:'验收任务',status:'pending',updatedAt:'now',assignee:{id:'me',name:'我'}}]}]}});
 const response=await fetchWorkbenchBoard();
 expect(response.columns[0].count).toBe(1);
 expect(response.columns[0].groups.flatMap(group=>group.cards)).toEqual([expect.objectContaining({id:'review',source:'independent',taskType:'acceptance',canEdit:false,status:'pending'})]);
});
