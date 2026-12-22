import { beforeEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation, useSearchParams } from 'react-router-dom';
import { ProjectSpaceLayout } from '../ProjectSpaceLayout';
import { readSelectedProjectSpaceId, saveSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';

const state = vi.hoisted(() => ({ spaces: [] as Array<{ id: string }> }));
vi.mock('@/api/spaceApi', () => ({ useSpacesQuery: () => ({ data: { list: state.spaces }, isFetching: false }) }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (state: unknown) => unknown) => select({ user: { userId: 'reviewer' } }) }));

const authorized = '11111111-1111-4111-8111-111111111111';
const target = '22222222-2222-4222-8222-222222222222';
const mission = '33333333-3333-4333-8333-333333333333';

function LocationProbe() {
    const location = useLocation();
    const [, setParams] = useSearchParams();
    return <>
        <output aria-label="路由参数">{location.search}</output>
        <button onClick={() => setParams(previous => {
            const next = new URLSearchParams(previous);
            next.delete('independentTask');
            return next;
        })}>关闭任务</button>
    </>;
}

function mount(path: string) {
    render(<MemoryRouter initialEntries={[path]}><Routes>
        <Route path="/project-space" element={<ProjectSpaceLayout />}>
            <Route path="tasks" element={<LocationProbe />} />
            <Route path="projects" element={<LocationProbe />} />
        </Route>
    </Routes></MemoryRouter>);
}
const params = () => new URLSearchParams(screen.getByLabelText('路由参数').textContent ?? '');

beforeEach(() => {
    localStorage.clear();
    state.spaces = [{ id: authorized }];
    saveSelectedProjectSpaceId(authorized);
});

test('单条任务链接保留列表之外的目标空间，不写入全局空间选择', async () => {
    mount(`/project-space/tasks?spaceId=${target}&independentTask=${mission}`);
    await waitFor(() => expect(params().get('spaceId')).toBe(target));
    expect(params().get('independentTask')).toBe(mission);
    expect(readSelectedProjectSpaceId()).toBe(authorized);
});

test('关闭跨空间任务后恢复已授权空间上下文', async () => {
    mount(`/project-space/tasks?spaceId=${target}&independentTask=${mission}`);
    await waitFor(() => expect(params().get('spaceId')).toBe(target));
    fireEvent.click(screen.getByRole('button', { name: '关闭任务' }));
    await waitFor(() => expect(params().get('spaceId')).toBe(authorized));
    expect(params().has('independentTask')).toBe(false);
    expect(readSelectedProjectSpaceId()).toBe(authorized);
});

test('没有任何空间列表时仍保留单条任务地址供后端校验', async () => {
    state.spaces = [];
    mount(`/project-space/tasks?spaceId=${target}&independentTask=${mission}`);
    await waitFor(() => expect(params().get('spaceId')).toBe(target));
    expect(params().get('independentTask')).toBe(mission);
    expect(readSelectedProjectSpaceId()).toBe('');
});

test.each(['tasks', 'projects'])('普通 %s 页面继续归一化未授权空间', async page => {
    mount(`/project-space/${page}?spaceId=${target}`);
    await waitFor(() => expect(params().get('spaceId')).toBe(authorized));
    expect(readSelectedProjectSpaceId()).toBe(authorized);
});

test('已授权任务链接继续正常同步空间选择', async () => {
    state.spaces = [{ id: authorized }, { id: target }];
    mount(`/project-space/tasks?spaceId=${target}&independentTask=${mission}`);
    await waitFor(() => expect(readSelectedProjectSpaceId()).toBe(target));
    expect(params().get('spaceId')).toBe(target);
});

test('其他页面带同名任务参数也不绕过空间归一化', async () => {
    mount(`/project-space/projects?spaceId=${target}&independentTask=${mission}`);
    await waitFor(() => expect(params().get('spaceId')).toBe(authorized));
    expect(readSelectedProjectSpaceId()).toBe(authorized);
});
