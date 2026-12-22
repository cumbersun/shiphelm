import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import type { UserRoleScopeItem } from '@/api/roleManagementApi';
import { RoleManagementPage } from './RoleManagementPage';

const state = vi.hoisted(() => ({
    pending: false,
    users: [] as UserRoleScopeItem[],
    total: 0,
    lastQuery: undefined as Record<string, unknown> | undefined,
    superAdmin: true,
}));
vi.mock('@/api/roleManagementApi', () => ({
    useUserRoleScopesQuery: (params: Record<string, unknown>) => {
        if (params?.pageSize !== 1) state.lastQuery = params;
        return { data: state.pending ? undefined : { list: state.users, total: state.total }, isPending: state.pending, isFetching: state.pending, isError: false };
    },
    useBatchPutUserRoleScopesMutation: () => ({ isPending: false, mutateAsync: vi.fn() }),
}));
vi.mock('@/api/spaceApi', () => ({ useSpacesQuery: () => ({ data: { list: [] }, isLoading: false }) }));
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (value: { user: { is_super_admin: boolean } }) => unknown) => selector({ user: { is_super_admin: state.superAdmin } }),
}));

const user = (patch: Partial<UserRoleScopeItem>): UserRoleScopeItem => ({
    userId: 'u1', userKey: 'galio-be', username: 'Galio', roles: {}, ...patch,
} as UserRoleScopeItem);

beforeEach(() => {
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }) });
    state.pending = false;
    state.superAdmin = true;
    state.users = [
        user({}),
        user({ userId: 'u2', userKey: 'marcus', username: 'Marcus', roles: { systemAdmin: { enabled: true }, spaceAdmin: { spaces: [{ spaceId: 's1', spaceName: '空间一' }] }, staff: { roles: [{ roleId: 'r1', roleKey: 'BE', roleName: 'BE' }] } } as UserRoleScopeItem['roles'] }),
    ];
    state.total = 45;
});

const renderPage = () => render(<MemoryRouter><RoleManagementPage /></MemoryRouter>);

describe('角色管理列表', () => {
    it('首屏骨架行，不显示文字加载或空状态', () => {
        state.pending = true;
        const { container } = renderPage();
        expect(container.querySelectorAll('[data-dt-skeleton-row]').length).toBeGreaterThan(0);
        expect(screen.queryByText('暂无用户')).toBeNull();
    });

    it('单行展示：用户为人员单元格、账号独立成列、空范围显示「-」，角色合并为多值单元格', () => {
        const { container } = renderPage();
        expect(container.querySelectorAll('.requirement-people-cell').length).toBe(2);
        expect(screen.getByText('galio-be')).toBeTruthy();
        expect(screen.queryByText('暂未关联')).toBeNull();
        expect(container.querySelectorAll('.requirement-multi-cell').length).toBeGreaterThan(0);
        expect(screen.getAllByText('Admin').length).toBeGreaterThan(0);
        expect(screen.getAllByText('空间一').length).toBeGreaterThan(0);
    });

    it('默认每页 20 条，底部显示总人数', () => {
        renderPage();
        expect(state.lastQuery?.pageSize).toBe(20);
        expect(screen.getByText('共 45 位用户')).toBeTruthy();
    });

    it('点击行打开编辑角色弹窗', async () => {
        renderPage();
        fireEvent.click(screen.getByText('galio-be'));
        expect(await screen.findByText('编辑角色')).toBeTruthy();
    });

    it('无权限时显示权限提示而不是空列表', () => {
        state.superAdmin = false;
        renderPage();
        expect(screen.getByRole('alert').textContent).toContain('暂无角色管理权限');
        expect(screen.queryByText('暂无用户')).toBeNull();
    });
});
