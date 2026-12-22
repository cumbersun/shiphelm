import { fireEvent, render, screen, waitFor, act } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { expect, it, vi, beforeAll } from 'vitest';
import { RequirementMembersTab } from './BoardPageV5';
const api = vi.hoisted(() => ({ users: [{ id: 'one', username: '甲', userKey: 'one' }, { id: 'two', username: '乙', userKey: 'two' }], roles: [{ roleKey: 'PD', roleName: 'PD' }], schedule: vi.fn() }));
vi.mock('@/api/requirementApi', async original => ({ ...await original<typeof import('@/api/requirementApi')>(), useUsersQuery: () => ({ data: { list: api.users } }), usePatchCardScheduleMutation: () => ({ mutateAsync: api.schedule }) }));
vi.unmock('@gate/popover');
vi.unmock('@gate/gate-ui');
vi.mock('@/api/rolesApi', () => ({ useRolesQuery: () => ({ data: api.roles }) }));
vi.mock('./RequirementDetailSidebarV5', () => ({ RequirementDetailSidebarV5: () => null, RequirementSecurityAcceptanceSidebarSection: () => null, RequirementWatcherSidebarSection: () => null, SidebarGroup: ({ children }: any) => <section>{children}</section> }));

import { useState } from 'react';
import { ThemeProvider, NotificationsProvider } from '@gate/gate-ui';
import { RightDrawer } from '@/ui/RightDrawer';
beforeAll(() => {
    window.matchMedia = vi.fn().mockReturnValue({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} });
    HTMLElement.prototype.scrollIntoView = () => {};
});

it.each(['content', 'Escape', 'outside'])('keeps requirement open after personnel save via %s with real portals', async action => {
    const save = vi.fn().mockResolvedValue({});
    const close = vi.fn();
    const req = { id: 'test', status: 'in_progress', cards: {}, enabledRoleKeys: ['PD'], members: [{ roleKey: 'PD', memberType: 'PARTICIPANT', users: [{ userId: 'one', username: '甲' }] }] };
    function Scenario() {
        const [open, setOpen] = useState(true);
        return <NotificationsProvider><ThemeProvider><MemoryRouter><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <button>outside requirement</button>
            <RightDrawer open={open} onOpenChange={next => { close(next); setOpen(next); }}>
                <button>requirement content</button>
                <RequirementMembersTab req={req as any} patchReq={{ mutateAsync: save } as any} />
            </RightDrawer>
        </QueryClientProvider></MemoryRouter></ThemeProvider></NotificationsProvider>;
    }
    render(<Scenario />);
    fireEvent.click(await screen.findByRole('button', { name: '编辑PD参与人' }));
    const option = await screen.findByRole('option', { name: /乙/ });
    fireEvent.pointerDown(option); fireEvent.mouseDown(option); fireEvent.click(option);
    await act(async () => { await new Promise(resolve => requestAnimationFrame(resolve)); });
    if (action === 'Escape') fireEvent.keyDown(screen.getAllByPlaceholderText('搜索成员')[screen.getAllByPlaceholderText('搜索成员').length - 1], { key: 'Escape' });
    else {
        const content = screen.getByText(action === 'outside' ? 'outside requirement' : 'requirement content');
        fireEvent.pointerDown(content); fireEvent.mouseDown(content); fireEvent.mouseUp(content); fireEvent.click(content);
    }
    await waitFor(() => expect(save).toHaveBeenCalledOnce());
    await act(async () => { await new Promise(resolve => requestAnimationFrame(resolve)); });
    expect(screen.queryByRole('alert')).toBeNull();
    expect(close).not.toHaveBeenCalled();
    expect(screen.getByText('requirement content')).toBeTruthy();
    expect(JSON.stringify(save.mock.calls[0])).toContain('two');
    const outside = screen.getByText('outside requirement');
    fireEvent.mouseDown(outside); fireEvent.mouseUp(outside); fireEvent.click(outside);
    await waitFor(() => expect(close).toHaveBeenCalledExactlyOnceWith(false));
});
